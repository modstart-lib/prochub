package logging

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Cursor points at a byte position in a log file. File is always a base name
// inside the log directory; Offset is the position right after a newline, so a
// cursor never sits in the middle of a line.
type Cursor struct {
	File   string `json:"file"`
	Offset int64  `json:"offset"`
}

// LogLine is one complete line read from a log file. Offset is the byte offset
// of the first character, which makes it stable across re-reads and usable as a
// key and as a cursor.
type LogLine struct {
	File   string `json:"file"`
	Offset int64  `json:"offset"`
	Text   string `json:"text"`
}

// Page is a window of log lines plus the cursors that bound it.
type Page struct {
	Lines   []LogLine
	Start   Cursor
	End     Cursor
	HasMore bool
}

const (
	defaultTailLines = 1000
	maxTailLines     = 5000
	// sinceMaxLines caps how many lines a single incremental poll returns so a
	// burst cannot produce an unbounded response.
	sinceMaxLines = 2000
)

// Tail returns up to limit complete lines from the newest log files, oldest
// first. Lines that are still being written (no trailing newline) are ignored
// until they are complete.
func Tail(dir string, limit int) (Page, error) {
	limit = clampTail(limit)
	files, err := logFilesByName(dir)
	if err != nil {
		return Page{}, err
	}
	if len(files) == 0 {
		return Page{}, nil
	}

	remaining := limit
	var lines []LogLine
	hasMore := false
	var end Cursor

	for i := len(files) - 1; i >= 0; i-- {
		fileLines, endOffset, err := readCompleteLines(files[i])
		if err != nil {
			continue
		}
		if end.File == "" {
			end = Cursor{File: filepath.Base(files[i]), Offset: endOffset}
		}
		take := remaining
		if take > len(fileLines) {
			take = len(fileLines)
		}
		lines = append(append([]LogLine{}, fileLines[len(fileLines)-take:]...), lines...)
		remaining -= take

		if take < len(fileLines) {
			// The file itself has older lines we did not return.
			hasMore = true
			break
		}
		if remaining == 0 {
			// Older files, if any, still hold earlier lines.
			hasMore = i > 0
			break
		}
	}

	if len(lines) == 0 {
		return Page{End: end}, nil
	}
	return Page{
		Lines:   lines,
		Start:   Cursor{File: lines[0].File, Offset: lines[0].Offset},
		End:     end,
		HasMore: hasMore,
	}, nil
}

// Before returns up to limit complete lines that sit right before start,
// oldest first. start must belong to a file inside dir.
func Before(dir string, start Cursor, limit int) (Page, error) {
	limit = clampTail(limit)
	files, err := logFilesByName(dir)
	if err != nil {
		return Page{}, err
	}
	idx := fileIndex(files, start.File)
	if idx < 0 {
		return Page{}, nil
	}

	remaining := limit
	var lines []LogLine
	hasMore := false

	for i := idx; i >= 0; i-- {
		fileLines, _, err := readCompleteLines(files[i])
		if err != nil {
			continue
		}
		if i == idx {
			fileLines = linesBefore(fileLines, start.Offset)
		}
		take := remaining
		if take > len(fileLines) {
			take = len(fileLines)
		}
		lines = append(append([]LogLine{}, fileLines[len(fileLines)-take:]...), lines...)
		remaining -= take

		if take < len(fileLines) {
			hasMore = true
			break
		}
		if remaining == 0 {
			hasMore = i > 0
			break
		}
	}

	if len(lines) == 0 {
		return Page{Start: start, End: start}, nil
	}
	return Page{
		Lines:   lines,
		Start:   Cursor{File: lines[0].File, Offset: lines[0].Offset},
		End:     start,
		HasMore: hasMore,
	}, nil
}

// Since returns the complete lines written after end. stale reports that the
// cursor no longer points into a readable file (the file was removed, replaced
// or truncated), which means the caller has to reload the newest page.
func Since(dir string, end Cursor) (lines []LogLine, next Cursor, stale bool, err error) {
	files, err := logFilesByName(dir)
	if err != nil {
		return nil, end, false, err
	}
	if len(files) == 0 {
		if end.File == "" {
			return nil, Cursor{}, false, nil
		}
		return nil, end, true, nil
	}

	// Without a cursor the caller has no history page yet: start from the
	// oldest retained file so the first lines are not skipped.
	startIdx := 0
	startOffset := int64(0)
	if end.File != "" {
		startIdx = fileIndex(files, end.File)
		if startIdx < 0 {
			return nil, end, true, nil
		}
		fileLines, endOffset, readErr := readCompleteLines(files[startIdx])
		if readErr != nil {
			return nil, end, true, nil
		}
		if end.Offset > endOffset {
			return nil, end, true, nil
		}
		if !isLineBoundary(fileLines, end.Offset, endOffset) {
			return nil, end, true, nil
		}
		startOffset = end.Offset
	}

	remaining := sinceMaxLines
	var out []LogLine
	next = end
	for i := startIdx; i < len(files); i++ {
		fileLines, endOffset, readErr := readCompleteLines(files[i])
		if readErr != nil {
			continue
		}
		name := filepath.Base(files[i])
		for _, line := range fileLines {
			if i == startIdx && line.Offset < startOffset {
				continue
			}
			if remaining == 0 {
				return out, next, false, nil
			}
			out = append(out, line)
			next = Cursor{File: name, Offset: line.Offset + int64(len(line.Text)) + 1}
			remaining--
		}
		if i == startIdx && len(out) == 0 {
			next = Cursor{File: name, Offset: endOffset}
		}
	}
	return out, next, false, nil
}

// All returns every complete line currently retained for a process.
func All(dir string) ([]LogLine, error) {
	files, err := logFilesByName(dir)
	if err != nil {
		return nil, err
	}
	var out []LogLine
	for _, file := range files {
		lines, _, readErr := readCompleteLines(file)
		if readErr != nil {
			continue
		}
		out = append(out, lines...)
	}
	return out, nil
}

// ParseLine turns a stored "RFC3339 stream line" record back into an Entry.
// It reports false for records that do not follow the format, so callers can
// display them verbatim instead of inventing a timestamp or a stream.
func ParseLine(text string) (Entry, bool) {
	parts := strings.SplitN(text, " ", 3)
	if len(parts) < 3 {
		return Entry{Line: text}, false
	}
	ts, err := time.Parse(time.RFC3339, parts[0])
	if err != nil {
		return Entry{Line: text}, false
	}
	return Entry{Timestamp: ts, Stream: parts[1], Line: parts[2]}, true
}

func clampTail(limit int) int {
	if limit <= 0 {
		return defaultTailLines
	}
	if limit > maxTailLines {
		return maxTailLines
	}
	return limit
}

// readCompleteLines reads a log file and returns its complete lines with their
// byte offsets, together with the offset right after the last newline. A
// partially written trailing line is left for a later read.
func readCompleteLines(path string) ([]LogLine, int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	lastNewline := bytes.LastIndexByte(data, '\n')
	if lastNewline < 0 {
		return nil, 0, nil
	}
	complete := data[:lastNewline+1]
	name := filepath.Base(path)

	var lines []LogLine
	start := 0
	for i, b := range complete {
		if b != '\n' {
			continue
		}
		lines = append(lines, LogLine{
			File:   name,
			Offset: int64(start),
			Text:   string(complete[start:i]),
		})
		start = i + 1
	}
	return lines, int64(lastNewline + 1), nil
}

// logFilesByName orders log files the way they were created. File names are
// timestamps, so this stays correct even while the newest file is being
// appended to (which changes its modification time).
func logFilesByName(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		paths = append(paths, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(paths)
	return paths, nil
}

func fileIndex(files []string, name string) int {
	for i, file := range files {
		if filepath.Base(file) == name {
			return i
		}
	}
	return -1
}

// linesBefore returns the lines whose start offset is strictly before offset.
func linesBefore(lines []LogLine, offset int64) []LogLine {
	for i, line := range lines {
		if line.Offset >= offset {
			return lines[:i]
		}
	}
	return lines
}

// isLineBoundary reports whether offset is either the end of the file or the
// start of one of its complete lines.
func isLineBoundary(lines []LogLine, offset, endOffset int64) bool {
	if offset == endOffset {
		return true
	}
	for _, line := range lines {
		if line.Offset == offset {
			return true
		}
	}
	return false
}

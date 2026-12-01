package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"prochub/internal/logging"
)

const (
	// logPageLines is how many lines the log window loads at once. The reader
	// clamps anything larger, so a caller cannot ask for the whole history in
	// one response.
	logPageLines = 1000
	// logExportMaxBytes caps an exported log file. Retention normally keeps the
	// file far below this; the cap only protects against a very large custom
	// maxLogLines.
	logExportMaxBytes = 32 << 20
)

// ProcessLogLine is one line shown in the log window. Raw marks a line that did
// not follow the stored "time stream text" format, so the UI shows it verbatim
// instead of formatting a date.
type ProcessLogLine struct {
	File      string `json:"file"`
	Offset    int64  `json:"offset"`
	Timestamp string `json:"timestamp"`
	Stream    string `json:"stream"`
	Line      string `json:"line"`
	Raw       bool   `json:"raw"`
}

// ProcessLogsPage is a window of process log lines with the cursors that allow
// paging backwards and following forwards.
type ProcessLogsPage struct {
	Entries []ProcessLogLine `json:"entries"`
	Start   logging.Cursor   `json:"start"`
	End     logging.Cursor   `json:"end"`
	HasMore bool             `json:"hasMore"`
}

// ProcessLogsDelta is the incremental result of polling for new lines.
type ProcessLogsDelta struct {
	Entries []ProcessLogLine `json:"entries"`
	End     logging.Cursor   `json:"end"`
	Stale   bool             `json:"stale"`
}

// processLogDir returns the log directory of a process that still exists.
// Reading logs of removed processes is refused so the UI matches the process
// list, even though their files remain on disk.
func (a *App) processLogDir(id string) (string, error) {
	if _, err := a.pm.Get(id); err != nil {
		return "", err
	}
	return a.processLogDirFor(id), nil
}

// processLogDirFor builds the log directory without checking the process. It is
// used when a logger is created right after the process is registered.
func (a *App) processLogDirFor(id string) string {
	logDir := a.config.LogDir
	if logDir == "" {
		logDir = "logs"
	}
	return filepath.Join(a.dataDir, logDir, id)
}

// newProcessLogger creates the rolling store that receives a process's output.
func (a *App) newProcessLogger(id string) *ProcessLogger {
	return &ProcessLogger{
		store: logging.NewRollingStore(
			a.processLogDirFor(id),
			a.config.MaxLogLines,
			a.config.MaxLogFiles,
		),
	}
}

// GetProcessLogs returns the newest page of log lines read from disk. Unknown
// or removed processes return an empty page.
func (a *App) GetProcessLogs(id string, limit int) (ProcessLogsPage, error) {
	defer a.recoverPanic("GetProcessLogs")
	dir, err := a.processLogDir(id)
	if err != nil {
		return newProcessLogsPage(nil, logging.Page{}), nil
	}
	if limit <= 0 {
		limit = logPageLines
	}
	page, err := logging.Tail(dir, limit)
	if err != nil {
		return newProcessLogsPage(nil, logging.Page{}), err
	}
	return newProcessLogsPage(page.Lines, page), nil
}

// GetEarlierProcessLogs returns the page of lines older than the given cursor.
func (a *App) GetEarlierProcessLogs(id string, file string, offset int64, limit int) (ProcessLogsPage, error) {
	defer a.recoverPanic("GetEarlierProcessLogs")
	if !validLogFileName(file) {
		return newProcessLogsPage(nil, logging.Page{}), nil
	}
	dir, err := a.processLogDir(id)
	if err != nil {
		return newProcessLogsPage(nil, logging.Page{}), nil
	}
	if limit <= 0 {
		limit = logPageLines
	}
	page, err := logging.Before(dir, logging.Cursor{File: file, Offset: offset}, limit)
	if err != nil {
		return newProcessLogsPage(nil, logging.Page{}), err
	}
	return newProcessLogsPage(page.Lines, page), nil
}

// GetProcessLogsSince returns the lines written after the given cursor. A stale
// cursor asks the frontend to reload the newest page.
func (a *App) GetProcessLogsSince(id string, file string, offset int64) (ProcessLogsDelta, error) {
	defer a.recoverPanic("GetProcessLogsSince")
	if file != "" && !validLogFileName(file) {
		return ProcessLogsDelta{Entries: []ProcessLogLine{}, Stale: true}, nil
	}
	dir, err := a.processLogDir(id)
	if err != nil {
		return ProcessLogsDelta{Entries: []ProcessLogLine{}, Stale: true}, nil
	}
	lines, next, stale, err := logging.Since(dir, logging.Cursor{File: file, Offset: offset})
	if err != nil {
		return ProcessLogsDelta{Entries: []ProcessLogLine{}, End: next, Stale: stale}, err
	}
	return ProcessLogsDelta{
		Entries: toProcessLogLines(lines),
		End:     next,
		Stale:   stale,
	}, nil
}

// SaveProcessLogsToFile saves every retained line of a process through the
// native save dialog. The file is capped at logExportMaxBytes; when the cap is
// reached the oldest lines are dropped and the file says so.
func (a *App) SaveProcessLogsToFile(id string, processName string) error {
	defer a.recoverPanic("SaveProcessLogsToFile")
	dir, err := a.processLogDir(id)
	if err != nil {
		return err
	}
	lines, err := logging.All(dir)
	if err != nil {
		return err
	}
	content, truncated := joinExportLines(lines)
	if truncated {
		content = "（日志过大，仅导出最近的部分）\n" + content
	}
	return a.saveTextWithDialog(fmt.Sprintf("%s-logs.txt", processName), content)
}

func newProcessLogsPage(lines []logging.LogLine, page logging.Page) ProcessLogsPage {
	return ProcessLogsPage{
		Entries: toProcessLogLines(lines),
		Start:   page.Start,
		End:     page.End,
		HasMore: page.HasMore,
	}
}

func toProcessLogLines(lines []logging.LogLine) []ProcessLogLine {
	out := make([]ProcessLogLine, 0, len(lines))
	for _, line := range lines {
		entry, ok := logging.ParseLine(line.Text)
		parsed := ProcessLogLine{
			File:   line.File,
			Offset: line.Offset,
			Stream: entry.Stream,
			Line:   entry.Line,
			Raw:    !ok,
		}
		if ok {
			parsed.Timestamp = entry.Timestamp.Format(time.RFC3339)
		}
		out = append(out, parsed)
	}
	return out
}

// validLogFileName accepts only a base name ending in .log. It keeps a hostile
// or buggy frontend from pointing the reader at a path outside the log
// directory.
func validLogFileName(file string) bool {
	return file != "" && file == filepath.Base(file) && strings.HasSuffix(file, ".log")
}

// joinExportLines joins retained lines into the exported text, keeping the
// newest lines when the byte cap would be exceeded.
func joinExportLines(lines []logging.LogLine) (string, bool) {
	total := 0
	start := len(lines)
	for start > 0 {
		size := len(lines[start-1].Text) + 1
		if total+size > logExportMaxBytes {
			break
		}
		total += size
		start--
	}
	var builder strings.Builder
	builder.Grow(total)
	for _, line := range lines[start:] {
		builder.WriteString(line.Text)
		builder.WriteByte('\n')
	}
	return builder.String(), start > 0
}

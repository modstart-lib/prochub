package logging

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeReadFile(t *testing.T, dir, name string, lines []string, modOffset time.Duration) string {
	t.Helper()
	path := filepath.Join(dir, name)
	content := ""
	for _, line := range lines {
		content += line + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write log file failed: %v", err)
	}
	mod := time.Now().Add(modOffset)
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatalf("chtimes failed: %v", err)
	}
	return path
}

func TestTailReturnsNewestPage(t *testing.T) {
	dir := t.TempDir()
	writeReadFile(t, dir, "a.log", []string{"a1", "a2"}, time.Second)
	writeReadFile(t, dir, "b.log", []string{"b1", "b2", "b3"}, 2*time.Second)

	page, err := Tail(dir, 2)
	if err != nil {
		t.Fatalf("Tail failed: %v", err)
	}
	if len(page.Lines) != 2 || page.Lines[0].Text != "b2" || page.Lines[1].Text != "b3" {
		t.Fatalf("unexpected tail: %+v", page.Lines)
	}
	if !page.HasMore {
		t.Fatal("expected older lines to be reported when the newest file was cut")
	}
	if page.End.File != "b.log" || page.End.Offset == 0 {
		t.Fatalf("unexpected end cursor: %+v", page.End)
	}

	// A limit larger than the retained lines returns everything with no more.
	all, err := Tail(dir, 100)
	if err != nil {
		t.Fatalf("Tail failed: %v", err)
	}
	if len(all.Lines) != 5 || all.HasMore {
		t.Fatalf("unexpected full tail: %d lines, hasMore=%v", len(all.Lines), all.HasMore)
	}
}

func TestTailDoesNotReturnPartialLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.log")
	if err := os.WriteFile(path, []byte("done\nhalf"), 0o644); err != nil {
		t.Fatal(err)
	}

	page, err := Tail(dir, 10)
	if err != nil {
		t.Fatalf("Tail failed: %v", err)
	}
	if len(page.Lines) != 1 || page.Lines[0].Text != "done" {
		t.Fatalf("partial line should be held back, got %+v", page.Lines)
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("-line\n"); err != nil {
		t.Fatal(err)
	}
	file.Close()

	lines, next, stale, err := Since(dir, page.End)
	if err != nil || stale {
		t.Fatalf("Since failed: %v stale=%v", err, stale)
	}
	if len(lines) != 1 || lines[0].Text != "half-line" {
		t.Fatalf("completed partial line should appear once, got %+v", lines)
	}
	if next.File != "a.log" || next.Offset <= page.End.Offset {
		t.Fatalf("cursor should advance, got %+v", next)
	}
}

func TestBeforePagesBackwards(t *testing.T) {
	dir := t.TempDir()
	writeReadFile(t, dir, "a.log", []string{"a1", "a2"}, time.Second)
	writeReadFile(t, dir, "b.log", []string{"b1", "b2", "b3"}, 2*time.Second)

	page, err := Tail(dir, 2)
	if err != nil {
		t.Fatalf("Tail failed: %v", err)
	}
	older, err := Before(dir, page.Start, 2)
	if err != nil {
		t.Fatalf("Before failed: %v", err)
	}
	if len(older.Lines) != 2 || older.Lines[0].Text != "a2" || older.Lines[1].Text != "b1" {
		t.Fatalf("unexpected earlier page: %+v", older.Lines)
	}
	if !older.HasMore {
		t.Fatal("expected more lines before the earlier page")
	}

	rest, err := Before(dir, older.Start, 10)
	if err != nil {
		t.Fatalf("Before failed: %v", err)
	}
	if len(rest.Lines) != 1 || rest.Lines[0].Text != "a1" || rest.HasMore {
		t.Fatalf("unexpected final page: %+v hasMore=%v", rest.Lines, rest.HasMore)
	}
}

func TestSinceReturnsNewLinesOnly(t *testing.T) {
	dir := t.TempDir()
	path := writeReadFile(t, dir, "a.log", []string{"one"}, time.Second)

	page, err := Tail(dir, 10)
	if err != nil {
		t.Fatalf("Tail failed: %v", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("two\nthree\n")
	file.Close()

	lines, next, stale, err := Since(dir, page.End)
	if err != nil || stale {
		t.Fatalf("Since failed: %v stale=%v", err, stale)
	}
	if len(lines) != 2 || lines[0].Text != "two" || lines[1].Text != "three" {
		t.Fatalf("unexpected new lines: %+v", lines)
	}

	again, sameNext, stale, err := Since(dir, next)
	if err != nil || stale || len(again) != 0 || sameNext != next {
		t.Fatalf("second poll should be empty, got %+v stale=%v", again, stale)
	}
}

func TestSinceDetectsStaleCursor(t *testing.T) {
	dir := t.TempDir()
	writeReadFile(t, dir, "a.log", []string{"one"}, time.Second)

	if _, _, stale, err := Since(dir, Cursor{File: "gone.log", Offset: 0}); err != nil || !stale {
		t.Fatalf("missing file should be stale, err=%v stale=%v", err, stale)
	}
	if _, _, stale, err := Since(dir, Cursor{File: "a.log", Offset: 4096}); err != nil || !stale {
		t.Fatalf("offset past the end should be stale, err=%v stale=%v", err, stale)
	}
}

func TestSinceWithoutCursorStartsFromOldestFile(t *testing.T) {
	dir := t.TempDir()
	writeReadFile(t, dir, "a.log", []string{"old"}, time.Second)
	writeReadFile(t, dir, "b.log", []string{"new"}, 2*time.Second)

	lines, next, stale, err := Since(dir, Cursor{})
	if err != nil || stale {
		t.Fatalf("Since failed: %v stale=%v", err, stale)
	}
	if len(lines) != 2 || lines[0].Text != "old" || lines[1].Text != "new" {
		t.Fatalf("unexpected lines: %+v", lines)
	}
	if next.File != "b.log" {
		t.Fatalf("unexpected cursor: %+v", next)
	}
}

func TestAllReturnsEveryRetainedLine(t *testing.T) {
	dir := t.TempDir()
	writeReadFile(t, dir, "a.log", []string{"a1", "a2"}, time.Second)
	writeReadFile(t, dir, "b.log", []string{"b1"}, 2*time.Second)

	lines, err := All(dir)
	if err != nil {
		t.Fatalf("All failed: %v", err)
	}
	if len(lines) != 3 || lines[0].Text != "a1" || lines[2].Text != "b1" {
		t.Fatalf("unexpected all lines: %+v", lines)
	}
}

func TestParseLine(t *testing.T) {
	entry, ok := ParseLine("2026-01-02T03:04:05+08:00 stdout hello world")
	if !ok {
		t.Fatal("expected a parsed line")
	}
	if entry.Stream != "stdout" || entry.Line != "hello world" {
		t.Fatalf("unexpected entry: %+v", entry)
	}

	raw, ok := ParseLine("not a log record")
	if ok || raw.Line != "not a log record" {
		t.Fatalf("unexpected raw entry: %+v ok=%v", raw, ok)
	}
}

package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s failed: %v", path, err)
	}
	return string(data)
}

func TestWriteFileReplacesContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	if err := WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatalf("WriteFile() failed: %v", err)
	}
	if got := readFile(t, path); got != "first" {
		t.Errorf("content = %q, want %q", got, "first")
	}

	if err := WriteFile(path, []byte("second"), 0o644); err != nil {
		t.Fatalf("overwriting WriteFile() failed: %v", err)
	}
	if got := readFile(t, path); got != "second" {
		t.Errorf("content = %q, want %q", got, "second")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.json" {
		t.Errorf("directory holds %v, want only config.json", entries)
	}
}

func TestWriteFileKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits are not enforced on Windows")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	if err := WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatalf("WriteFile() failed: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() failed: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("mode = %o, want 644", got)
	}
}

// A failing write must leave the previous file untouched. Blocking the
// temporary path with a directory fails the open on every platform, including
// when the tests run as root.
func TestWriteFileFailureKeepsPreviousContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("keep me"), 0o644); err != nil {
		t.Fatalf("write initial file failed: %v", err)
	}
	if err := os.Mkdir(path+tempSuffix, 0o755); err != nil {
		t.Fatalf("create blocking directory failed: %v", err)
	}

	if err := WriteFile(path, []byte("new"), 0o644); err == nil {
		t.Fatal("WriteFile() succeeded although the temporary path was blocked")
	}
	if got := readFile(t, path); got != "keep me" {
		t.Errorf("content = %q, want the previous content", got)
	}
}

func TestQuarantinePreservesBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	corrupt := []byte(`{"processes":[{"id":"a"`)
	if err := os.WriteFile(path, corrupt, 0o644); err != nil {
		t.Fatalf("write corrupt file failed: %v", err)
	}

	target, err := Quarantine(path)
	if err != nil {
		t.Fatalf("Quarantine() failed: %v", err)
	}
	if filepath.Dir(target) != dir {
		t.Errorf("quarantined file %q is not next to the original", target)
	}
	if got := readFile(t, target); got != string(corrupt) {
		t.Errorf("quarantined content = %q, want the original bytes", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("original file still exists after quarantine, err = %v", err)
	}

	// A second incident in the same second must not overwrite the first copy.
	if err := os.WriteFile(path, []byte("second incident"), 0o644); err != nil {
		t.Fatalf("rewrite failed: %v", err)
	}
	second, err := Quarantine(path)
	if err != nil {
		t.Fatalf("second Quarantine() failed: %v", err)
	}
	if second == target {
		t.Fatalf("both incidents were stored in %q", target)
	}
	if got := readFile(t, target); got != string(corrupt) {
		t.Errorf("first preserved copy changed to %q", got)
	}
	if got := readFile(t, second); got != "second incident" {
		t.Errorf("second preserved copy = %q", got)
	}
}

func TestQuarantineMissingFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Quarantine(filepath.Join(dir, "config.json")); err == nil {
		t.Fatal("Quarantine() on a missing file returned nil error")
	}
}

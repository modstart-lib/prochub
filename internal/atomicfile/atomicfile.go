// Package atomicfile writes and preserves small configuration files.
//
// A plain os.WriteFile truncates the destination before writing, so a crash or
// power loss in that window leaves a half written file behind. Every write here
// goes to a temporary file next to the destination, is flushed to disk and then
// renamed over the destination, which leaves either the old content or the new
// content in place at any point in time.
package atomicfile

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	// renameAttempts and renameDelay cover the brief windows where Windows
	// refuses to replace a file because another process (an antivirus scanner,
	// a sync client) still holds a handle on it.
	renameAttempts = 5
	renameDelay    = 100 * time.Millisecond

	// corruptStamp names a preserved file by the second it was quarantined.
	corruptStamp = "20060102-150405"

	// tempSuffix marks the file that is being written. A leftover temporary
	// file is never read by anyone; the next write simply truncates it.
	tempSuffix = ".tmp"
)

// WriteFile replaces path with data.
//
// The content is written to path+".tmp" in the same directory, flushed with
// Sync, and only then renamed over path, so an interrupted write can never
// destroy the previous file. perm is the mode of the destination; 0644 keeps
// the configuration readable for the user, unlike os.CreateTemp's 0600.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	tmp := path + tempSuffix

	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("create %s: %w", tmp, err)
	}

	cleanup := func(step string, err error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("%s %s: %w", step, tmp, err)
	}

	if _, err := f.Write(data); err != nil {
		return cleanup("write", err)
	}
	// Sync before the rename: without it the rename may reach the disk while
	// the data is still only in the page cache.
	if err := f.Sync(); err != nil {
		return cleanup("sync", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close %s: %w", tmp, err)
	}

	if err := renameWithRetry(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}

	syncDir(filepath.Dir(path))
	return nil
}

// Quarantine moves path to a sibling named path+".corrupt-<timestamp>" and
// returns that new path, so a file that could not be parsed is preserved for
// manual recovery instead of being silently replaced by the next write.
func Quarantine(path string) (string, error) {
	target := uniqueName(path + ".corrupt-" + time.Now().Format(corruptStamp))

	if err := renameWithRetry(path, target); err != nil {
		return "", fmt.Errorf("preserve %s as %s: %w", path, target, err)
	}

	syncDir(filepath.Dir(path))
	return target, nil
}

// uniqueName returns base, or base-1, base-2, ... when a file with that name
// already exists. Quarantining twice within the same second must not overwrite
// the file preserved by the first call.
func uniqueName(base string) string {
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; i <= 99; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano())
}

// renameWithRetry renames oldpath to newpath, retrying a few times because
// Windows rejects the replacement while another process holds the destination
// open. Go's os.Rename replaces an existing destination on every platform, so
// the destination is never removed first: a gap where the file does not exist
// would look like a first run to the caller.
func renameWithRetry(oldpath, newpath string) error {
	var err error
	for attempt := 0; attempt < renameAttempts; attempt++ {
		if err = os.Rename(oldpath, newpath); err == nil {
			return nil
		}
		if attempt < renameAttempts-1 {
			time.Sleep(renameDelay)
		}
	}
	return err
}

// syncDir flushes the directory entry of a rename. It is best effort: Windows
// cannot open a directory for this, and several filesystems reject it.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

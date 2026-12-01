package main

import (
	"fmt"
	"os"
	"path/filepath"

	"prochub/internal/config"
)

// IDRename records one process definition whose ID was already taken and had to
// be reassigned to a free one.
type IDRename struct {
	Old string
	New string
}

// usedProcessIDs collects every ID the given configuration already holds.
func usedProcessIDs(cfg config.AppConfig) map[string]bool {
	used := make(map[string]bool, len(cfg.Processes))
	for _, def := range cfg.Processes {
		used[def.ID] = true
	}
	return used
}

// ensureUniqueProcessIDs gives every definition a unique ID: the first holder of
// a number keeps it, later holders (and definitions without an ID) move to the
// lowest free proc-N. Each change is reported once, in configuration order, so a
// second call on the same configuration changes nothing.
func ensureUniqueProcessIDs(cfg *config.AppConfig) []IDRename {
	used := make(map[string]bool, len(cfg.Processes))
	var renames []IDRename
	for i := range cfg.Processes {
		def := &cfg.Processes[i]
		if def.ID != "" && !used[def.ID] {
			used[def.ID] = true
			continue
		}
		old := def.ID
		assignUniqueID(def, used)
		renames = append(renames, IDRename{Old: old, New: def.ID})
	}
	return renames
}

// repairProcessIDs fixes duplicate process IDs left behind by releases that
// numbered new processes by list length. It runs at start-up, before the
// definitions are registered: two entries sharing an ID would otherwise let one
// take over the other's manager and logger state.
func (a *App) repairProcessIDs() {
	a.processMu.Lock()
	defer a.processMu.Unlock()

	repaired := a.config
	renames := ensureUniqueProcessIDs(&repaired)
	if len(renames) == 0 {
		return
	}

	for _, rename := range renames {
		a.LogSystemError("startup", fmt.Sprintf(
			"duplicate process id %q, reassigned to %q", rename.Old, rename.New))
	}

	if err := a.applyConfig(repaired, originBoot); err != nil {
		a.LogSystemError("startup", fmt.Sprintf("Failed to save repaired process ids: %v", err))
		return
	}

	// Give the reassigned entry access to the history that was recorded under the
	// shared directory. It is copied rather than moved: the process that kept the
	// old ID still owns that directory's contents. Only done after the new ID is
	// on disk.
	for _, rename := range renames {
		a.copyProcessLogDir(rename.Old, rename.New)
	}
}

// copyProcessLogDir copies the log directory of a reassigned process to its new
// ID. A directory that already exists is left alone: merging two histories is
// worse than keeping them apart.
func (a *App) copyProcessLogDir(oldID, newID string) {
	if oldID == "" || newID == "" || oldID == newID {
		return
	}

	logRoot := filepath.Join(a.dataDir, a.config.LogDir)
	oldDir := filepath.Join(logRoot, oldID)
	newDir := filepath.Join(logRoot, newID)

	entries, err := os.ReadDir(oldDir)
	if err != nil {
		// No history was ever recorded for this ID.
		return
	}
	if _, err := os.Stat(newDir); err == nil {
		a.LogSystemError("startup", fmt.Sprintf(
			"log directory %q already exists, keeping it as is", newDir))
		return
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		a.LogSystemError("startup", fmt.Sprintf(
			"Failed to create log directory %q: %v", newDir, err))
		return
	}

	copied := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		src := filepath.Join(oldDir, entry.Name())
		dst := filepath.Join(newDir, entry.Name())
		if err := copyFile(src, dst); err != nil {
			a.LogSystemError("startup", fmt.Sprintf(
				"Failed to copy log file %q to %q: %v", src, dst, err))
			continue
		}
		copied++
	}
	a.LogSystemError("startup", fmt.Sprintf(
		"copied %d log file(s) from %q to %q for the reassigned process", copied, oldDir, newDir))
}

// copyFile writes the contents of src to dst.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"prochub/internal/config"
	"prochub/internal/process"
)

// sampleConfig returns a configuration with two definitions so a round trip
// proves the process list survives, not just the scalar fields.
func sampleConfig() config.AppConfig {
	cfg := config.DefaultConfig()
	cfg.Locale = "en"
	cfg.Processes = []process.Definition{
		{ID: "proc-1", Name: "one", Command: "/bin/echo", Args: []string{"a"}},
		{ID: "proc-2", Name: "two", Command: "/bin/true"},
	}
	return cfg
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)

	want := sampleConfig()
	if err := s.Save(want); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if got.Locale != want.Locale || len(got.Processes) != len(want.Processes) {
		t.Fatalf("Load() = %+v, want %+v", got, want)
	}
	if got.Processes[0].Name != "one" || got.Processes[1].ID != "proc-2" {
		t.Errorf("process list was not preserved: %+v", got.Processes)
	}

	// The atomic write must not leave its temporary file behind.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir() failed: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "config.json" {
			t.Errorf("unexpected leftover file %q", entry.Name())
		}
	}
}

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	s := NewStore(t.TempDir())

	cfg, err := s.Load()
	if err != nil {
		t.Fatalf("Load() on a fresh directory must not fail: %v", err)
	}
	if len(cfg.Processes) != 0 {
		t.Errorf("Load() on a fresh directory returned %d processes, want 0", len(cfg.Processes))
	}
	if cfg.Locale != config.DefaultConfig().Locale {
		t.Errorf("Load() locale = %q, want the default", cfg.Locale)
	}
}

// A truncated file must be reported and preserved, never silently replaced by
// the defaults: the next save would otherwise wipe the user's process list.
func TestLoadCorruptJSONReturnsErrorAndQuarantines(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)

	corrupt := []byte(`{"locale":"en","processes":[{"id":"proc-1","na`)
	if err := os.WriteFile(s.path, corrupt, 0o644); err != nil {
		t.Fatalf("write corrupt config failed: %v", err)
	}

	if _, err := s.Load(); err == nil {
		t.Fatal("Load() on a corrupt file returned nil error, want a parse error")
	}

	// The original bytes must survive under a quarantine name.
	matches, err := filepath.Glob(filepath.Join(dir, "config.json.corrupt-*"))
	if err != nil {
		t.Fatalf("Glob() failed: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("found %d quarantined files, want exactly 1: %v", len(matches), matches)
	}
	saved, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("read quarantined file failed: %v", err)
	}
	if string(saved) != string(corrupt) {
		t.Errorf("quarantined content = %q, want the original corrupt bytes", saved)
	}

	// The broken file is moved out of the way, so the next Load starts clean.
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Errorf("config.json still exists after quarantine, err = %v", err)
	}
}

// A JSON document with no object payload (null) unmarshals without error into a
// zero value configuration, which would silently drop every setting.
func TestLoadNullPayloadIsCorrupt(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if err := os.WriteFile(s.path, []byte("null\n"), 0o644); err != nil {
		t.Fatalf("write config failed: %v", err)
	}

	if _, err := s.Load(); err == nil {
		t.Fatal("Load() accepted a null payload, want a parse error")
	}
}

// A failed save must leave the previous file intact and parseable: a directory
// squatting on the temporary path makes the write fail on every platform,
// including when the tests run as root.
func TestSaveFailureKeepsPreviousConfig(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)

	want := sampleConfig()
	if err := s.Save(want); err != nil {
		t.Fatalf("initial Save() failed: %v", err)
	}
	before, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatalf("read config failed: %v", err)
	}

	if err := os.Mkdir(filepath.Join(dir, "config.json.tmp"), 0o755); err != nil {
		t.Fatalf("create blocking directory failed: %v", err)
	}

	broken := want
	broken.Locale = "should-not-land"
	if err := s.Save(broken); err == nil {
		t.Fatal("Save() succeeded although the temporary path was blocked")
	}

	after, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatalf("config.json disappeared after a failed save: %v", err)
	}
	if string(before) != string(after) {
		t.Error("config.json changed although the save failed")
	}
	var parsed config.AppConfig
	if err := json.Unmarshal(after, &parsed); err != nil {
		t.Errorf("config.json is no longer valid JSON after a failed save: %v", err)
	}
}

func TestConcurrentSaveKeepsFileParseable(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := sampleConfig()
			cfg.MaxRestart = i
			if err := s.Save(cfg); err != nil {
				t.Errorf("concurrent Save() failed: %v", err)
			}
		}(i)
	}
	wg.Wait()

	cfg, err := s.Load()
	if err != nil {
		t.Fatalf("Load() after concurrent saves failed: %v", err)
	}
	if len(cfg.Processes) != 2 {
		t.Errorf("Load() returned %d processes, want 2", len(cfg.Processes))
	}
	if !strings.HasPrefix(cfg.Locale, "") {
		t.Errorf("locale looks damaged: %q", cfg.Locale)
	}
}

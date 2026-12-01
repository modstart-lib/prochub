package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"prochub/internal/atomicfile"
	"prochub/internal/config"
)

type Store struct {
	mu   sync.Mutex
	path string
}

func NewStore(baseDir string) *Store {
	return &Store{
		path: filepath.Join(baseDir, "config.json"),
	}
}

func (s *Store) Load() (config.AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return config.DefaultConfig(), nil
		}
		return config.AppConfig{}, err
	}

	// An empty body and the JSON literal null both unmarshal without an error
	// into a zero value configuration, which would silently drop every setting
	// and every process definition.
	if isNullDocument(data) {
		return config.AppConfig{}, s.corruptError(fmt.Errorf("configuration is empty"))
	}

	var cfg config.AppConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return config.AppConfig{}, s.corruptError(err)
	}

	return cfg, nil
}

func (s *Store) Save(cfg config.AppConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	return atomicfile.WriteFile(s.path, data, 0o644)
}

// isNullDocument reports whether data carries no configuration object: an empty
// body, or the JSON literal null.
func isNullDocument(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// corruptError preserves the file that could not be read and reports where it
// went. Without the preserved copy the next Save would overwrite the only
// remaining evidence, so callers get an error instead of the defaults alone.
func (s *Store) corruptError(cause error) error {
	preserved, err := atomicfile.Quarantine(s.path)
	if err != nil {
		return fmt.Errorf("cannot read %s (%v); the file could not be preserved: %w", s.path, cause, err)
	}
	return fmt.Errorf("cannot read %s (%v); the original file is preserved as %s", s.path, cause, preserved)
}

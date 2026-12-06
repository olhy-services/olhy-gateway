// Package store persists the gateway configuration as an atomic file.
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/olhy-services/olhy-gateway/internal/config"
)

// File is a configuration file backed store.
type File struct {
	path string
	mu   sync.Mutex
}

// New creates a store for path. The file is created on the first Save.
func New(path string) *File { return &File{path: path} }

// Path returns the backing file path.
func (f *File) Path() string { return f.path }

// Exists reports whether the backing file is present.
func (f *File) Exists() bool {
	_, err := os.Stat(f.path)
	return err == nil
}

// Load reads and validates the configuration. It returns (nil, nil) when the
// file does not exist.
func (f *File) Load() (*config.Config, error) {
	if f.path == "" {
		return nil, nil
	}
	if _, err := os.Stat(f.path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return config.Load(f.path)
}

// Save writes the configuration atomically with owner-only permissions.
func (f *File) Save(cfg *config.Config) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path == "" {
		return fmt.Errorf("store: empty path")
	}
	var (
		data []byte
		err  error
	)
	if strings.EqualFold(filepath.Ext(f.path), ".json") {
		data, err = config.MarshalJSONDoc(cfg)
	} else {
		data, err = config.MarshalYAML(cfg)
	}
	if err != nil {
		return fmt.Errorf("store: encode: %w", err)
	}
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o750); err != nil && dir != "." {
		return fmt.Errorf("store: create directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".gateway-*.tmp")
	if err != nil {
		return fmt.Errorf("store: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, f.path); err != nil {
		return fmt.Errorf("store: replace file: %w", err)
	}
	return nil
}

// RawJSON returns the configuration as indented JSON.
func RawJSON(cfg *config.Config) ([]byte, error) { return json.MarshalIndent(cfg, "", "  ") }

// Package globals persists apix's global variables scope independently of
// collections and environments. Resolution precedence is:
// Global < Collection < Environment < Data/Capture/Script.
package globals

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

const filename = "globals.json"

type fileFormat struct {
	Version   int        `json:"version"`
	Variables []model.KV `json:"variables"`
}

// Store holds global variables and optionally persists them to disk.
type Store struct {
	mu   sync.RWMutex
	path string
	vars []model.KV
}

// Open loads global variables from dir/globals.json (or starts empty if absent).
func Open(dir string) (*Store, error) {
	path := filepath.Join(dir, filename)
	s := &Store{path: path}
	var data fileFormat
	if err := storage.ReadJSON(path, &data); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return s, err
		}
		return s, nil
	}
	s.vars = slices.Clone(data.Variables)
	return s, nil
}

// NewMemory creates an in-memory global variable store for tests.
func NewMemory(initial ...model.KV) *Store {
	return &Store{vars: slices.Clone(initial)}
}

// List returns a copy of all global variables (including disabled ones).
func (s *Store) List() []model.KV {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.vars)
}

// Enabled returns only enabled global variables for variable resolution.
func (s *Store) Enabled() []model.KV {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []model.KV
	for _, kv := range s.vars {
		if !kv.Disabled && kv.Key != "" {
			out = append(out, kv)
		}
	}
	return out
}

// Save replaces the global variable list and persists it when disk-backed.
func (s *Store) Save(vars []model.KV) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.Clone(vars)
	if s.path != "" {
		if err := storage.WriteJSON(s.path, fileFormat{Version: model.SchemaVersion, Variables: cp}); err != nil {
			return err
		}
	}
	s.vars = cp
	return nil
}

// Set updates an existing global variable by key or appends a new one, then persists.
func (s *Store) Set(key, value string) error {
	if s == nil || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.Clone(s.vars)
	updated := false
	for i := len(cp) - 1; i >= 0; i-- {
		if cp[i].Key == key {
			cp[i].Value = value
			cp[i].Disabled = false
			updated = true
			break
		}
	}
	if !updated {
		cp = append(cp, model.KV{Key: key, Value: value})
	}
	if s.path != "" {
		if err := storage.WriteJSON(s.path, fileFormat{Version: model.SchemaVersion, Variables: cp}); err != nil {
			return err
		}
	}
	s.vars = cp
	return nil
}

// Unset removes all global variables matching key, then persists.
func (s *Store) Unset(key string) error {
	if s == nil || key == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := slices.DeleteFunc(slices.Clone(s.vars), func(kv model.KV) bool {
		return kv.Key == key
	})
	if s.path != "" {
		if err := storage.WriteJSON(s.path, fileFormat{Version: model.SchemaVersion, Variables: cp}); err != nil {
			return err
		}
	}
	s.vars = cp
	return nil
}

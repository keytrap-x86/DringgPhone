// Package prefs is the small string key/value mechanism the theme and language
// controllers persist through. It holds three things: the KV interface they
// depend on, Store (one JSON object of string values in a file whose path the
// CALLER chooses, written atomically with mode 0600) and Memory (tests and
// previews).
//
// What this package deliberately does not do: pick a file location or define
// the on-disk format of DringgPhone's user preferences. That format is defined
// elsewhere; the app either gives Store a path it owns or implements KV on top of
// its own preferences. The source app's default path (<UserConfigDir>/dringg/
// native-ui/preferences.json) was not carried over, so this module never
// writes to, or reads from, the user data folders of the production apps.
//
// Concurrency: a Store is safe for concurrent use inside one process. A
// missing, empty or corrupt file reads as empty; a later Set rewrites it.
package prefs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Store reads and writes string preferences in one JSON file.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore returns a store backed by path. It touches no file until the first
// Get or Set.
func NewStore(path string) *Store { return &Store{path: path} }

// Path returns the file of the store.
func (s *Store) Path() string { return s.path }

func (s *Store) read() map[string]string {
	values := map[string]string{}
	data, err := os.ReadFile(s.path)
	if err != nil || len(data) == 0 {
		return values
	}
	if json.Unmarshal(data, &values) != nil || values == nil {
		return map[string]string{}
	}
	return values
}

// Get returns the value of key; ok is false when it is absent or unreadable.
func (s *Store) Get(key string) (value string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok = s.read()[key]
	return
}

// Set stores value under key, replacing the file atomically.
func (s *Store) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return errors.New("preferences: no file path")
	}
	values := s.read()
	values[key] = value
	data, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".preferences-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o600); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, s.path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// Memory is an in-memory store for tests and previews.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
}

// Get implements the reader side of KV.
func (m *Memory) Get(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[key]
	return v, ok
}

// Set implements the writer side of KV.
func (m *Memory) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[key] = value
	return nil
}

// KV is what the theme and language controllers need from a store. *Store and
// *Memory satisfy it.
type KV interface {
	Get(key string) (string, bool)
	Set(key, value string) error
}

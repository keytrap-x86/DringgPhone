package prefs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "preferences.json")
	s := NewStore(path)
	if _, ok := s.Get("test.pref.appearance"); ok {
		t.Fatal("missing file must read as empty")
	}
	if err := s.Set("test.pref.appearance", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("test.pref.language", "fr"); err != nil {
		t.Fatal(err)
	}
	again := NewStore(path)
	if v, _ := again.Get("test.pref.appearance"); v != "dark" {
		t.Errorf("theme = %q", v)
	}
	if v, _ := again.Get("test.pref.language"); v != "fr" {
		t.Errorf("language = %q", v)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, %v", info.Mode(), err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("temporary files left: %v", entries)
	}
}

func TestCorruptFileReadsEmptyAndIsReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	s := NewStore(path)
	if _, ok := s.Get("k"); ok {
		t.Fatal("corrupt file must read as empty")
	}
	if err := s.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Get("k"); v != "v" {
		t.Errorf("v = %q", v)
	}
}

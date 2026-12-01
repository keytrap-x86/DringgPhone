package ringtonestore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func writeSrc(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "My Song.MP3")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestImportHappyPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "ringtones")
	s := New(dir)
	want := []byte("RIFFdata")
	src := writeSrc(t, want)
	name, got, err := s.Import(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidName(name) || !bytes.Equal(got, want) {
		t.Fatalf("name %q data %q", name, got)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(dir, name)); fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode %v", fi.Mode().Perm())
		}
		if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
			t.Errorf("dir mode %v", fi.Mode().Perm())
		}
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(name); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("load after source removal: %v %q", err, got)
	}
	if n := names(t, dir); len(n) != 1 {
		t.Fatalf("dir content %v", n)
	}
}

func TestImportSourceErrors(t *testing.T) {
	tmp := t.TempDir()
	big := filepath.Join(tmp, "big")
	f, _ := os.Create(big)
	if err := f.Truncate(MaxFileBytes + 1); err != nil {
		t.Skip("sparse files unsupported:", err)
	}
	f.Close()
	empty := filepath.Join(tmp, "empty")
	os.WriteFile(empty, nil, 0o644)
	cases := []struct {
		name string
		src  string
		want error
	}{
		{"missing", filepath.Join(tmp, "nope"), ErrUnreadable},
		{"empty path", "", ErrUnreadable},
		{"directory", tmp, ErrUnreadable},
		{"empty", empty, ErrUnreadable},
		{"too large", big, ErrTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "r")
			_, _, err := New(dir).Import(c.src, nil)
			if !errors.Is(err, c.want) {
				t.Fatalf("err %v", err)
			}
			if n := names(t, dir); len(n) != 0 {
				t.Fatalf("left %v", n)
			}
		})
	}
}

func TestImportMaxSizeAccepted(t *testing.T) {
	src := writeSrc(t, bytes.Repeat([]byte{1}, MaxFileBytes))
	if _, _, err := New(filepath.Join(t.TempDir(), "r")).Import(src, nil); err != nil {
		t.Fatal(err)
	}
}

func TestImportSymlinkSource(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	src := writeSrc(t, []byte("abc"))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if _, got, err := New(filepath.Join(t.TempDir(), "r")).Import(link, nil); err != nil || string(got) != "abc" {
		t.Fatalf("%v %q", err, got)
	}
}

func TestImportValidateErrorUnchanged(t *testing.T) {
	sentinel := errors.New("not audio")
	dir := filepath.Join(t.TempDir(), "r")
	_, _, err := New(dir).Import(writeSrc(t, []byte("x")), func([]byte) error { return sentinel })
	if err != sentinel {
		t.Fatalf("err %v", err)
	}
	if n := names(t, dir); len(n) != 0 {
		t.Fatalf("left %v", n)
	}
}

func TestEmptyDir(t *testing.T) {
	s := New("")
	src := writeSrc(t, []byte("x"))
	if _, _, err := s.Import(src, nil); err == nil {
		t.Error("Import")
	}
	if _, err := s.Load("ringtone-" + strings.Repeat("a", 32) + ".dat"); err == nil {
		t.Error("Load")
	}
	if err := s.Remove("ringtone-" + strings.Repeat("a", 32) + ".dat"); err == nil {
		t.Error("Remove")
	}
	if err := s.Sweep(""); err == nil {
		t.Error("Sweep")
	}
}

func TestImportDirNotCreatable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	os.WriteFile(blocker, []byte("x"), 0o600)
	_, _, err := New(filepath.Join(blocker, "r")).Import(writeSrc(t, []byte("x")), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if errors.Is(err, ErrUnreadable) || errors.Is(err, ErrTooLarge) {
		t.Fatalf("should be a plain error: %v", err)
	}
	if fi, _ := os.Stat(blocker); fi == nil || !fi.Mode().IsRegular() {
		t.Fatal("blocker disturbed")
	}
}

func TestTwoImportsDistinct(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	s := New(dir)
	src := writeSrc(t, []byte("x"))
	a, _, err := s.Import(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.Import(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("same name")
	}
	if _, err := s.Load(a); err != nil {
		t.Fatalf("previous gone: %v", err)
	}
	if err := s.Remove(a); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(a); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("after remove: %v", err)
	}
	if _, err := s.Load(b); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidNames(t *testing.T) {
	good := "ringtone-" + strings.Repeat("0a9f", 8) + ".dat"
	bad := []string{
		"", ".", "..", "../x", "../" + good, "/etc/passwd", `C:\x`, `..\x`, "sub/" + good, `sub\` + good,
		good + "\x00", "ringtone-" + strings.Repeat("A", 32) + ".dat", "ringtone-" + strings.Repeat("a", 31) + ".dat",
		"ringtone-" + strings.Repeat("a", 33) + ".dat", "ringtone-" + strings.Repeat("g", 32) + ".dat",
		"ringtone-" + strings.Repeat("a", 32) + ".mp3", " " + good, good + " ", ".ringtone-123.tmp",
	}
	if !ValidName(good) {
		t.Fatal("good name rejected")
	}
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim")
	os.WriteFile(victim, []byte("x"), 0o600)
	s := New(filepath.Join(dir, "r"))
	for _, n := range bad {
		if ValidName(n) {
			t.Errorf("ValidName(%q)", n)
		}
		if _, err := s.Load(n); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Load(%q): %v", n, err)
		}
		if err := s.Remove(n); !errors.Is(err, ErrInvalidName) {
			t.Errorf("Remove(%q): %v", n, err)
		}
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatal(err)
	}
}

func TestLoadProblems(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	os.MkdirAll(dir, 0o700)
	s := New(dir)
	mk := func(c string) string { return "ringtone-" + strings.Repeat(c, 32) + ".dat" }
	if _, err := s.Load(mk("a")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("missing: %v", err)
	}
	os.WriteFile(filepath.Join(dir, mk("b")), nil, 0o600)
	if _, err := s.Load(mk("b")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("empty: %v", err)
	}
	f, _ := os.Create(filepath.Join(dir, mk("c")))
	if f.Truncate(MaxFileBytes+1) == nil {
		if _, err := s.Load(mk("c")); !errors.Is(err, ErrTooLarge) {
			t.Errorf("large: %v", err)
		}
	}
	f.Close()
	os.Mkdir(filepath.Join(dir, mk("d")), 0o700)
	if _, err := s.Load(mk("d")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("dir: %v", err)
	}
	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "t")
		os.WriteFile(target, []byte("secret"), 0o600)
		if err := os.Symlink(target, filepath.Join(dir, mk("e"))); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(mk("e")); !errors.Is(err, ErrUnreadable) {
			t.Errorf("symlink: %v", err)
		}
	}
}

func TestRemoveOnlyThatFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	s := New(dir)
	src := writeSrc(t, []byte("x"))
	a, _, _ := s.Import(src, nil)
	b, _, _ := s.Import(src, nil)
	if err := s.Remove(a); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(a); err != nil {
		t.Fatalf("missing should be ok: %v", err)
	}
	if n := names(t, dir); len(n) != 1 || n[0] != b {
		t.Fatalf("left %v", n)
	}
}

func TestSweep(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	s := New(dir)
	src := writeSrc(t, []byte("x"))
	a, _, _ := s.Import(src, nil)
	keep, _, _ := s.Import(src, nil)
	// Simulated interrupted copy.
	os.WriteFile(filepath.Join(dir, ".ringtone-xyz.tmp"), []byte("half"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("n"), 0o600)
	os.Mkdir(filepath.Join(dir, "sub"), 0o700)
	os.Mkdir(filepath.Join(dir, "ringtone-"+strings.Repeat("d", 32)+".dat"), 0o700)
	var linkName, target string
	if runtime.GOOS != "windows" {
		target = filepath.Join(t.TempDir(), "target")
		os.WriteFile(target, []byte("keep me"), 0o600)
		linkName = "ringtone-" + strings.Repeat("e", 32) + ".dat"
		if err := os.Symlink(target, filepath.Join(dir, linkName)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sweep(keep); err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, n := range names(t, dir) {
		have[n] = true
	}
	for _, n := range []string{keep, "notes.txt", "sub", "ringtone-" + strings.Repeat("d", 32) + ".dat"} {
		if !have[n] {
			t.Errorf("%s was removed", n)
		}
	}
	for _, n := range []string{a, ".ringtone-xyz.tmp", linkName} {
		if n != "" && have[n] {
			t.Errorf("%s survived", n)
		}
	}
	if target != "" {
		if b, err := os.ReadFile(target); err != nil || string(b) != "keep me" {
			t.Errorf("link target touched: %v %q", err, b)
		}
	}
	if err := s.Sweep(""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(keep); !errors.Is(err, ErrUnreadable) {
		t.Errorf("Sweep(\"\") kept: %v", err)
	}
	if err := New(filepath.Join(t.TempDir(), "absent")).Sweep(""); err != nil {
		t.Errorf("missing dir: %v", err)
	}
}

func TestConcurrent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	s := New(dir)
	src := writeSrc(t, []byte("payload"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				name, _, err := s.Import(src, nil)
				if err != nil {
					t.Error(err)
					return
				}
				// A concurrent Sweep may legitimately delete the file again.
				if _, err := s.Load(name); err != nil && !errors.Is(err, ErrUnreadable) {
					t.Error(err)
				}
				if (i+j)%3 == 0 {
					if err := s.Sweep(name); err != nil {
						t.Error(err)
					}
				}
			}
		}(i)
	}
	wg.Wait()
	if err := s.Sweep(""); err != nil {
		t.Fatal(err)
	}
	if n := names(t, dir); len(n) != 0 {
		t.Fatalf("left %v", n)
	}
}

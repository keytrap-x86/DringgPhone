package dgcore

import (
	"os"
	"path/filepath"
	"testing"
)

// The packaged-library lookup (docs/packaging.md): the embedded location wins only in its own layout, beside-the-executable
// stays a fallback, and the first candidate names the expected place when nothing exists. Pure: no library is loaded.
func TestResolveBeside(t *testing.T) {
	j := filepath.Join
	macos := j("/app/Contents", "Frameworks", libFileName)
	beside := j("/app/Contents/MacOS", libFileName)
	for _, tt := range []struct {
		name string
		goos string
		dir  string
		have []string
		want string
	}{
		{"darwin embedded first", "darwin", "/app/Contents/MacOS", []string{macos, beside}, macos},
		{"darwin beside fallback", "darwin", "/app/Contents/MacOS", []string{beside}, beside},
		{"darwin none names Frameworks", "darwin", "/app/Contents/MacOS", nil, macos},
		{"darwin bare binary ignores a sibling Frameworks", "darwin", "/x/bin", []string{j("/x", "Frameworks", libFileName)}, j("/x/bin", libFileName)},
		{"darwin MacOS not under Contents", "darwin", "/x/MacOS", []string{j("/x", "Frameworks", libFileName)}, j("/x/MacOS", libFileName)},
		{"linux lib beside", "linux", "/o", []string{j("/o", "lib", libFileName)}, j("/o", "lib", libFileName)},
		{"linux bin/../lib", "linux", "/o/bin", []string{j("/o", "lib", libFileName)}, j("/o", "lib", libFileName)},
		{"linux ../lib refused outside bin", "linux", "/o/sbin", []string{j("/o", "lib", libFileName)}, j("/o/sbin", "lib", libFileName)},
		{"linux none", "linux", "/o", nil, j("/o", "lib", libFileName)},
		{"windows beside only", "windows", `C:\app`, nil, j(`C:\app`, libFileName)},
	} {
		have := map[string]bool{}
		for _, h := range tt.have {
			have[h] = true
		}
		if got := resolveBeside(tt.dir, tt.goos, func(p string) bool { return have[p] }); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

// A link to the program in another folder must find the library of the real installation, never one beside the link.
func TestResolveForExecutableFollowsSymlinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	macos := filepath.Join(root, "App.app", "Contents", "MacOS")
	fw := filepath.Join(root, "App.app", "Contents", "Frameworks")
	for _, d := range []string{macos, fw, filepath.Join(root, "links")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(macos, "prog")
	lib := filepath.Join(fw, libFileName)
	for _, f := range []string{exe, lib, filepath.Join(root, "links", libFileName)} { // a decoy beside the link
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "links", "prog")
	if err := os.Symlink(exe, link); err != nil {
		t.Skip("symbolic links unavailable:", err)
	}
	if got := resolveForExecutable(link, "darwin", isFile); got != lib {
		t.Errorf("got %q, want %q", got, lib)
	}
}

// A bare binary in a folder with a sibling Frameworks folder does not use it.
func TestBareBinaryIgnoresSiblingFrameworks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(root, "bin")
	for _, d := range []string{bin, filepath.Join(root, "Frameworks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(bin, "prog")
	for _, f := range []string{exe, filepath.Join(root, "Frameworks", libFileName)} {
		if err := os.WriteFile(f, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := resolveForExecutable(exe, "darwin", isFile), filepath.Join(bin, libFileName); got != want {
		t.Errorf("got %q, want %q (the first candidate: nothing exists)", got, want)
	}
}

// DRINGG_CORE_LIB: development builds only, absolute path of an existing regular file; release builds ignore it.
func TestDefaultPathEnvOverride(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "lib")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if releaseBuild || staticallyLinkedCore {
		t.Setenv(EnvLibPath, "relative/lib")
		p, err := DefaultPath()
		if err != nil {
			t.Fatalf("a release build must ignore %s, got error %v", EnvLibPath, err)
		}
		if staticallyLinkedCore {
			executable, err := os.Executable()
			if err != nil || p != executable {
				t.Errorf("a static build must resolve its own executable, got %q (executable %q, error %v)", p, executable, err)
			}
		} else if filepath.Base(p) != libFileName {
			t.Errorf("a release build must resolve the packaged name, got %q", p)
		}
		t.Setenv(EnvLibPath, file)
		if p, _ := DefaultPath(); p == file {
			t.Error("a release build used the override")
		}
		return
	}
	t.Setenv(EnvLibPath, file)
	if p, err := DefaultPath(); err != nil || p != file {
		t.Fatalf("absolute existing file: got %q, %v", p, err)
	}
	for name, v := range map[string]string{
		"relative":  "lib",
		"dot":       "./lib",
		"missing":   filepath.Join(dir, "nope"),
		"directory": dir,
	} {
		t.Setenv(EnvLibPath, v)
		if p, err := DefaultPath(); err == nil {
			t.Errorf("%s: accepted %q (%q)", name, v, p)
		}
	}
}

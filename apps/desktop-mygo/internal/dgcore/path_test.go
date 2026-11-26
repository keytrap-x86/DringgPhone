package dgcore

import (
	"path/filepath"
	"testing"
)

// The packaged-library lookup (docs/packaging.md): the embedded location wins, beside-the-executable stays a fallback,
// and the first candidate names the expected place when nothing exists. Pure: no library is loaded.
func TestResolveBeside(t *testing.T) {
	macos := filepath.Join("/app/Contents/MacOS", "..", "Frameworks", libFileName)
	beside := filepath.Join("/app/Contents/MacOS", libFileName)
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
		{"linux lib beside", "linux", "/o", []string{filepath.Join("/o", "lib", libFileName)}, filepath.Join("/o", "lib", libFileName)},
		{"linux bin/../lib", "linux", "/o/bin", []string{filepath.Join("/o/bin", "..", "lib", libFileName)}, filepath.Join("/o/bin", "..", "lib", libFileName)},
		{"linux none", "linux", "/o", nil, filepath.Join("/o", "lib", libFileName)},
		{"windows beside only", "windows", `C:\app`, nil, filepath.Join(`C:\app`, libFileName)},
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

func TestDefaultPathHonoursEnv(t *testing.T) {
	t.Setenv(EnvLibPath, "/x/lib.dylib")
	if p, err := DefaultPath(); err != nil || p != "/x/lib.dylib" {
		t.Fatalf("got %q, %v", p, err)
	}
}

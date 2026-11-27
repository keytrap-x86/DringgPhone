//go:build windows && mygo_static

package dgcore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaticDefaultPathIgnoresLibraryOverride(t *testing.T) {
	for _, override := range []string{"relative/dringg.dll", filepath.Join(t.TempDir(), "dringg.dll")} {
		t.Setenv(EnvLibPath, override)
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		got, err := DefaultPath()
		if err != nil || got != executable {
			t.Fatalf("DefaultPath = %q, %v; want the running executable %q", got, err, executable)
		}
	}
}

func TestStaticLoadRejectsOtherImages(t *testing.T) {
	for _, path := range []string{"dringg.dll", filepath.Join(t.TempDir(), "dringg.dll")} {
		if err := Load(path); err == nil || !strings.Contains(err.Error(), "only accepts its own executable") {
			t.Fatalf("Load(%q) = %v; want explicit static-image rejection", path, err)
		}
	}
}

func TestStaticCoreBindsAllFunctionsFromExecutable(t *testing.T) {
	t.Setenv(EnvLibPath, filepath.Join(t.TempDir(), "untrusted.dll"))
	if err := Load(""); err != nil {
		t.Fatal(err)
	}
	if Version() == "" {
		t.Fatal("the linked core returned an empty version")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if loadedPath != executable {
		t.Fatalf("bound %q, want the current executable %q", loadedPath, executable)
	}
	if err := Load(executable); err != nil {
		t.Fatalf("the same process image did not load idempotently: %v", err)
	}
}

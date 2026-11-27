package instance

import (
	"path/filepath"
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

// PLAT-215: pin the Go-only cache environment fallback without accepting its
// difference from the Rust environment-variable inventory.
func TestCacheEnvironmentUsesOnlyAbsoluteXDGAndHomeFallbacks(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	root := t.TempDir()
	cache, home := filepath.Join(root, "cache"), filepath.Join(root, "home", "owner")
	vars := map[string]string{"XDG_CACHE_HOME": cache, "HOME": home, "TMPDIR": filepath.Join(root, "ignored")}
	lookup := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	if got := EnvFromProcess("linux", id, "", lookup).CacheDir; got != cache {
		t.Fatal("absolute XDG cache was not used")
	}
	vars["XDG_CACHE_HOME"] = "relative"
	if got := EnvFromProcess("linux", id, "", lookup).CacheDir; got != filepath.Join(home, ".cache") {
		t.Fatal("relative XDG cache did not fall back to HOME")
	}
	vars["HOME"] = "relative"
	if got := EnvFromProcess("linux", id, "", lookup).CacheDir; got != "" {
		t.Fatal("relative HOME or TMPDIR was used as cache")
	}
	vars["HOME"] = home
	macHome := filepath.Join(root, "Users", "owner")
	got := EnvFromProcess("darwin", id, filepath.Join(macHome, "Library", "Application Support", "DringgPhoneDesktop.dev"), lookup)
	if got.cacheDir() != filepath.Join(macHome, "Library", "Caches") {
		t.Fatal("macOS identity data folder did not determine the cache base")
	}
	got = EnvFromProcess("darwin", id, filepath.Join(root, "unusual", "data"), lookup)
	if got.CacheDir != filepath.Join(home, "Library", "Caches") {
		t.Fatal("macOS HOME fallback changed")
	}
}

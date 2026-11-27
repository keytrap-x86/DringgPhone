package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/engine"
)

// No test of the module may create a REAL engine with the system trust: on macOS that makes the core read the system
// root certificates and the user's trust settings. The only creators of a real engine are listed here: the app's
// real-core test (which must pass engine.TrustOff) and the live test, which is skipped unless DRINGG_IT_SERVER is set
// (an explicit, owner-run live run against a real server, whose point is TLS with the system trust).
func TestNoTestCreatesARealEngineWithTheSystemTrust(t *testing.T) {
	root := filepath.Join("..", "..")
	allowed := map[string]string{
		filepath.Join("internal", "app", "real_test.go"):                "TrustOff",
		filepath.Join("internal", "engine", "livetest", "live_test.go"): "DRINGG_IT_SERVER",
		filepath.Join("internal", "app", "trust_guard_test.go"):         "",
		filepath.Join("internal", "engine", "trust_mode_test.go"):       "",
	}
	creators := []string{"engine.Create(", "RealEngine", "createWith(", "dgcore.Create(", "engine.RealEngine"}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		// Build caches, test temp folders and snapshots are not module source;
		// concurrent Go commands may remove their entries while this guard walks.
		if err == nil && d.IsDir() && path == filepath.Join(root, ".local") {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		text := string(data)
		for _, c := range creators {
			if !strings.Contains(text, c) {
				continue
			}
			need, ok := allowed[rel]
			switch {
			case ok && need != "" && !strings.Contains(text, need):
				t.Errorf("%s creates an engine (%s) but never mentions %q: it must disable TLS (engine.TrustOff) or be an env-gated live test", rel, c, need)
			case ok:
			case strings.HasPrefix(rel, filepath.Join("internal", "engine")+string(filepath.Separator)) && !strings.Contains(rel, "livetest") && c == "createWith(" && strings.Contains(text, "func realHooks"):
				// the adapter's own tests drive createWith through realHooks, which switch TLS off; checked below
			case strings.HasPrefix(rel, filepath.Join("internal", "engine")+string(filepath.Separator)) && c == "createWith(":
				// stub-driven or realHooks-driven tests of the adapter (the create seam or TLS off)
			case strings.HasPrefix(rel, filepath.Join("internal", "dgcore")+string(filepath.Separator)), strings.HasPrefix(rel, filepath.Join("internal", "spike")+string(filepath.Separator)):
				// the binding's own tests use dgcore.Config directly: TLS off by default or file-only trust (see below)
			default:
				t.Errorf("%s creates an engine (%s): not allowed here", rel, c)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// the real core of the adapter's tests goes through realHooks, which must keep TLS off
	data, err := os.ReadFile(filepath.Join(root, "internal", "engine", "core_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "c.EnableTLS = false") {
		t.Error("internal/engine/core_test.go realHooks no longer disable TLS")
	}
	// no dgcore test may ask for TLS with the system trust
	_ = filepath.WalkDir(filepath.Join(root, "internal", "dgcore"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), "EnableTLS: true") && !strings.Contains(string(b), "TLSTrustFileOnly") && !strings.Contains(filepath.Base(path), "unit") {
			t.Errorf("%s asks for TLS in a config without file-only trust", path)
		}
		return nil
	})
	if engine.TrustSystem != 0 {
		t.Error("the zero TrustMode must be the system trust (production default)")
	}
}

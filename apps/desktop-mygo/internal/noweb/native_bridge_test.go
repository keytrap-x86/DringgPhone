package noweb

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNestedNativeBridgeCannotBypassWebGuard(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "nativeautomationbridge")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/egoist/mygo/dringg-native-automation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"Eval", "Capture", "NewWebView", "PlaceWebViews"} {
		code := "package bridge\nimport s \"github.com/egoist/mygo/internal/surface\"\nfunc bypass(c *s.Conn){c." + member + "()}\n"
		if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
		checker := New(Options{SyntaxOnly: true})
		if err := checker.CheckTree(root); err != nil {
			t.Fatal(err)
		}
		if !has(checker.Result(), "syntax/internal-web") {
			t.Fatalf("nested module hid member %s from guard: %v", member, checker.Result())
		}
	}
}

func TestNativeBridgeCannotHideSurfaceUseInAnotherFile(t *testing.T) {
	for _, imported := range []string{"surface", "platform"} {
		t.Run(imported, func(t *testing.T) {
			root := t.TempDir()
			// Deliberately use opposite OS suffixes: syntax coverage includes
			// every variant, even when it is inactive on the test platform.
			decl := "package bridge\nimport s \"github.com/egoist/mygo/internal/" + imported + "\"\ntype Target struct { conn *s.Conn }\n"
			if err := os.WriteFile(filepath.Join(root, "target_windows.go"), []byte(decl), 0600); err != nil {
				t.Fatal(err)
			}
			for _, member := range []string{"Eval", "Capture", "Page", "NewWindow", "NewWebView", "PlaceWebViews"} {
				code := "package bridge\nfunc(t *Target) bypass(){t.conn." + member + "()}\n"
				if err := os.WriteFile(filepath.Join(root, "use_linux.go"), []byte(code), 0600); err != nil {
					t.Fatal(err)
				}
				checker := New(Options{SyntaxOnly: true})
				if err := checker.CheckTree(root); err != nil {
					t.Fatal(err)
				}
				if !has(checker.Result(), "syntax/internal-web") {
					t.Fatalf("separate file hid member %s: %v", member, checker.Result())
				}
			}
		})
	}
}

func TestNativeBridgeImportDoesNotTaintExternalTestPackage(t *testing.T) {
	root := t.TempDir()
	for name, code := range map[string]string{
		"bridge.go":      "package bridge\nimport s \"github.com/egoist/mygo/internal/surface\"\ntype Target struct { conn *s.Conn }\n",
		"bridge_test.go": "package bridge_test\nfunc unrelated(v interface{Capture()}){v.Capture()}\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	checker := New(Options{SyntaxOnly: true})
	if err := checker.CheckTree(root); err != nil {
		t.Fatal(err)
	}
	if got := checker.Result().Findings; len(got) != 0 {
		t.Fatalf("independent external test package was tainted: %v", got)
	}
}

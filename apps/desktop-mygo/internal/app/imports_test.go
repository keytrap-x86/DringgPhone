package app

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// No file of this package imports MyGo directly: the logic is testable headless, and everything that needs the toolkit
// (the window, the OS language, the open-URL host, the main thread predicate) is passed in by main.go as values and
// functions (SystemHost). The platform packages it uses carry their own MyGo-facing files (MyGoSurface, ...).
func TestNoFileImportsMyGo(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	for _, f := range files {
		file, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			if strings.Contains(imp.Path.Value, "egoist/mygo") {
				t.Errorf("%s imports %s", f, imp.Path.Value)
			}
		}
	}
	if len(files) == 0 {
		t.Fatal("no files")
	}
	_ = os.Stdout
}

// Package noweb is the guard that keeps every web surface of MyGo out of the
// module. DringgPhone is native UI only: no window may load a page, no web view
// may be created or driven. The guard reads the Go source (it never runs it) in
// two layers, both from the standard library (go/parser, go/types):
//
//   - the syntax layer reads EVERY .go file of the module, test files and files
//     of other operating systems included, resolves import aliases (named, dot
//     and blank imports) and flags the MyGo web API by name;
//   - the type layer type-checks the files of the current platform with the real
//     MyGo packages and flags the objects themselves (the WebView functions and
//     types, WindowOptions.URL and .Page, Window.Page and its Load methods, ...),
//     wherever the value came from and whatever it was renamed to.
//
// The set of flagged names is the table in api.go, kept complete by a test that
// compares it with the exported API of the MyGo release the module uses.
//
// What it cannot see: reflection (a method looked up by a string), code
// generated at build time, and files of a build that the Go tool does not list.
// A "//go:linkname" directive, which could reach a private symbol, is refused.
package noweb

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// Finding is one use of the web surface.
type Finding struct {
	Pos   token.Position
	Layer string // "syntax" or "types"
	Rule  string // see the rules in api.go and check*.go
	Msg   string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d:%d: [%s/%s] %s", f.Pos.Filename, f.Pos.Line, f.Pos.Column, f.Layer, f.Rule, f.Msg)
}

// Options selects the layers; the zero value runs both.
type Options struct {
	SyntaxOnly bool
	TypesOnly  bool
}

// Result is what a check found and how much it covered.
type Result struct {
	Findings []Finding
	// TypeErrors are errors of the type checker (a package that does not
	// compile yet, an import that cannot be resolved). They reduce the
	// coverage of the type layer, never of the syntax layer.
	TypeErrors []string
	// Files is the number of files the syntax layer read; TypedPackages the
	// number of packages the type layer checked; MyGoFiles the number of
	// type-checked files that import MyGo.
	Files, TypedPackages, MyGoFiles int
}

// Checker holds the state shared by the directories of one run: the file set
// and the source importer, which type-checks MyGo once.
type Checker struct {
	fset *token.FileSet
	imp  types.ImporterFrom
	opt  Options
	res  Result
	seen map[string]bool
}

// New returns a Checker.
func New(o Options) *Checker {
	fset := token.NewFileSet()
	return &Checker{fset: fset, imp: importer.ForCompiler(fset, "source", nil).(types.ImporterFrom), opt: o, seen: map[string]bool{}}
}

// With returns a Checker with other options and no findings that shares the file
// set and the importer of c, so MyGo is type-checked once for all of them.
func (c *Checker) With(o Options) *Checker {
	return &Checker{fset: c.fset, imp: c.imp, opt: o, seen: map[string]bool{}}
}

// Result returns what was found so far, in file order.
func (c *Checker) Result() Result {
	r := c.res
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i].Pos, r.Findings[j].Pos
		if a.Filename != b.Filename {
			return a.Filename < b.Filename
		}
		return a.Offset < b.Offset
	})
	return r
}

func (c *Checker) add(pos token.Pos, layer, rule, msg string) {
	p := c.fset.Position(pos)
	key := fmt.Sprintf("%s:%d:%d:%s:%s", p.Filename, p.Line, p.Column, layer, rule)
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	c.res.Findings = append(c.res.Findings, Finding{Pos: p, Layer: layer, Rule: rule, Msg: msg})
}

// skipDir reports whether the directory called name, whose parent is the module
// root (atRoot) or deeper, holds no Go package of the module. The Go tool ignores
// "testdata" and names starting with "." or "_" at any depth, and so does this
// guard. "build", "docs", "vendor" and "node_modules" are build output and
// documentation only directly under the root: a package internal/x/docs or
// internal/x/build IS compiled and is checked.
func skipDir(name string, atRoot bool) bool {
	if name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
		return true
	}
	if atRoot {
		switch name {
		case "vendor", "node_modules", "build", "docs":
			return true
		}
	}
	return false
}

// CheckTree checks every directory under root that holds Go files, except
// testdata and hidden folders at any depth and build, docs, vendor and
// node_modules directly under root.
func (c *Checker) CheckTree(root string) error {
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if path != root && skipDir(d.Name(), filepath.Dir(path) == root) {
			return filepath.SkipDir
		}
		return c.CheckDir(path)
	})
}

// CheckDir checks the Go files of one directory.
func (c *Checker) CheckDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	files := map[string]*ast.File{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(c.fset, path, nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("noweb: %w", err)
		}
		files[e.Name()] = f
	}
	if len(files) == 0 {
		return nil
	}
	if !c.opt.TypesOnly {
		// Native internal types can be declared in one file and used from
		// another, including an OS variant. Propagate that capability only
		// within the exact package; an external _test package is independent.
		internalSurfacePackages := map[string]bool{}
		for _, f := range files {
			for _, spec := range f.Imports {
				p, _ := strconv.Unquote(spec.Path.Value)
				if p == mygoPath+"/internal/surface" || p == mygoPath+"/internal/platform" {
					internalSurfacePackages[f.Name.Name] = true
				}
			}
		}
		for _, f := range files {
			c.res.Files++
			c.checkSyntax(f, internalSurfacePackages[f.Name.Name])
		}
	}
	if !c.opt.SyntaxOnly {
		c.checkTypes(dir, files)
	}
	return nil
}

// checkTypes type-checks the files of the current platform (the ones the Go
// tool would build and test) as the package and, if present, its external test
// package.
func (c *Checker) checkTypes(dir string, files map[string]*ast.File) {
	bp, err := build.ImportDir(dir, 0)
	if err != nil {
		if _, ok := err.(*build.NoGoError); !ok {
			c.res.TypeErrors = append(c.res.TypeErrors, fmt.Sprintf("%s: %v", dir, err))
		}
		if bp == nil {
			return
		}
	}
	pick := func(names []string) []*ast.File {
		var out []*ast.File
		for _, n := range names {
			if f := files[n]; f != nil {
				out = append(out, f)
			}
		}
		return out
	}
	// cgo files are not type-checked (FakeImportC); they are still read by the syntax layer.
	inPkg := pick(append(append([]string{}, bp.GoFiles...), bp.TestGoFiles...))
	if len(inPkg) > 0 {
		c.typeCheck(dir, filepath.ToSlash(dir), inPkg)
	}
	if x := pick(bp.XTestGoFiles); len(x) > 0 {
		c.typeCheck(dir, filepath.ToSlash(dir)+"_test", x)
	}
}

type fromDir struct {
	imp types.ImporterFrom
	dir string
}

func (f fromDir) Import(path string) (*types.Package, error) { return f.imp.ImportFrom(path, f.dir, 0) }

func (c *Checker) typeCheck(dir, path string, files []*ast.File) {
	info := &types.Info{
		Types:      map[ast.Expr]types.TypeAndValue{},
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
	}
	var errs []string
	conf := types.Config{
		Importer:    fromDir{c.imp, dir},
		FakeImportC: true,
		Sizes:       types.SizesFor("gc", runtime.GOARCH),
		Error:       func(err error) { errs = append(errs, err.Error()) },
	}
	conf.Check(path, c.fset, files, info) // errors are collected, the info is filled as far as it goes
	c.res.TypedPackages++
	// Only the first errors of a package are kept: one missing import causes a hundred.
	if len(errs) > 3 {
		errs = append(errs[:3], fmt.Sprintf("... and %d more", len(errs)-3))
	}
	for _, e := range errs {
		c.res.TypeErrors = append(c.res.TypeErrors, e)
	}
	for _, f := range files {
		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == mygoPath || p == uiPath {
				c.res.MyGoFiles++
				break
			}
		}
	}
	c.analyzeTypes(info)
}

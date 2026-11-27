package noweb

import (
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
)

// imports is what one file binds to MyGo.
type imports struct {
	root, ui         map[string]bool // local names bound to mygo and mygo/ui
	dotRoot, dotUI   bool
	any              bool // the file imports MyGo or one of its packages
	byName           map[string]string
	otherPackageName map[string]bool // local names of every other import
}

func (c *Checker) readImports(f *ast.File) imports {
	im := imports{root: map[string]bool{}, ui: map[string]bool{}, byName: map[string]string{}, otherPackageName: map[string]bool{}}
	for _, spec := range f.Imports {
		p, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(p)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		lower := strings.ToLower(p)
		switch {
		case strings.Contains(lower, "webview") || strings.Contains(lower, "webkit") || strings.Contains(lower, "wails"):
			c.add(spec.Pos(), "syntax", "import", "import of a web technology package: "+p)
		case strings.HasPrefix(p, mygoPath+"/plugins/") && webPlugins[strings.Split(strings.TrimPrefix(p, mygoPath+"/plugins/"), "/")[0]]:
			c.add(spec.Pos(), "syntax", "import", "import of a MyGo plugin that shows or drives a web page: "+p)
		}
		switch p {
		case mygoPath:
			im.any = true
			if name == "." {
				im.dotRoot = true
			} else if name != "_" {
				im.root[name] = true
			}
		case uiPath:
			im.any = true
			if name == "." {
				im.dotUI = true
			} else if name != "_" {
				im.ui[name] = true
			}
		default:
			if strings.HasPrefix(p, mygoPath+"/") {
				im.any = true
			}
			if name != "." && name != "_" {
				im.otherPackageName[name] = true
			}
		}
	}
	return im
}

// checkSyntax applies the by-name rules to one parsed file, whatever its build
// constraints say.
func (c *Checker) checkSyntax(f *ast.File, internalSurfacePackage bool) {
	im := c.readImports(f)

	for _, cg := range f.Comments {
		for _, cm := range cg.List {
			if strings.HasPrefix(cm.Text, "//go:linkname") {
				c.add(cm.Pos(), "syntax", "linkname", "//go:linkname can reach a private symbol of MyGo")
			}
		}
	}

	// pkgSel reports the package-level name of a selector pkg.Name where pkg is a
	// local name of MyGo or MyGo/ui.
	pkgSel := func(e ast.Expr) (pkgPath, name string, ok bool) {
		switch e := e.(type) {
		case *ast.SelectorExpr:
			if id, isId := e.X.(*ast.Ident); isId {
				switch {
				case im.root[id.Name]:
					return mygoPath, e.Sel.Name, true
				case im.ui[id.Name]:
					return uiPath, e.Sel.Name, true
				}
			}
		case *ast.Ident:
			if im.dotRoot {
				return mygoPath, e.Name, true
			}
			if im.dotUI {
				return uiPath, e.Name, true
			}
		}
		return "", "", false
	}

	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if strings.Contains(strings.ToLower(n.Name), "webview") {
				c.add(n.Pos(), "syntax", "ident", "identifier "+n.Name+" names a web view")
			}
			if im.dotRoot && rootForbidden[n.Name] {
				c.add(n.Pos(), "syntax", "api", "MyGo web API "+n.Name+" (dot import)")
			}
			if im.dotUI && uiForbidden[n.Name] {
				c.add(n.Pos(), "syntax", "api", "MyGo/ui web API "+n.Name+" (dot import)")
			}
		case *ast.SelectorExpr:
			if internalSurfacePackage && internalSurfaceForbidden[n.Sel.Name] {
				c.add(n.Sel.Pos(), "syntax", "internal-web", "native bridge must not use page/capture surface member "+n.Sel.Name)
			}
			if p, name, ok := pkgSel(n); ok {
				if _, isId := n.X.(*ast.Ident); isId {
					if p == mygoPath && rootForbidden[name] || p == uiPath && uiForbidden[name] {
						c.add(n.Sel.Pos(), "syntax", "api", "MyGo web API "+name+" (through the import alias)")
					}
				}
			}
			if pageMethodNames[n.Sel.Name] {
				c.add(n.Sel.Pos(), "syntax", "member", "method "+n.Sel.Name+" drives a page")
			}
			if im.any && mygoFileMembers[n.Sel.Name] && !im.isOtherPackage(n.X) {
				c.add(n.Sel.Pos(), "syntax", "member", "selector "+n.Sel.Name+" in a file that uses MyGo: Window.Page or a Page option")
			}
		case *ast.AssignStmt:
			if im.any {
				for _, lhs := range n.Lhs {
					if s, ok := lhs.(*ast.SelectorExpr); ok && (s.Sel.Name == "URL" || s.Sel.Name == "Page") && !im.isOtherPackage(s.X) {
						c.add(s.Sel.Pos(), "syntax", "options", "assignment to a "+s.Sel.Name+" field in a file that uses MyGo: WindowOptions.URL or .Page loads a page")
					}
				}
			}
		case *ast.CompositeLit:
			c.checkLiteral(n, pkgSel)
		case *ast.CallExpr:
			if p, name, ok := pkgSel(n.Fun); ok && p == mygoPath && windowConstructors[name] {
				if len(n.Args) != 1 || !isLiteral(n.Args[0]) {
					c.add(n.Pos(), "syntax", "no-content", name+" must be given a composite literal with a Content field: a window without Content loads a page")
				}
			}
		}
		return true
	})
}

// isOtherPackage reports whether e is the local name of a package that is not
// MyGo (url.URL, http.Page...), which the member rules leave alone.
func (im imports) isOtherPackage(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && im.otherPackageName[id.Name] && !im.root[id.Name] && !im.ui[id.Name]
}

func isLiteral(e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.UnaryExpr:
			if x.Op != token.AND {
				return false
			}
			e = x.X
		case *ast.CompositeLit:
			return true
		default:
			return false
		}
	}
}

// checkLiteral looks at a literal of a MyGo options type.
func (c *Checker) checkLiteral(lit *ast.CompositeLit, pkgSel func(ast.Expr) (string, string, bool)) {
	if lit.Type == nil {
		return
	}
	p, name, ok := pkgSel(lit.Type)
	if !ok || p != mygoPath || !windowOptionTypes[name] {
		return
	}
	hasContent := false
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			c.add(el.Pos(), "syntax", "no-content", name+" literal without field names: Content cannot be checked")
			return
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		switch key.Name {
		case "Content":
			hasContent = true
			if id, isNil := kv.Value.(*ast.Ident); isNil && id.Name == "nil" {
				hasContent = false
			}
		case "URL", "Page":
			c.add(key.Pos(), "syntax", "options", name+"."+key.Name+" loads a web page")
		}
	}
	if !hasContent {
		c.add(lit.Pos(), "syntax", "no-content", name+" literal has no Content: the window would load a web page")
	}
}

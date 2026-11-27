package noweb

import (
	"go/ast"
	"go/types"
)

// analyzeTypes flags, by object identity, every use of the MyGo web surface in
// a type-checked package: objects of mygo and mygo/ui by name (package-level
// names and "Type.Member"), selections whose receiver is a web type, and
// literals of the options types.
func (c *Checker) analyzeTypes(info *types.Info) {
	for id, obj := range info.Uses {
		if obj == nil || obj.Pkg() == nil {
			continue
		}
		pp := obj.Pkg().Path()
		if pp != mygoPath && pp != uiPath {
			continue
		}
		if obj.Parent() == obj.Pkg().Scope() { // package level
			if pp == mygoPath && rootForbidden[obj.Name()] || pp == uiPath && uiForbidden[obj.Name()] {
				c.add(id.Pos(), "types", "api", "use of "+pp+"."+obj.Name())
			}
			continue
		}
		if fn, ok := obj.(*types.Func); ok {
			if owner := receiverName(fn); owner != "" {
				c.member(id, pp, owner, fn.Name())
			}
		}
	}
	for sel, s := range info.Selections {
		owner := ownerOf(s)
		if owner == nil || owner.Obj().Pkg() == nil {
			continue
		}
		pp := owner.Obj().Pkg().Path()
		if pp != mygoPath && pp != uiPath {
			continue
		}
		c.member(sel.Sel, pp, owner.Obj().Name(), s.Obj().Name())
		if pp == mygoPath && rootForbidden[owner.Obj().Name()] {
			c.add(sel.Sel.Pos(), "types", "receiver", "member "+s.Obj().Name()+" of the web type "+owner.Obj().Name())
		}
	}
	for e, tv := range info.Types {
		lit, ok := e.(*ast.CompositeLit)
		if !ok {
			continue
		}
		named := namedOf(tv.Type)
		if named == nil || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != mygoPath {
			continue
		}
		name := named.Obj().Name()
		hasContent := false
		for _, el := range lit.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if key, ok := kv.Key.(*ast.Ident); ok {
				c.member(key, mygoPath, name, key.Name)
				if key.Name == "Content" {
					hasContent = true
					if tvv, ok := info.Types[kv.Value]; ok && tvv.IsNil() {
						hasContent = false
					}
				}
			}
		}
		if windowOptionTypes[name] && !hasContent {
			c.add(lit.Pos(), "types", "no-content", name+" literal has no Content: the window would load a web page")
		}
	}
	// NewWindow(x) with an x that is not a literal cannot be shown to carry Content.
	for e := range info.Types {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			continue
		}
		var id *ast.Ident
		switch f := call.Fun.(type) {
		case *ast.SelectorExpr:
			id = f.Sel
		case *ast.Ident:
			id = f
		}
		if id == nil {
			continue
		}
		obj := info.Uses[id]
		if obj == nil || obj.Pkg() == nil || obj.Pkg().Path() != mygoPath || !windowConstructors[obj.Name()] || obj.Parent() != obj.Pkg().Scope() {
			continue
		}
		if len(call.Args) != 1 || !isLiteral(call.Args[0]) {
			c.add(call.Pos(), "types", "no-content", obj.Name()+" must be given a composite literal with a Content field: a window without Content loads a page")
		}
	}
}

func (c *Checker) member(id *ast.Ident, pkgPath, owner, member string) {
	if pkgPath == mygoPath && memberForbidden[owner+"."+member] {
		c.add(id.Pos(), "types", "member", "use of "+owner+"."+member)
	}
	if pkgPath == uiPath && memberForbidden[owner+"."+member] {
		c.add(id.Pos(), "types", "member", "use of ui."+owner+"."+member)
	}
}

func receiverName(fn *types.Func) string {
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return ""
	}
	if n := namedOf(sig.Recv().Type()); n != nil {
		return n.Obj().Name()
	}
	return ""
}

func namedOf(t types.Type) *types.Named {
	for {
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Named:
			return x
		case *types.Alias:
			t = types.Unalias(x)
		default:
			return nil
		}
	}
}

// ownerOf returns the named type that declares the selected field or method:
// the receiver, or for a promoted member the embedded type it comes from.
func ownerOf(s *types.Selection) *types.Named {
	t := s.Recv()
	idx := s.Index()
	for _, i := range idx[:len(idx)-1] {
		st, ok := namedStruct(t)
		if !ok || i >= st.NumFields() {
			return namedOf(s.Recv())
		}
		t = st.Field(i).Type()
	}
	return namedOf(t)
}

func namedStruct(t types.Type) (*types.Struct, bool) {
	for {
		switch x := t.(type) {
		case *types.Pointer:
			t = x.Elem()
		case *types.Named:
			t = x.Underlying()
		case *types.Alias:
			t = types.Unalias(x)
		case *types.Struct:
			return x, true
		default:
			return nil, false
		}
	}
}

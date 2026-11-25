package noweb

import (
	"go/types"
	"sort"
	"testing"
)

// exportedNames lists the exported package-level names of a package and its
// exported methods and fields as "Type.Member", read with the source importer.
func exportedNames(t *testing.T, path string) []string {
	t.Helper()
	pkg, err := shared.imp.Import(path)
	if err != nil {
		t.Fatalf("cannot load %s: %v", path, err)
	}
	var out []string
	for _, n := range pkg.Scope().Names() {
		o := pkg.Scope().Lookup(n)
		if !o.Exported() {
			continue
		}
		out = append(out, n)
		tn, ok := o.(*types.TypeName)
		if !ok {
			continue
		}
		ms := types.NewMethodSet(types.NewPointer(tn.Type()))
		for i := 0; i < ms.Len(); i++ {
			if m := ms.At(i).Obj(); m.Exported() {
				out = append(out, n+"."+m.Name())
			}
		}
		if st, ok := tn.Type().Underlying().(*types.Struct); ok {
			for i := 0; i < st.NumFields(); i++ {
				if f := st.Field(i); f.Exported() {
					out = append(out, n+"."+f.Name())
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

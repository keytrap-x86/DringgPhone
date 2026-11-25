package kittest

import "testing"

func TestSnapshotNameRejectsPaths(t *testing.T) {
	for _, bad := range []string{"", "..", "a/b", `a\b`, "../x", "x..y", "/abs", "a/../b", "."} {
		if checkSnapshotName(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, ok := range []string{"gallery-light-360", "tabs_1040", "a.b"} {
		if err := checkSnapshotName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
}

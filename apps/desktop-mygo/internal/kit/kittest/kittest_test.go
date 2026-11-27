package kittest

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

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

type recorder struct{ msgs []string }

func (r *recorder) Helper() {}
func (r *recorder) Errorf(f string, a ...any) {
	r.msgs = append(r.msgs, fmt.Sprintf(f, a...))
}

func TestAssertAllNamedFlagsUnnamedControls(t *testing.T) {
	named := New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Button(c, "Appeler")
			ui.ButtonBase(c.Key("icon")).Label("Raccrocher").Size(32, 32)
		})
	}, Options{})
	var r recorder
	AssertAllNamed(&r, named)
	if len(r.msgs) != 0 {
		t.Errorf("named controls reported: %v", r.msgs)
	}
	unnamed := New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.ButtonBase(c.Key("icon")).Size(32, 32) // an icon-only button without Label
		})
	}, Options{})
	r = recorder{}
	AssertAllNamed(&r, unnamed)
	if len(r.msgs) != 1 {
		t.Errorf("an unnamed icon button must be reported once: %v", r.msgs)
	}
}

func TestPixelAtMatchesPixel(t *testing.T) {
	tt := New(t, func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#336699"))
	}, Options{W: 40, H: 40})
	img := ImageOf(tt)
	for _, p := range [][2]float32{{0, 0}, {10, 20}, {39, 39}} {
		if a, b := Pixel(tt, p[0], p[1]), PixelAt(img, p[0], p[1]); a != b || !Near(a, ui.Hex("#336699"), 2) {
			t.Errorf("%v: %+v vs %+v", p, a, b)
		}
	}
}

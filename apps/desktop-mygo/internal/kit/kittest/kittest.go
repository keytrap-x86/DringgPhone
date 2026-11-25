// Package kittest holds the helpers every component and view test uses, so
// tests read the same everywhere: a Tester in light or dark, with or without
// reduced motion, pointer and keyboard helpers that settle MyGo's clock, and
// pixel reads.
//
// MyGo's Tester clock stands still until Advance: after a hover or a press,
// call Settle (or Advance past the 100 ms transition) before asserting colors.
package kittest

import (
	"fmt"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

// Options configures a test window.
type Options struct {
	W, H         int // DIPs; default 480 x 240
	Dark         bool
	ReduceMotion bool
	HighContrast bool   // the system high-contrast setting (A-51)
	Locale       string // language tag for MyGo's own controls ("en", "fr", ...); empty keeps MyGo's default
}

// New runs view headlessly. Fonts are registered, the first frames are built.
func New(t testing.TB, view func(c *ui.Context), o Options) *ui.Tester {
	t.Helper()
	if err := tokens.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	if o.W == 0 {
		o.W = 480
	}
	if o.H == 0 {
		o.H = 240
	}
	tt := ui.NewTesterWith(view, o.W, o.H, ui.TesterOptions{
		Dark:        o.Dark,
		Preferences: ui.Preferences{ReduceMotion: o.ReduceMotion, HighContrast: o.HighContrast, TextScale: 1},
	})
	if o.Locale != "" {
		tt.SetLocale(o.Locale)
	}
	tt.Frame()
	tt.Frame()
	return tt
}

// Settle advances the clock by d (default 400 ms, longer than every token)
// and builds frames until the view is quiet.
func Settle(tt *ui.Tester, d ...time.Duration) {
	step := 400 * time.Millisecond
	if len(d) > 0 {
		step = d[0]
	}
	tt.Advance(step)
	tt.Frame()
	tt.Advance(step)
	tt.Frame()
}

// Hover moves the pointer to the center of r and lets transitions finish.
func Hover(tt *ui.Tester, r ui.Rect) {
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	Settle(tt)
}

// Tab presses Tab, which moves the focus by keyboard, so focus-visible is true.
func Tab(tt *ui.Tester) {
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	Settle(tt)
}

// Pixel returns the color of the last frame at (x, y) in DIPs (the Tester
// renders at scale 1). It panics outside the image.
func Pixel(tt *ui.Tester, x, y float32) ui.Color {
	img := tt.Image()
	c := color.NRGBAModel.Convert(img.At(int(x), int(y))).(color.NRGBA)
	return ui.Color{R: c.R, G: c.G, B: c.B, A: c.A}
}

// Near reports whether two colors differ by at most tol per channel.
func Near(a, b ui.Color, tol int) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) <= tol && d(a.G, b.G) <= tol && d(a.B, b.B) <= tol
}

// SnapshotEnv names the environment variable that turns PNG snapshots on. Its
// value is the folder they are written to (this module uses .local/snapshots,
// which is git-ignored).
const SnapshotEnv = "DRINGGPHONE_SNAPSHOTS"

// Snapshot writes the last frame of tt to $DRINGGPHONE_SNAPSHOTS/<name>.png
// for review, and does nothing when the variable is unset. Snapshots are for
// looking at, never for comparing: tests assert pixels and geometry instead.
//
// name is one file name: it must not be empty or contain a path separator
// ("/" or "\\") or "..", checked even when the variable is unset so a bad name
// fails every run, not only the ones that write pictures.
func Snapshot(t testing.TB, tt *ui.Tester, name string) {
	t.Helper()
	if err := checkSnapshotName(name); err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv(SnapshotEnv)
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, tt.Image()); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// Over composites c (with alpha) over an opaque base, to compute what a
// translucent token looks like on a surface.
func Over(c, base ui.Color) ui.Color { return c.Over(base) }

func checkSnapshotName(name string) error {
	if name == "" || name == "." || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") || filepath.Base(name) != name {
		return fmt.Errorf("kittest: snapshot name %q must be a plain file name", name)
	}
	return nil
}

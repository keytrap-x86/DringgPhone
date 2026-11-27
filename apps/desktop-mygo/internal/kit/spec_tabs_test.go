package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// B-77: the tabs (13/500/1.3) are at
// least 32 high, inset by their 10 DIP padding, and turn accent when selected.
func TestTabLabelStyleInsetAndSelectionColour(t *testing.T) {
	for _, c := range []struct {
		id    string
		props TabsProps
		style tokens.TextStyle
		inset int
	}{
		{"B-77 settings", TabsProps{AccessLabel: "Cat", Tabs: []Tab{{Label: "MMMMM"}, {Label: "Autre"}}}, tokens.TextStyle{Size: 13, LineHeight: 1.3, Weight: 500}, 10},
	} {
		for _, dark := range []bool{false, true} {
			p := palette(dark)
			h, tt := newTabs(t, c.props, kittest.Options{Dark: dark, W: 600, H: 200})
			_ = h
			a, ok := tt.AccessByRole(ui.RoleTab, "MMMMM")
			if !ok {
				t.Fatalf("%s: no tab", c.id)
			}
			if a.Bounds.H != 32 {
				t.Errorf("%s dark=%v: tab %v high, want min 32", c.id, dark, a.Bounds.H)
			}
			textArea := ui.Rect{X: a.Bounds.X, Y: a.Bounds.Y, W: a.Bounds.W, H: a.Bounds.H - 5} // above the indicator
			x0, _, x1, _, ok := inkBoxAny(tt, textArea, p.Accent)
			if !ok {
				t.Fatalf("%s dark=%v: the selected tab has no accent text", c.id, dark)
			}
			rdx, _, rw, _ := referenceInkAgainst(t, "MMMMM", c.style, p.Accent, p.Surface, dark)
			if !near(x1-x0, rw, 1) {
				t.Errorf("%s dark=%v: label ink %d wide, the 13/500 style gives %d", c.id, dark, x1-x0, rw)
			}
			if d := x0 - int(a.Bounds.X) - rdx; !near(d, c.inset, 1) {
				t.Errorf("%s dark=%v: label %d from the tab edge, want %d", c.id, dark, d, c.inset)
			}
			b, _ := tt.AccessByRole(ui.RoleTab, "Autre")
			if _, _, _, _, accent := inkBoxAny(tt, ui.Rect{X: b.Bounds.X, Y: b.Bounds.Y, W: b.Bounds.W, H: b.Bounds.H - 5}, p.Accent); accent {
				t.Errorf("%s dark=%v: an unselected tab is drawn in the accent colour", c.id, dark)
			}
		}
	}
	if tokens.TabsPaddingY != 6 || tokens.TabsPaddingX != 10 || tokens.TabsMinHeight != 32 || tokens.SettingsTab.LineHeight != 1.3 {
		t.Error("tab tokens differ from ui-spec 4.3")
	}
}

// B-78: the indicator is hidden until the tab was measured, is 2 DIPs of
// accent at the bottom, and slides over 240 ms (still travelling at 60 ms).
func TestTabIndicatorHiddenThickAndSlides(t *testing.T) {
	if err := tokens.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	sel := 0
	view := func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(24).Background(env.P.Surface).Children(func() {
			Tabs(c, TabsProps{Selected: &sel, AccessLabel: "Cat", Tabs: []Tab{{Label: "Apparence"}, {Label: "Connexion"}, {Label: "Partage"}}})
		})
	}
	tt := ui.NewTesterWith(view, 600, 200, ui.TesterOptions{Preferences: ui.Preferences{TextScale: 1}})
	tt.Frame()
	bottomAccent := func(l ui.Rect) (n int) {
		img := tt.Image()
		for y := int(l.Y + l.H - 3); y < int(l.Y+l.H); y++ {
			for x := int(l.X); x < int(l.X+l.W); x++ {
				px := img.RGBAAt(x, y)
				if kittest.Near(ui.Color{R: px.R, G: px.G, B: px.B, A: 255}, tokens.Light.Accent, 10) {
					n++
				}
			}
		}
		return
	}
	// Before the tab is measured (an empty rectangle) nothing is drawn; once it is, the bar shows.
	measured := false
	hv := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		ui.Box(c).Fill().Background(env.P.Surface).Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Width(200).Height(40).Children(func() {
				tab, list := ui.Rect{}, ui.Rect{X: 0, Y: 0, W: 200, H: 40}
				if measured {
					tab = ui.Rect{X: 10, Y: 0, W: 80, H: 40}
				}
				slidingIndicator(c, env, tab, list)
			})
		})
	}, kittest.Options{W: 300, H: 100, ReduceMotion: true})
	if got := kittest.Pixel(hv, 40, 39); kittest.Near(got, tokens.Light.Accent, 10) {
		t.Errorf("the indicator is drawn before the tab was measured: %+v", got)
	}
	measured = true
	hv.Frame()
	hv.Frame()
	if got := kittest.Pixel(hv, 40, 39); !kittest.Near(got, tokens.Light.Accent, 6) {
		t.Errorf("the indicator is missing once the tab is measured: %+v", got)
	}
	tt.Frame()
	tt.Frame()
	kittest.Settle(tt)
	l, ok := tt.AccessByRole(ui.RoleTabList, "Cat")
	if !ok {
		t.Fatal("no tab list")
	}
	a, _ := tt.AccessByRole(ui.RoleTab, "Apparence")
	// Thickness: rows of the bottom edge that are accent under the selected tab.
	rows := 0
	for y := int(l.Bounds.Y + l.Bounds.H - 6); y < int(l.Bounds.Y+l.Bounds.H)+2; y++ {
		if kittest.Near(kittest.Pixel(tt, a.Bounds.X+a.Bounds.W/2, float32(y)+0.5), tokens.Light.Accent, 6) {
			rows++
		}
	}
	if rows != 2 {
		t.Errorf("indicator is %d rows thick, want 2", rows)
	}
	if bottomAccent(l.Bounds) == 0 {
		t.Error("the indicator did not appear once measured")
	}
	// Slide: select the second tab; after 60 ms the bar is still partly under the first one.
	b, _ := tt.AccessByRole(ui.RoleTab, "Connexion")
	y := l.Bounds.Y + l.Bounds.H - 1
	sel = 1
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	tt.Frame()
	atNew := func() bool {
		return kittest.Near(kittest.Pixel(tt, b.Bounds.X+b.Bounds.W-3, y), tokens.Light.Accent, 6)
	}
	if atNew() {
		t.Error("the indicator is already under the new tab after 60 ms of a 240 ms slide")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if !atNew() {
		t.Error("the indicator did not arrive after 260 ms")
	}
}

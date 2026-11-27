package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type tabsHarness struct {
	props   TabsProps
	sel     int
	res     TabsResult
	changes int
	presses int
}

func (h *tabsHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).Background(env.P.Surface).Children(func() {
		p := h.props
		p.Selected = &h.sel
		h.res = Tabs(c, p)
		if h.res.Changed {
			h.changes++
		}
		if h.res.Pressed >= 0 {
			h.presses++
		}
	})
}

func newTabs(t *testing.T, p TabsProps, o kittest.Options) (*tabsHarness, *ui.Tester) {
	h := &tabsHarness{props: p}
	if o.W == 0 {
		o.W, o.H = 1040, 300
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	return h, tt
}

func settingsTabs() TabsProps {
	return TabsProps{AccessLabel: "Catégorie de paramètres", Tabs: []Tab{
		{Label: "Apparence"}, {Label: "Connexion"}, {Label: "Partage", Disabled: true}, {Label: "Sécurité"}, {Label: "Diagnostics"}}}
}

func TestTabsRolesAndSelection(t *testing.T) {
	h, tt := newTabs(t, settingsTabs(), kittest.Options{})
	if l, ok := tt.AccessByRole(ui.RoleTabList, "Catégorie de paramètres"); !ok || l.Bounds.W == 0 {
		t.Fatalf("tab list %+v %v", l, ok)
	}
	for i, n := range []string{"Apparence", "Connexion", "Partage", "Sécurité", "Diagnostics"} {
		a, ok := tt.AccessByRole(ui.RoleTab, n)
		if !ok {
			t.Fatalf("no tab %s", n)
		}
		if a.Selected != (i == 0) {
			t.Errorf("%s selected=%v", n, a.Selected)
		}
		if a.Bounds.H < tokens.TabsMinHeight-0.5 {
			t.Errorf("%s height %v, want >= 32", n, a.Bounds.H)
		}
		if n == "Partage" && !a.Disabled {
			t.Error("disabled tab not disabled")
		}
	}
	// Padding 6 / 10 around the text, 4 DIP gap.
	a, _ := tt.AccessByRole(ui.RoleTab, "Apparence")
	b, _ := tt.AccessByRole(ui.RoleTab, "Connexion")
	if !ovApprox(b.Bounds.X-(a.Bounds.X+a.Bounds.W), tokens.TabsGap) {
		t.Errorf("gap %v, want 4", b.Bounds.X-(a.Bounds.X+a.Bounds.W))
	}
	// Strip padding: gutter 25 - 10 = 15 from the left of the column (24 padding).
	if !ovApprox(a.Bounds.X, 24+15) {
		t.Errorf("first tab at %v, want 39", a.Bounds.X)
	}
	if err := tt.Click("Connexion"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sel != 1 || h.changes != 1 {
		t.Errorf("click: sel=%d changes=%d", h.sel, h.changes)
	}
	tt.Frame()
	if h.res.Changed || h.changes != 1 {
		t.Error("Changed must be true for one frame only")
	}
	// A disabled tab rejects the pointer.
	d, _ := tt.AccessByRole(ui.RoleTab, "Partage")
	tt.ClickAt(d.Bounds.X+d.Bounds.W/2, d.Bounds.Y+d.Bounds.H/2)
	tt.Frame()
	if h.sel != 1 {
		t.Errorf("disabled tab selected: %d", h.sel)
	}
}

func TestTabsKeyboardRovingWrapHomeEnd(t *testing.T) {
	h, tt := newTabs(t, settingsTabs(), kittest.Options{})
	kittest.Tab(tt)
	if !tt.Focused("Apparence") {
		t.Fatal("first Tab must focus the selected tab")
	}
	// Roving tabindex: another Tab leaves the strip, it does not walk the tabs.
	key := func(k ui.Key) {
		tt.Key(0, k)
		tt.Frame()
		kittest.Settle(tt)
	}
	key(ui.KeyRight)
	if h.sel != 1 || !tt.Focused("Connexion") {
		t.Errorf("Right: sel=%d", h.sel)
	}
	key(ui.KeyRight) // skips the disabled Partage
	if h.sel != 3 {
		t.Errorf("Right past disabled: sel=%d, want 3", h.sel)
	}
	key(ui.KeyEnd)
	if h.sel != 4 {
		t.Errorf("End: sel=%d", h.sel)
	}
	key(ui.KeyRight) // wraps
	if h.sel != 0 {
		t.Errorf("Right at the end must wrap: sel=%d", h.sel)
	}
	key(ui.KeyLeft) // wraps back
	if h.sel != 4 {
		t.Errorf("Left at the start must wrap: sel=%d", h.sel)
	}
	key(ui.KeyHome)
	if h.sel != 0 || !tt.Focused("Apparence") {
		t.Errorf("Home: sel=%d", h.sel)
	}
}

func TestTabsIndicatorAndHover(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newTabs(t, settingsTabs(), kittest.Options{Dark: dark})
		a, _ := tt.AccessByRole(ui.RoleTab, "Apparence")
		l, _ := tt.AccessByRole(ui.RoleTabList, "Catégorie de paramètres")
		// 2 DIP accent bar at the bottom of the list, under the selected tab.
		y := l.Bounds.Y + l.Bounds.H - 1
		if got := kittest.Pixel(tt, a.Bounds.X+a.Bounds.W/2, y); !kittest.Near(got, p.Accent, 3) {
			t.Errorf("dark=%v: indicator %+v, want %+v", dark, got, p.Accent)
		}
		// Not under an unselected tab.
		b, _ := tt.AccessByRole(ui.RoleTab, "Connexion")
		if got := kittest.Pixel(tt, b.Bounds.X+b.Bounds.W/2, y); kittest.Near(got, p.Accent, 10) {
			t.Errorf("dark=%v: indicator under an unselected tab", dark)
		}
		// Hover fill on an unselected tab.
		kittest.Hover(tt, b.Bounds)
		if got := kittest.Pixel(tt, b.Bounds.X+2, b.Bounds.Y+4); !kittest.Near(got, p.Hover, 2) {
			t.Errorf("dark=%v: hover fill %+v, want %+v", dark, got, p.Hover)
		}
		_ = h
	}
}

func TestTabsIndicatorSlides(t *testing.T) {
	h, tt := newTabs(t, settingsTabs(), kittest.Options{})
	b, _ := tt.AccessByRole(ui.RoleTab, "Connexion")
	l, _ := tt.AccessByRole(ui.RoleTabList, "Catégorie de paramètres")
	y := l.Bounds.Y + l.Bounds.H - 1
	x := b.Bounds.X + b.Bounds.W/2
	h.sel = 1
	tt.Frame()
	tt.Frame()
	if got := kittest.Pixel(tt, x, y); kittest.Near(got, tokens.Light.Accent, 10) {
		t.Errorf("indicator jumped to the new tab at once: %+v", got)
	}
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, tokens.Light.Accent, 3) {
		t.Errorf("indicator did not arrive: %+v", got)
	}

	// Reduced motion: it snaps.
	h, tt = newTabs(t, settingsTabs(), kittest.Options{ReduceMotion: true})
	h.sel = 1
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, tokens.Light.Accent, 3) {
		t.Errorf("reduced motion: indicator not at once: %+v", got)
	}
}

func TestTabsEmptyAndNilAreSafe(t *testing.T) {
	h, _ := newTabs(t, TabsProps{}, kittest.Options{})
	if h.res.Pressed != -1 {
		t.Errorf("empty strip result %+v", h.res)
	}
}

// Tooltips.

func TestTooltipShowsAfterDelayAndReportsRect(t *testing.T) {
	var rects OverlayRects
	var anchor ui.Rect
	view := func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(60).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			b := Button(c, ButtonProps{Icon: IconCheck, AccessLabel: "Copier", Size: SizeIcon})
			anchor = b.Bounds()
			Tooltip(c, b, TooltipProps{Text: "Copier l’ID", Rects: &rects})
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 300, H: 200})
	a, ok := tt.Access("Copier")
	if !ok || a.Description != "Copier l’ID" {
		t.Fatalf("anchor description %+v %v", a, ok)
	}
	tt.Move(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
	tt.Frame()
	if tt.HasText("Copier l’ID") && len(rects.Rects()) > 0 {
		t.Error("tooltip must wait for the delay")
	}
	kittest.Settle(tt)
	if !tt.HasText("Copier l’ID") {
		t.Fatal("tooltip did not show after resting")
	}
	rs := rects.Rects()
	if len(rs) != 1 {
		t.Fatalf("rects %v", rs)
	}
	// Above the anchor, centered.
	if rs[0].Y+rs[0].H > anchor.Y {
		t.Errorf("tip %+v not above the anchor %+v", rs[0], anchor)
	}
	if !ovApprox(rs[0].X+rs[0].W/2, anchor.X+anchor.W/2) {
		t.Errorf("tip not centered: %+v vs %+v", rs[0], anchor)
	}
	// Escape hides it and the rect goes.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	kittest.Settle(tt)
	if tt.HasText("Copier l’ID") || len(rects.Rects()) != 0 {
		t.Errorf("tooltip still shown after Escape: rects %v", rects.Rects())
	}
	// Empty text is a no-op.
	Tooltip(nil, ui.Element{}, TooltipProps{})
}

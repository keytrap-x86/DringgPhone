package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type tabsHarness struct {
	props TabsProps
	sel   int
	res   TabsResult
	// closed and newN count the close and new presses.
	closed  []int
	newN    int
	changes int
	rects   OverlayRects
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
		if h.res.Closed >= 0 {
			h.closed = append(h.closed, h.res.Closed)
		}
		if h.res.New {
			h.newN++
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
	return TabsProps{Variant: TabsSettings, AccessLabel: "Catégorie de paramètres", Tabs: []Tab{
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

func TestTabsLibraryVariant(t *testing.T) {
	p := TabsProps{Variant: TabsLibrary, AccessLabel: "Mes ordinateurs", Tabs: []Tab{
		{Label: "Enregistrés", Icon: IconCheck}, {Label: "Récents", Icon: IconCheck}, {Label: "Mon compte", Icon: IconCheck, Right: true}}}
	h, tt := newTabs(t, p, kittest.Options{W: 480, H: 200})
	for _, n := range []string{"Enregistrés", "Récents", "Mon compte"} {
		a, ok := tt.AccessByRole(ui.RoleTab, n)
		if !ok || a.Bounds.H < 32-0.5 {
			t.Fatalf("%s: %+v %v", n, a, ok)
		}
	}
	// "Mon compte" sits at the far end (margin-left: auto).
	last, _ := tt.AccessByRole(ui.RoleTab, "Mon compte")
	l, _ := tt.AccessByRole(ui.RoleTabList, "Mes ordinateurs")
	if l.Bounds.X+l.Bounds.W-(last.Bounds.X+last.Bounds.W) > 1 {
		t.Errorf("last tab not at the end: tab %+v list %+v", last.Bounds, l.Bounds)
	}
	// ... of the strip, not only of the tabs: the list fills the strip (the
	// harness pads the 480 DIP window by 24 on each side).
	if end := last.Bounds.X + last.Bounds.W; end < 480-24-2 {
		t.Errorf("the right-aligned tab ends at %v, the strip at 456", end)
	}
	if first, _ := tt.AccessByRole(ui.RoleTab, "Récents"); first.Bounds.X+first.Bounds.W > last.Bounds.X-20 {
		t.Errorf("a gap must separate Récents %+v from Mon compte %+v", first.Bounds, last.Bounds)
	}
	if err := tt.Click("Récents"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sel != 1 {
		t.Errorf("sel %d", h.sel)
	}
}

func viewerTabs3() TabsProps {
	return TabsProps{Variant: TabsViewer, AccessLabel: "Sessions", NewLabel: "Nouvelle connexion", Tabs: []Tab{
		{Label: "123 456 789", Tooltip: "Bureau de Paul", CloseLabel: "Fermer la session 123", Heading: func() { ui.Text(ovCtx, "Direct") }},
		{Label: "987 654 321", Tooltip: "Salon", CloseLabel: "Fermer la session 987", Dot: tokens.Light.Success},
		{Label: "000 000 000", CloseLabel: "Fermer la session 000", DotFaded: true},
	}}
}

func TestViewerTabsStrip(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h := &tabsHarness{props: viewerTabs3()}
		tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 760, H: 120, Dark: dark})
		kittest.Settle(tt)
		a, ok := tt.AccessByRole(ui.RoleTab, "123 456 789")
		if !ok || !a.Selected {
			t.Fatalf("selected tab %+v %v", a, ok)
		}
		if !ovApprox(a.Bounds.H, tokens.ViewerTabHeight) {
			t.Errorf("tab height %v, want 29", a.Bounds.H)
		}
		b, _ := tt.AccessByRole(ui.RoleTab, "987 654 321")
		if b.Selected || b.Bounds.W > tokens.ViewerTabMaxWidth {
			t.Errorf("unselected tab %+v", b)
		}
		// Selected tab: raised fill and a 2 DIP accent underline below the 29 DIP button.
		y := a.Bounds.Y + a.Bounds.H + 1
		if got := kittest.Pixel(tt, a.Bounds.X+a.Bounds.W/2, y); !kittest.Near(got, p.Accent, 3) {
			t.Errorf("dark=%v: underline %+v, want %+v", dark, got, p.Accent)
		}
		if got := kittest.Pixel(tt, b.Bounds.X+b.Bounds.W/2, y); kittest.Near(got, p.Accent, 10) {
			t.Errorf("dark=%v: underline under an unselected tab", dark)
		}
		if got := kittest.Pixel(tt, a.Bounds.X+a.Bounds.W-3, a.Bounds.Y+2); !kittest.Near(got, p.SurfaceRaised, 3) && dark {
			t.Errorf("dark=%v: selected fill %+v, want %+v", dark, got, p.SurfaceRaised)
		}
		// Close buttons: 25 x 27, named per session.
		cb, ok := tt.AccessByRole(ui.RoleButton, "Fermer la session 123")
		if !ok || !ovApprox(cb.Bounds.W, 25) || !ovApprox(cb.Bounds.H, 27) {
			t.Errorf("close button %+v %v", cb.Bounds, ok)
		}
		nb, ok := tt.AccessByRole(ui.RoleButton, "Nouvelle connexion")
		if !ok || !ovApprox(nb.Bounds.W, 29) || !ovApprox(nb.Bounds.H, 28) {
			t.Errorf("new button %+v %v", nb.Bounds, ok)
		}
		// The tooltip text is the tab's description.
		if a.Description != "Bureau de Paul" {
			t.Errorf("tab description %q", a.Description)
		}
	}
}

func TestViewerTabsActions(t *testing.T) {
	h := &tabsHarness{props: viewerTabs3()}
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 760, H: 120})
	kittest.Settle(tt)
	if err := tt.Click("Fermer la session 987"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(h.closed) != 1 || h.closed[0] != 1 {
		t.Errorf("closed %v, want [1]", h.closed)
	}
	if h.sel != 0 {
		t.Errorf("closing another tab must not select it: sel=%d", h.sel)
	}
	if err := tt.Click("Nouvelle connexion"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.newN != 1 {
		t.Errorf("new presses %d", h.newN)
	}
	if err := tt.Click("987 654 321"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.sel != 1 {
		t.Errorf("sel %d", h.sel)
	}
	// Arrow keys loop in the viewer strip too (D-09); the click left the focus on the tab.
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if h.sel != 2 {
		t.Errorf("End: %d", h.sel)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if h.sel != 0 {
		t.Errorf("Right must wrap: %d", h.sel)
	}
}

func TestTabsEmptyAndNilAreSafe(t *testing.T) {
	h, _ := newTabs(t, TabsProps{Variant: TabsSettings}, kittest.Options{})
	if h.res.Closed != -1 {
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

func TestViewerTabTooltipReportsRect(t *testing.T) {
	h := &tabsHarness{props: viewerTabs3()}
	h.props.Rects = &h.rects
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 760, H: 160})
	kittest.Settle(tt)
	b, _ := tt.AccessByRole(ui.RoleTab, "987 654 321")
	kittest.Hover(tt, b.Bounds)
	if !tt.HasText("Salon") {
		t.Fatal("tab tooltip not shown")
	}
	if len(h.rects.Rects()) != 1 {
		t.Errorf("tab tooltip rect not reported: %v", h.rects.m)
	}
}

// A library container of 460 DIPs or less draws 12 px labels (container query).
func TestTabsLibraryNarrowContainerShrinksLabels(t *testing.T) {
	tabs := []Tab{{Label: "Enregistrés", Icon: IconCheck}, {Label: "Récents", Icon: IconCheck}, {Label: "Mon compte", Icon: IconCheck, Right: true}}
	width := func(w float32) float32 {
		_, tt := newTabs(t, TabsProps{Variant: TabsLibrary, AccessLabel: "Mes ordinateurs", Width: w, Tabs: tabs}, kittest.Options{W: 900, H: 200})
		a, _ := tt.AccessByRole(ui.RoleTab, "Enregistrés")
		return a.Bounds.W
	}
	wide, narrow := width(900), width(460)
	if !(narrow < wide) {
		t.Errorf("narrow tab %v must be tighter than wide %v", narrow, wide)
	}
	if tokens.LibraryTabNarrow.Size != 12 || tokens.LibraryTab.Size != 13 {
		t.Error("tab sizes")
	}
}

// manyViewerTabs overflows a narrow strip.
func manyViewerTabs(n int) TabsProps {
	p := TabsProps{Variant: TabsViewer, AccessLabel: "Sessions", NewLabel: "Nouvelle connexion"}
	for i := 0; i < n; i++ {
		label := "poste " + string(rune('A'+i))
		p.Tabs = append(p.Tabs, Tab{Label: label, Tooltip: label, CloseLabel: "Fermer la session " + label, CloseTooltip: "Fermer la session"})
	}
	return p
}

// The strip scrolls the selected tab into view when the application raises
// ScrollSelected in the frame the selection changed (ViewerWindow.svelte
// scrollIntoView, block and inline nearest).
func TestViewerTabsScrollSelectedIntoView(t *testing.T) {
	h := &tabsHarness{props: manyViewerTabs(12)}
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 480, H: 120})
	kittest.Settle(tt)
	last, ok := tt.AccessByRole(ui.RoleTab, "poste L")
	if !ok {
		t.Fatal("no last tab")
	}
	if last.Bounds.X < 480 {
		t.Fatalf("the last tab starts at %v: the strip does not overflow a 480 wide window", last.Bounds.X)
	}
	h.sel = 11
	h.props.ScrollSelected = true
	tt.Frame()
	h.props.ScrollSelected = false
	kittest.Settle(tt)
	last, _ = tt.AccessByRole(ui.RoleTab, "poste L")
	if last.Bounds.X+last.Bounds.W > 480 || last.Bounds.X < 0 {
		t.Errorf("selected tab not scrolled into view: %+v", last.Bounds)
	}
	// Without the request the strip keeps where the user left it.
	h.sel = 0
	tt.Frame()
	kittest.Settle(tt)
	first, _ := tt.AccessByRole(ui.RoleTab, "poste A")
	if first.Bounds.X >= 0 && first.Bounds.X+first.Bounds.W <= 480 {
		t.Errorf("the strip scrolled without being asked: %+v", first.Bounds)
	}
}

// FocusSelected puts the keyboard focus on the selected tab (activateTab and
// closeTab focus the active tab).
func TestViewerTabsFocusSelected(t *testing.T) {
	h := &tabsHarness{props: viewerTabs3()}
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 760, H: 120})
	kittest.Settle(tt)
	if tt.Focused("987 654 321") || tt.Focused("123 456 789") {
		t.Fatal("a tab has the focus before it was asked")
	}
	h.sel = 1
	h.props.FocusSelected = true
	tt.Frame()
	h.props.FocusSelected = false
	tt.Frame()
	if a, _ := tt.AccessByRole(ui.RoleTab, "987 654 321"); !a.Focused {
		t.Errorf("selected tab not focused: %+v", a)
	}
	if a, _ := tt.AccessByRole(ui.RoleTab, "123 456 789"); a.Focused {
		t.Error("the old tab keeps the focus")
	}
}

// The close button's title tip is its own text, apart from its accessible name.
func TestViewerTabsCloseTooltip(t *testing.T) {
	h := &tabsHarness{props: manyViewerTabs(3)}
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 760, H: 120})
	kittest.Settle(tt)
	cb, ok := tt.AccessByRole(ui.RoleButton, "Fermer la session poste A")
	if !ok || cb.Description != "Fermer la session" {
		t.Fatalf("close button %+v %v", cb, ok)
	}
	// A tab without CloseTooltip has no description on its close button.
	h.props.Tabs[0].CloseTooltip = ""
	tt.Frame()
	if cb, _ := tt.AccessByRole(ui.RoleButton, "Fermer la session poste A"); cb.Description != "" {
		t.Errorf("description %q", cb.Description)
	}
}

// The selected tab controls its panel and the panel is named after the tab
// (aria-controls, tabpanel, aria-labelledby).
func TestViewerTabsPanelRelations(t *testing.T) {
	var sel int
	var reported bool
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		var tab ui.Element
		var hasTab bool
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		panel := ui.Column(c.Key("panel")).Fill().Background(env.P.Surface).Role(ui.RoleTabPanel)
		panel.Children(func() {
			p := viewerTabs3()
			p.Selected, p.Panel = &sel, func() ui.Element { return panel }
			p.OnSelectedTab = func(el ui.Element) { tab, hasTab = el, true }
			Tabs(c, p)
		})
		if hasTab {
			panel = panel.LabelledBy(tab)
		}
		reported = hasTab
	}, kittest.Options{W: 760, H: 160})
	kittest.Settle(tt)
	if !reported {
		t.Fatal("the selected tab was not reported")
	}
	panel, ok := tt.AccessByRole(ui.RoleTabPanel, "123 456 789")
	if !ok {
		t.Fatalf("no tab panel named after its tab in %q", tt.Texts())
	}
	selTab, _ := tt.AccessByRole(ui.RoleTab, "123 456 789")
	if len(selTab.Controls) != 1 || panel.Bounds.W == 0 {
		t.Errorf("tab controls %v, panel %+v", selTab.Controls, panel.Bounds)
	}
	other, _ := tt.AccessByRole(ui.RoleTab, "987 654 321")
	if len(other.Controls) != 0 {
		t.Errorf("an unselected tab controls %v", other.Controls)
	}
}

// The strip reports the width of its scrolling area, which the source's
// ResizeObserver watches (.viewer-tabs): once the tabs overflow it is the room
// the window leaves, so the live metrics of the selected tab growing do not
// move it.
func TestViewerTabsViewWidthIgnoresTheContent(t *testing.T) {
	extra := 0
	p := manyViewerTabs(12)
	p.Tabs[0].Heading = func() {
		for i := 0; i < extra; i++ {
			ui.Text(ovCtx, "12.5 Mbit/s")
		}
	}
	h := &tabsHarness{props: p}
	tt := kittest.New(t, func(c *ui.Context) { ovCtx = c; h.view(c) }, kittest.Options{W: 480, H: 120})
	kittest.Settle(tt)
	w0 := h.res.ViewW
	if w0 <= 0 || w0 > 480 {
		t.Fatalf("view width %v", w0)
	}
	extra = 3
	tt.Frame()
	kittest.Settle(tt)
	if d := h.res.ViewW - w0; d > 0.5 || d < -0.5 || h.res.Rect.W <= 0 {
		t.Errorf("view width %v after the content grew, was %v", h.res.ViewW, w0)
	}
}

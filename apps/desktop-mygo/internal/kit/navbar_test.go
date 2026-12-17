package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type navHarness struct {
	props   NavBarProps
	sel     int
	res     NavBarResult
	changes int
	pressed []int
}

func (h *navHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	p := h.props
	p.Selected = &h.sel
	w, _ := c.Size()
	if p.Variant == NavBottom {
		ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
			ui.Box(c).Grow(1)
			h.record(NavBar(c, p))
		})
		_ = w
		return
	}
	ui.Row(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		h.record(NavBar(c, p))
	})
}

func (h *navHarness) record(r NavBarResult) {
	h.res = r
	if r.Changed {
		h.changes++
	}
	if r.Pressed >= 0 {
		h.pressed = append(h.pressed, r.Pressed)
	}
}

func navItems() []NavItem {
	return []NavItem{
		{Icon: IconGrid3x3, Label: "Clavier"},
		{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, 2 en cours", Badge: 2},
		{Icon: IconHistory, Label: "Historique", Badge: 120},
		{Icon: IconUsers, Label: "Contacts", Disabled: false},
	}
}

func newNav(t *testing.T, p NavBarProps, o kittest.Options) (*navHarness, *ui.Tester) {
	h := &navHarness{props: p}
	if h.props.AccessLabel == "" {
		h.props.AccessLabel = "Navigation"
	}
	if h.props.Items == nil {
		h.props.Items = navItems()
	}
	if o.W == 0 {
		o.W, o.H = 360, 300
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	return h, tt
}

func TestNavItemLookTable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		for _, v := range []NavVariant{NavBottom, NavRail, NavRailLabels} {
			rest := NavItemLook(env, v, false, State{})
			if rest.Background != ui.Transparent || rest.Foreground != p.TextSecondary || rest.Indicator != ui.Transparent {
				t.Errorf("dark=%v v=%d rest %+v", dark, v, rest)
			}
			sel := NavItemLook(env, v, true, State{})
			if sel.Foreground != p.Accent || sel.Indicator != p.Accent {
				t.Errorf("dark=%v v=%d selected %+v", dark, v, sel)
			}
			if (v == NavBottom) != (sel.Background == ui.Transparent) {
				t.Errorf("dark=%v v=%d: only the rail fills the chosen item: %+v", dark, v, sel.Background)
			}
			hov := NavItemLook(env, v, false, State{Hovered: true})
			if hov.Background != p.Hover || hov.Foreground != p.Text {
				t.Errorf("dark=%v v=%d hover %+v", dark, v, hov)
			}
			if NavItemLook(env, v, false, State{Hovered: true, Disabled: true}).Background != ui.Transparent {
				t.Error("a disabled item does not hover")
			}
			// AA text on the bar surface and every fill.
			for name, l := range map[string]NavItemLookOf{"rest": rest, "sel": sel, "hover": hov} {
				if r := wcag(l.Foreground, l.Background.Over(p.Surface)); r < 4.5 {
					t.Errorf("dark=%v v=%d %s %.2f:1", dark, v, name, r)
				}
			}
		}
		// The badge: on-danger on danger-solid.
		if r := wcag(p.OnDanger, p.DangerSolid); r < 4.5 {
			t.Errorf("badge contrast %.2f", r)
		}
	}
}

// Parity rows: UI-254.
func TestBottomBarGeometryAndLabels(t *testing.T) {
	for _, w := range []int{320, 360, 480} {
		h, tt := newNav(t, NavBarProps{Variant: NavBottom, WindowWidth: float32(w)}, kittest.Options{W: w, H: 200})
		bar, ok := tt.AccessByRole(ui.RoleNavigation, "Navigation")
		if !ok || bar.Bounds.H != tokens.NavBottomHeight || bar.Bounds.W != float32(w) || bar.Bounds.Y+bar.Bounds.H != 200 {
			t.Fatalf("w=%d bar %+v %v", w, bar.Bounds, ok)
		}
		var sum float32
		for _, n := range []string{"Clavier", "Appels, 2 en cours", "Historique", "Contacts"} {
			a, ok := tt.AccessByRole(ui.RoleTab, n)
			if !ok {
				t.Fatalf("w=%d: no tab %s", w, n)
			}
			if a.Bounds.H < 36 {
				t.Errorf("w=%d %s is %v high, want >= 36 (UI-254)", w, n, a.Bounds.H)
			}
			if !approx(a.Bounds.W, float32(w)/4) {
				t.Errorf("w=%d %s is %v wide, want a quarter of %d", w, n, a.Bounds.W, w)
			}
			sum += a.Bounds.W
		}
		if !approx(sum, float32(w)) {
			t.Errorf("w=%d items sum to %v", w, sum)
		}
		// FR labels fit a quarter of 320 with room to spare.
		if lw, _ := textWidth(t, "Historique", tokens.NavLabel); lw > float32(w)/4-4 {
			t.Errorf("w=%d: Historique is %v wide in a %v slot", w, lw, float32(w)/4)
		}
		_ = h
		// Labels from 360 up, icons only below: ink in the lower part of the first item.
		first, _ := tt.AccessByRole(ui.RoleTab, "Clavier")
		// The label is wider than the 22 DIP icon: look at the columns beside the icon, under the indicator bar.
		beside := ui.Rect{X: first.Bounds.X + first.Bounds.W/2 + 13, Y: first.Bounds.Y + 6, W: 9, H: first.Bounds.H - 8}
		got := ink(tt, beside, tokens.Light.Surface) > 0
		if want := w >= 360; got != want {
			t.Errorf("w=%d: label ink=%v, want %v", w, got, want)
		}
	}
	// Without labels the name is still there and a tooltip names the item.
	_, tt := newNav(t, NavBarProps{Variant: NavBottom, HideLabels: true}, kittest.Options{W: 360, H: 200})
	if a, ok := tt.AccessByRole(ui.RoleTab, "Clavier"); !ok || a.Description != "Clavier" {
		t.Errorf("icon-only item %+v %v", a, ok)
	}
}

func TestRailWidthsAndTooltips(t *testing.T) {
	_, tt := newNav(t, NavBarProps{Variant: NavRail}, kittest.Options{W: 760, H: 300})
	bar, _ := tt.AccessByRole(ui.RoleNavigation, "Navigation")
	if bar.Bounds.W != 56 || bar.Bounds.H != 300 {
		t.Errorf("collapsed rail %+v", bar.Bounds)
	}
	for _, n := range []string{"Clavier", "Appels, 2 en cours", "Historique", "Contacts"} {
		a, ok := tt.AccessByRole(ui.RoleTab, n)
		if !ok || a.Bounds.W != 40 || a.Bounds.H != 40 {
			t.Errorf("rail item %s %+v %v", n, a.Bounds, ok)
		}
	}
	if a, _ := tt.AccessByRole(ui.RoleTab, "Historique"); a.Description != "Historique" {
		t.Errorf("collapsed rail items carry their label as tooltip: %q", a.Description)
	}
	_, tt = newNav(t, NavBarProps{Variant: NavRailLabels}, kittest.Options{W: 1040, H: 300})
	bar, _ = tt.AccessByRole(ui.RoleNavigation, "Navigation")
	if bar.Bounds.W != 176 {
		t.Errorf("expanded rail %+v", bar.Bounds)
	}
	a, _ := tt.AccessByRole(ui.RoleTab, "Historique")
	b, _ := tt.AccessByRole(ui.RoleTab, "Contacts")
	if a.Bounds.W != 160 || a.Bounds.H != 40 || b.Bounds.Y-a.Bounds.Y != 44 {
		t.Errorf("expanded items %+v %+v (40 high, 4 apart, 160 wide)", a.Bounds, b.Bounds)
	}
	if a.Description != "" {
		t.Error("an item with its label shown needs no tooltip")
	}
}

func TestNavSelectionClickAndKeys(t *testing.T) {
	for _, v := range []NavVariant{NavBottom, NavRail, NavRailLabels} {
		o := kittest.Options{W: 480, H: 300}
		h, tt := newNav(t, NavBarProps{Variant: v}, o)
		if a, _ := tt.AccessByRole(ui.RoleTab, "Clavier"); !a.Selected {
			t.Errorf("v=%d: the first item is selected", v)
		}
		if err := tt.Click("Contacts"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if h.sel != 3 || h.changes != 1 {
			t.Errorf("v=%d click: sel=%d changes=%d", v, h.sel, h.changes)
		}
		// Re-pressing the chosen item reports Pressed but not Changed.
		before := len(h.pressed)
		tt.Click("Contacts")
		tt.Frame()
		if h.changes != 1 || len(h.pressed) == before {
			t.Errorf("v=%d re-press: changes=%d pressed=%v", v, h.changes, h.pressed)
		}
		// The same keys in the bottom bar and the rails: all four arrows, Home, End, wrap.
		h, tt = newNav(t, NavBarProps{Variant: v}, o)
		kittest.Tab(tt)
		if !tt.Focused("Clavier") {
			t.Fatalf("v=%d: first Tab focuses the chosen item", v)
		}
		key := func(k ui.Key) { tt.Key(0, k); tt.Frame(); kittest.Settle(tt) }
		key(ui.KeyDown)
		if h.sel != 1 {
			t.Errorf("v=%d Down: sel=%d", v, h.sel)
		}
		key(ui.KeyRight)
		if h.sel != 2 {
			t.Errorf("v=%d Right: sel=%d", v, h.sel)
		}
		key(ui.KeyUp)
		key(ui.KeyLeft)
		if h.sel != 0 {
			t.Errorf("v=%d Up, Left: sel=%d", v, h.sel)
		}
		key(ui.KeyLeft) // wraps
		if h.sel != 3 {
			t.Errorf("v=%d Left wraps: sel=%d", v, h.sel)
		}
		key(ui.KeyHome)
		if h.sel != 0 {
			t.Errorf("v=%d Home: sel=%d", v, h.sel)
		}
		key(ui.KeyEnd)
		if h.sel != 3 {
			t.Errorf("v=%d End: sel=%d", v, h.sel)
		}
	}
}

func TestNavDisabledItemIsSkipped(t *testing.T) {
	items := navItems()
	items[1].Disabled = true
	h, tt := newNav(t, NavBarProps{Variant: NavRail, Items: items}, kittest.Options{W: 480, H: 300})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if h.sel != 2 {
		t.Errorf("Down skips the disabled item: sel=%d", h.sel)
	}
	a, _ := tt.AccessByRole(ui.RoleTab, "Appels, 2 en cours")
	tt.ClickAt(a.Bounds.X+5, a.Bounds.Y+5)
	tt.Frame()
	if h.sel != 2 || !a.Disabled {
		t.Errorf("a disabled item rejects the pointer: sel=%d disabled=%v", h.sel, a.Disabled)
	}
}

func TestNavBadges(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		_, tt := newNav(t, NavBarProps{Variant: NavBottom}, kittest.Options{W: 360, H: 200, Dark: dark})
		calls, _ := tt.AccessByRole(ui.RoleTab, "Appels, 2 en cours")
		hist, _ := tt.AccessByRole(ui.RoleTab, "Historique")
		none, _ := tt.AccessByRole(ui.RoleTab, "Clavier")
		img := kittest.ImageOf(tt)
		count := func(r ui.Rect) int {
			n := 0
			for y := int(r.Y); y < int(r.Y+r.H); y++ {
				for x := int(r.X); x < int(r.X+r.W); x++ {
					if kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), pal.DangerSolid, 6) {
						n++
					}
				}
			}
			return n
		}
		if count(calls.Bounds) < 60 || count(hist.Bounds) < 60 {
			t.Errorf("dark=%v: badges not drawn (%d, %d red pixels)", dark, count(calls.Bounds), count(hist.Bounds))
		}
		if count(none.Bounds) != 0 {
			t.Errorf("dark=%v: an item without a count has no badge", dark)
		}
		if badgeText(2) != "2" || badgeText(99) != "99" || badgeText(100) != "99+" || badgeText(1234) != "99+" {
			t.Error("badge text")
		}
		// 99+ is wider than 2.
		if count(hist.Bounds) <= count(calls.Bounds) {
			t.Errorf("dark=%v: the 99+ pill is wider than the 2 pill", dark)
		}
	}
	// In the expanded rail the badge sits at the end of the row.
	_, tt := newNav(t, NavBarProps{Variant: NavRailLabels}, kittest.Options{W: 1040, H: 300})
	a, _ := tt.AccessByRole(ui.RoleTab, "Appels, 2 en cours")
	found := false
	img := kittest.ImageOf(tt)
	for x := a.Bounds.X + a.Bounds.W - 40; x < a.Bounds.X+a.Bounds.W; x++ {
		if kittest.Near(kittest.PixelAt(img, x, a.Bounds.Y+a.Bounds.H/2), tokens.Light.DangerSolid, 6) {
			found = true
		}
	}
	if !found {
		t.Error("no badge at the end of the expanded rail row")
	}
}

func TestNavPixelsBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		// Rail: chosen item filled, indicator bar on its leading edge, hover on another.
		_, tt := newNav(t, NavBarProps{Variant: NavRailLabels}, kittest.Options{W: 1040, H: 300, Dark: dark})
		sel, _ := tt.AccessByRole(ui.RoleTab, "Clavier")
		oth, _ := tt.AccessByRole(ui.RoleTab, "Historique")
		if got := kittest.Pixel(tt, sel.Bounds.X+6, sel.Bounds.Y+sel.Bounds.H/2); !kittest.Near(got, pal.AccentSoft, 3) {
			t.Errorf("dark=%v chosen fill %+v, want %+v", dark, got, pal.AccentSoft)
		}
		if got := kittest.Pixel(tt, sel.Bounds.X+1.5, sel.Bounds.Y+sel.Bounds.H/2); !kittest.Near(got, pal.Accent, 6) {
			t.Errorf("dark=%v indicator %+v, want %+v", dark, got, pal.Accent)
		}
		wantRest := pal.Surface
		if dark {
			wantRest = pal.SurfaceRaised
		}
		if got := kittest.Pixel(tt, oth.Bounds.X+6, oth.Bounds.Y+oth.Bounds.H/2); !kittest.Near(got, wantRest, 3) {
			t.Errorf("dark=%v rest fill %+v, want %+v", dark, got, wantRest)
		}
		kittest.Hover(tt, oth.Bounds)
		if got := kittest.Pixel(tt, oth.Bounds.X+6, oth.Bounds.Y+oth.Bounds.H/2); !kittest.Near(got, pal.Hover, 3) {
			t.Errorf("dark=%v hover fill %+v, want %+v", dark, got, pal.Hover)
		}
		// The rail's right edge carries the 1 DIP border.
		bar, _ := tt.AccessByRole(ui.RoleNavigation, "Navigation")
		if got := kittest.Pixel(tt, bar.Bounds.X+bar.Bounds.W-0.5, 250); !kittest.Near(got, pal.Border, 4) {
			t.Errorf("dark=%v rail border %+v, want %+v", dark, got, pal.Border)
		}
		// Bottom bar: the 2 DIP accent bar on the top edge of the chosen item, and a top border.
		_, tt = newNav(t, NavBarProps{Variant: NavBottom}, kittest.Options{W: 360, H: 200, Dark: dark})
		sel, _ = tt.AccessByRole(ui.RoleTab, "Clavier")
		if got := kittest.Pixel(tt, sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+0.8); !kittest.Near(got, pal.Accent, 8) {
			t.Errorf("dark=%v bottom indicator %+v, want %+v", dark, got, pal.Accent)
		}
		bar, _ = tt.AccessByRole(ui.RoleNavigation, "Navigation")
		if got := kittest.Pixel(tt, 180, bar.Bounds.Y+0.5); !kittest.Near(got, pal.Border, 4) {
			t.Errorf("dark=%v bottom border %+v", dark, got)
		}
	}
}

func TestNavFocusOutlineAndReducedMotion(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		_, tt := newNav(t, NavBarProps{Variant: NavRail}, kittest.Options{W: 480, H: 300, Dark: dark, ReduceMotion: true})
		sel, _ := tt.AccessByRole(ui.RoleTab, "Clavier")
		before := ink(tt, sel.Bounds, pal.AccentSoft)
		kittest.Tab(tt)
		after := ink(tt, sel.Bounds, pal.AccentSoft)
		if after <= before {
			t.Errorf("dark=%v: no focus outline (%d -> %d)", dark, before, after)
		}
		// Reduced motion: hover is there on the next frame.
		oth, _ := tt.AccessByRole(ui.RoleTab, "Historique")
		tt.Move(oth.Bounds.X+10, oth.Bounds.Y+10)
		tt.Frame()
		tt.Frame()
		if got := kittest.Pixel(tt, oth.Bounds.X+4, oth.Bounds.Y+oth.Bounds.H/2); !kittest.Near(got, pal.Hover, 3) {
			t.Errorf("dark=%v reduced hover %+v", dark, got)
		}
	}
}

// The count pill is drawn whole: inside the rail, its full width and 16 high.
func TestNavBadgePillIsWholeInsideTheRail(t *testing.T) {
	for _, v := range []NavVariant{NavRail, NavRailLabels, NavBottom} {
		w, h := 760, 300
		if v == NavBottom {
			w = 360
		}
		_, tt := newNav(t, NavBarProps{Variant: v}, kittest.Options{W: w, H: h})
		bar, _ := tt.AccessByRole(ui.RoleNavigation, "Navigation")
		a, _ := tt.AccessByRole(ui.RoleTab, "Historique")
		minX, maxX, minY, maxY := float32(1e9), float32(-1), float32(1e9), float32(-1)
		img := kittest.ImageOf(tt)
		for y := a.Bounds.Y - 8; y < a.Bounds.Y+a.Bounds.H; y++ {
			for x := bar.Bounds.X; x < bar.Bounds.X+bar.Bounds.W; x++ {
				if kittest.Near(kittest.PixelAt(img, x, y), tokens.Light.DangerSolid, 6) {
					minX, maxX = min(minX, x), max(maxX, x)
					minY, maxY = min(minY, y), max(maxY, y)
				}
			}
		}
		if maxX < 0 {
			t.Fatalf("v=%d: no badge", v)
		}
		if maxX >= bar.Bounds.X+bar.Bounds.W-1 {
			t.Errorf("v=%d: the pill touches the edge of the bar (%v..%v of %+v): it is clipped", v, minX, maxX, bar.Bounds)
		}
		if w := maxX - minX + 1; w < 24 {
			t.Errorf("v=%d: the 99+ pill is %v wide (x %v..%v, bar %+v, item %+v), want >= 24", v, w, minX, maxX, bar.Bounds, a.Bounds)
		}
		if hh := maxY - minY + 1; hh < 15 || hh > 17 {
			t.Errorf("v=%d: the pill is %v high, want 16", v, hh)
		}
		if minY < bar.Bounds.Y {
			t.Errorf("v=%d: the pill leaves the bar at the top", v)
		}
	}
}

// A call is coming in: the Calls item shows the ringing badge (a round success pill with a phone
// glyph, the colors of the Answer button) with a pulse that honours reduced motion.
func TestNavBarRingingBadge(t *testing.T) {
	ringItems := func() []NavItem {
		it := navItems()
		it[1] = NavItem{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, appel entrant", Ringing: true, Badge: 2}
		return it
	}
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, v := range []NavVariant{NavBottom, NavRail, NavRailLabels} {
			w := 760
			if v == NavBottom {
				w = 360
			}
			_, tt := newNav(t, NavBarProps{Variant: v, Items: ringItems()}, kittest.Options{W: w, H: 300, Dark: dark, ReduceMotion: true})
			item, ok := tt.AccessByRole(ui.RoleTab, "Appels, appel entrant")
			if !ok {
				t.Fatalf("v=%d: the ringing item keeps its name", v)
			}
			img := kittest.ImageOf(tt)
			solid, danger := 0, 0
			for y := int(item.Bounds.Y) - 8; y < int(item.Bounds.Y+item.Bounds.H); y++ {
				for x := int(item.Bounds.X); x < int(item.Bounds.X+item.Bounds.W); x++ {
					px := kittest.PixelAt(img, float32(x), float32(y))
					if kittest.Near(px, pal.SuccessSolid, 6) {
						solid++
					}
					if kittest.Near(px, pal.DangerSolid, 6) {
						danger++
					}
				}
			}
			// A 16 DIP disc is about 200 px; part of it is the glyph.
			if solid < 120 {
				t.Errorf("dark=%v v=%d: the ringing badge is not drawn (%d success pixels)", dark, v, solid)
			}
			if danger != 0 {
				t.Errorf("dark=%v v=%d: the ringing item shows the count pill too (%d)", dark, v, danger)
			}
		}
	}
	// Motion: the halo breathes while a call rings, and under reduced motion it is a still ring.
	for _, reduce := range []bool{false, true} {
		_, tt := newNav(t, NavBarProps{Variant: NavBottom, Items: ringItems()}, kittest.Options{W: 360, H: 200, ReduceMotion: reduce})
		item, _ := tt.AccessByRole(ui.RoleTab, "Appels, appel entrant")
		r := ui.Rect{X: item.Bounds.X, Y: item.Bounds.Y - 8, W: item.Bounds.W, H: item.Bounds.H + 8}
		at := func(d time.Duration) int {
			tt.Advance(d)
			tt.Frame()
			return ink(tt, r, tokens.Light.Surface)
		}
		a := at(100 * time.Millisecond)
		b := at(350 * time.Millisecond)
		if reduce && a != b {
			t.Errorf("reduced motion: the ringing badge must hold still (%d vs %d ink)", a, b)
		}
		if !reduce && a == b {
			t.Errorf("motion: the ringing halo must change over time (%d vs %d ink)", a, b)
		}
		// The still ring (reduced) or the pulse ring exists: more ink than the disc alone is not asserted; the halo is
		// checked above by the change; here the badge is simply there at both times.
		if a == 0 || b == 0 {
			t.Error("nothing drawn")
		}
	}
	// A non-ringing item with a count keeps the red pill (the count is not a call).
	_, tt := newNav(t, NavBarProps{Variant: NavBottom}, kittest.Options{W: 360, H: 200})
	if a, ok := tt.AccessByRole(ui.RoleTab, "Appels, 2 en cours"); !ok || a.Name == "" {
		t.Error("the count item is still named")
	}
}

// NoSelection: no item looks chosen (no accent text, no selection bar, not selected for assistive technology), in every
// variant and both themes; a click or a key still reports the item so the caller can navigate.
func TestNavNoSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, v := range []NavVariant{NavBottom, NavRail, NavRailLabels} {
			o := kittest.Options{W: 480, H: 300, Dark: dark}
			h, tt := newNav(t, NavBarProps{Variant: v, NoSelection: true}, o)
			h.props.Selected = nil // the caller needs none
			env := theme.ForPalette(dark, false)
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleTab && a.Selected {
					t.Errorf("dark=%v v=%d: %q is selected", dark, v, a.Name)
				}
			}
			// pixels: the first item's selection bar (and the rail's soft fill) are absent
			img := kittest.ImageOf(tt)
			first, ok := tt.AccessByRole(ui.RoleTab, "Clavier")
			if !ok {
				t.Fatal("no first item")
			}
			probe := [2]float32{first.Bounds.X + first.Bounds.W/2, first.Bounds.Y + 1}
			if v != NavBottom {
				probe = [2]float32{first.Bounds.X + 1, first.Bounds.Y + first.Bounds.H/2}
			}
			if got := kittest.PixelAt(img, probe[0], probe[1]); kittest.Near(got, env.P.Accent, 6) {
				t.Errorf("dark=%v v=%d: the selection bar is drawn: %v", dark, v, got)
			}
			// control: the same probe finds the bar when the first item is chosen
			_, tc := newNav(t, NavBarProps{Variant: v}, o)
			if got := kittest.PixelAt(kittest.ImageOf(tc), probe[0], probe[1]); !kittest.Near(got, env.P.Accent, 6) {
				t.Errorf("dark=%v v=%d: the probe does not see the selection bar of a chosen item: %v", dark, v, got)
			}
			if v != NavBottom {
				mid := kittest.PixelAt(img, first.Bounds.X+first.Bounds.W/2, first.Bounds.Y+3)
				if kittest.Near(mid, env.P.AccentSoft.Over(env.P.Surface), 3) {
					t.Errorf("dark=%v v=%d: the soft fill is drawn", dark, v)
				}
			}
			// the whole bar is still a tab list that can be used: Tab enters at the first item
			kittest.Tab(tt)
			if !tt.Focused("Clavier") {
				t.Errorf("dark=%v v=%d: Tab does not enter at the first item: %v", dark, v, focusedNames(tt))
			}
			// a click reports the item
			if err := tt.Click("Contacts"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(h.pressed) == 0 || h.pressed[len(h.pressed)-1] != 3 {
				t.Errorf("dark=%v v=%d: pressed %v", dark, v, h.pressed)
			}
		}
	}
	// the keyboard: an arrow reports the item it moved to, once
	h, tt := newNav(t, NavBarProps{Variant: NavRail, NoSelection: true}, kittest.Options{W: 480, H: 300})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if len(h.pressed) != 1 || h.pressed[0] != 1 || !h.res.Changed && h.changes == 0 {
		t.Errorf("Down: pressed %v changes %d", h.pressed, h.changes)
	}
}

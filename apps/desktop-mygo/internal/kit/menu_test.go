package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type menuHarness struct {
	open     bool
	minWidth float32
	rects    OverlayRects
	res      MenuResult
	chosen   []string
	radio    int
	checked  bool
	trigger  ui.Rect
}

func (h *menuHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Row(c).Fill().Padding(24).Justify(ui.End).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		h.res = Menu(c, MenuProps{Open: &h.open, Key: "m", Label: "Actions", MinWidth: h.minWidth, Rects: &h.rects,
			Trigger: func(t ui.Element) {
				t.Padding(0, 8).Height(28).Gap(6).AlignItems(ui.Center).Children(func() { Text(c, "Actions", tokens.TitlebarButton) })
			}}, func(m *MenuBuilder) {
			m.Heading("Écrans")
			for i, n := range []string{"Écran 1", "Écran 2", "Écran 3"} {
				if m.Radio(MenuItemProps{Label: n, Detail: "1920 × 1080", Disabled: i == 2}, h.radio == i) {
					h.radio = i
					h.chosen = append(h.chosen, n)
				}
			}
			m.Separator()
			if m.Check(MenuItemProps{Label: "Permuter Ctrl et ⌘", KeepOpen: true}, h.checked) {
				h.checked = !h.checked
				h.chosen = append(h.chosen, "swap")
			}
			if m.Item(MenuItemProps{Label: "Gestionnaire des tâches", Detail: "Ctrl + Maj + Échap"}) {
				h.chosen = append(h.chosen, "task")
			}
			if m.Item(MenuItemProps{Label: "Désactivé", Disabled: true}) {
				h.chosen = append(h.chosen, "disabled")
			}
			m.Help("Ctrl + Maj + Échap : libérer le clavier", IconCheck)
		})
		h.trigger = h.res.Trigger
	})
}

func newMenu(t *testing.T, o kittest.Options) (*menuHarness, *ui.Tester) {
	h := &menuHarness{}
	if o.W == 0 {
		o.W, o.H = 1040, 680
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	return h, tt
}

func openMenu(t *testing.T, h *menuHarness, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	kittest.Settle(tt)
	if !h.open || !h.res.Open {
		t.Fatalf("menu did not open: open=%v res=%+v", h.open, h.res)
	}
}

func TestMenuGeometry(t *testing.T) {
	for _, c := range []struct {
		name     string
		w, h     int
		minWidth float32
		want     float32
	}{
		{"default 1040", 1040, 680, 0, 276},
		{"options", 1040, 680, tokens.MenuMinWidthOptions, 288},
		{"codec", 1040, 680, tokens.MenuMinWidthCodec, 210},
		// 480 - 20 = 460 max width; a 276 min fits.
		{"default 480", 480, 480, 0, 276},
	} {
		h := &menuHarness{minWidth: c.minWidth}
		tt := kittest.New(t, h.view, kittest.Options{W: c.w, H: c.h})
		kittest.Settle(tt)
		openMenu(t, h, tt)
		p := h.res.Popup
		if p.W < c.want-0.5 || p.W > float32(c.w)-tokens.MenuEdgeGap+0.5 {
			t.Errorf("%s: popup width %v, want >= %v and <= window-20", c.name, p.W, c.want)
		}
		// Align end: right edges meet; offset 7 below the trigger.
		tr := h.res.Trigger
		if !ovApprox(p.X+p.W, tr.X+tr.W) {
			t.Errorf("%s: popup right %v, trigger right %v", c.name, p.X+p.W, tr.X+tr.W)
		}
		if !ovApprox(p.Y, tr.Y+tr.H+tokens.MenuOffset) {
			t.Errorf("%s: popup top %v, want %v (trigger bottom + 7)", c.name, p.Y, tr.Y+tr.H+tokens.MenuOffset)
		}
		// Items are at least 46 high with 10 DIP padding; popup padding 5 + border 1.
		it, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "Écran 1")
		if !ok {
			t.Fatalf("%s: no radio item", c.name)
		}
		if it.Bounds.H < tokens.MenuItemMinHeight-0.5 {
			t.Errorf("%s: item height %v, want >= 46", c.name, it.Bounds.H)
		}
		if !ovApprox(it.Bounds.X-p.X, 1+tokens.MenuPadding) {
			t.Errorf("%s: item inset %v, want 6", c.name, it.Bounds.X-p.X)
		}
	}
}

func TestMenuLooks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newMenu(t, kittest.Options{Dark: dark})
		openMenu(t, h, tt)
		r := h.res.Popup
		// Top border is the accent, the sides the border color.
		if got := kittest.Pixel(tt, r.X+r.W/2, r.Y); !kittest.Near(got, p.Accent, 4) {
			t.Errorf("dark=%v: top border %+v, want accent %+v", dark, got, p.Accent)
		}
		if got := kittest.Pixel(tt, r.X, r.Y+r.H/2); !kittest.Near(got, p.Border, 14) {
			t.Errorf("dark=%v: side border %+v, want near %+v", dark, got, p.Border)
		}
		// Panel fill is the surface.
		if got := kittest.Pixel(tt, r.X+r.W-12, r.Y+r.H/2); !kittest.Near(got, p.Surface, 2) {
			t.Errorf("dark=%v: popup fill %+v, want %+v", dark, got, p.Surface)
		}
		// Hover highlights with accent soft.
		it, _ := tt.AccessByRole(ui.RoleMenuItem, "Gestionnaire des tâches")
		tt.Move(it.Bounds.X+it.Bounds.W/2, it.Bounds.Y+it.Bounds.H/2)
		tt.Frame()
		kittest.Settle(tt)
		if got := kittest.Pixel(tt, it.Bounds.X+it.Bounds.W-8, it.Bounds.Y+it.Bounds.H/2); !kittest.Near(got, p.AccentSoft.Over(p.Surface), 3) {
			t.Errorf("dark=%v: highlighted item %+v, want %+v", dark, got, p.AccentSoft.Over(p.Surface))
		}
	}
}

func TestMenuRolesAndStates(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	tr, ok := tt.Access("Actions")
	if !ok || tr.Expanded {
		t.Fatalf("closed trigger: %+v", tr)
	}
	openMenu(t, h, tt)
	if _, ok := tt.AccessByRole(ui.RoleMenu, ""); !ok {
		t.Error("no menu role")
	}
	r1, ok := tt.AccessByRole(ui.RoleMenuItemRadio, "Écran 1")
	if !ok || !r1.Checked {
		t.Errorf("radio 1 %+v %v", r1, ok)
	}
	r2, _ := tt.AccessByRole(ui.RoleMenuItemRadio, "Écran 2")
	if r2.Checked {
		t.Error("radio 2 must not be checked")
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuItemCheckBox, "Permuter Ctrl et ⌘"); !ok {
		t.Error("no check item")
	}
	if d, ok := tt.AccessByRole(ui.RoleMenuItem, "Désactivé"); !ok || !d.Disabled {
		t.Errorf("disabled item %+v %v", d, ok)
	}
}

func TestMenuKeyboardFlow(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	// Tab to the trigger, Enter opens, Down/Down moves, Enter chooses.
	kittest.Tab(tt)
	if !tt.Focused("Actions") {
		t.Fatal("trigger not focused")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if !h.open {
		t.Fatal("Enter must open the menu")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if h.open {
		t.Error("choosing closes the menu")
	}
	if len(h.chosen) != 1 || h.chosen[0] != "Écran 2" || h.radio != 1 {
		t.Errorf("chosen %v radio %d", h.chosen, h.radio)
	}
	if !tt.Focused("Actions") {
		t.Error("focus must return to the trigger")
	}
}

func TestMenuArrowsHomeEndSkipDisabled(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown) // opens with the first item highlighted
	tt.Frame()
	kittest.Settle(tt)
	if !h.open {
		t.Fatal("Down must open the menu")
	}
	// End goes to the last enabled item: "Gestionnaire des tâches" (the
	// disabled one after it is skipped).
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if len(h.chosen) != 1 || h.chosen[0] != "task" {
		t.Errorf("End then Enter chose %v, want the last enabled item", h.chosen)
	}
	// Home goes to the first item; Down skips the disabled third radio.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	kittest.Settle(tt)
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if got := h.chosen[len(h.chosen)-1]; got != "Écran 1" {
		t.Errorf("Home then Enter chose %q", got)
	}
}

func TestMenuEscapeAndOutsideClick(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	openMenu(t, h, tt)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	kittest.Settle(tt)
	if h.open {
		t.Error("Escape must close the menu")
	}
	if len(h.chosen) != 0 {
		t.Errorf("Escape chose %v", h.chosen)
	}
	openMenu(t, h, tt)
	tt.ClickAt(30, 600)
	tt.Frame()
	kittest.Settle(tt)
	if h.open {
		t.Error("an outside click must close the menu")
	}
	if len(h.chosen) != 0 {
		t.Errorf("outside click chose %v", h.chosen)
	}
}

func TestMenuDisabledItemRejected(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	openMenu(t, h, tt)
	d, _ := tt.AccessByRole(ui.RoleMenuItem, "Désactivé")
	tt.ClickAt(d.Bounds.X+d.Bounds.W/2, d.Bounds.Y+d.Bounds.H/2)
	tt.Frame()
	kittest.Settle(tt)
	for _, c := range h.chosen {
		if c == "disabled" {
			t.Fatal("a disabled item was chosen")
		}
	}
	if !h.open {
		t.Error("clicking a disabled item must not close the menu")
	}
	// The disabled radio is also rejected.
	r3, _ := tt.AccessByRole(ui.RoleMenuItemRadio, "Écran 3")
	tt.ClickAt(r3.Bounds.X+r3.Bounds.W/2, r3.Bounds.Y+r3.Bounds.H/2)
	tt.Frame()
	if h.radio == 2 {
		t.Error("disabled radio selected")
	}
}

func TestMenuKeepOpenAndCheck(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{})
	openMenu(t, h, tt)
	if err := tt.Click("Permuter Ctrl et ⌘"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	kittest.Settle(tt)
	if !h.checked || !h.open {
		t.Errorf("KeepOpen check item: checked=%v open=%v", h.checked, h.open)
	}
	if it, _ := tt.AccessByRole(ui.RoleMenuItemCheckBox, "Permuter Ctrl et ⌘"); !it.Checked {
		t.Error("check item not shown as checked")
	}
}

func TestMenuOverlayRectsAndReducedMotion(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{ReduceMotion: true})
	if _, ok := h.rects.Get("menu:m"); ok {
		t.Error("closed menu has a rect")
	}
	openMenu(t, h, tt)
	r, ok := h.rects.Get("menu:m")
	if !ok || r != h.res.Popup || r.W < 276 {
		t.Errorf("menu rect %+v %v", r, ok)
	}
	// Under reduced motion the popup is opaque on the first frame after opening.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if _, ok := h.rects.Get("menu:m"); ok {
		t.Error("rect must go when the menu closes")
	}
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	p := h.res.Popup
	if got := kittest.Pixel(tt, p.X+p.W-12, p.Y+p.H/2); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Errorf("reduced motion popup %+v at once", got)
	}
}

func TestMenuNormalMotionFadesIn(t *testing.T) {
	h, tt := newMenu(t, kittest.Options{Dark: true})
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	p := h.res.Popup
	if p.W == 0 {
		t.Skip("no rect yet")
	}
	// The side border is the only thing that differs from the page.
	early := kittest.Pixel(tt, p.X, p.Y+p.H/2)
	kittest.Settle(tt)
	p = h.res.Popup
	late := kittest.Pixel(tt, p.X, p.Y+p.H/2)
	if !kittest.Near(late, tokens.Dark.Border, 14) {
		t.Errorf("settled border %+v", late)
	}
	if kittest.Near(early, late, 1) {
		t.Errorf("menu appeared without fade: %+v", early)
	}
}

// A menu taller than the room under its trigger stays inside the window and
// scrolls (the options menu at 760x520 was cut at the window edge).
func TestTallMenuStaysInTheWindowAndScrolls(t *testing.T) {
	open := true
	const n = 40
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
			Menu(c, MenuProps{Open: &open, Key: "tall", Label: "Options", Trigger: func(t ui.Element) { t.Width(30).Height(28) }},
				func(m *MenuBuilder) {
					for i := 0; i < n; i++ {
						m.Item(MenuItemProps{Label: "Entrée " + string(rune('A'+i%26)) + string(rune('a'+i/26))})
					}
				})
		})
	}, kittest.Options{W: 760, H: 400})
	kittest.Settle(tt)
	popup := func() ui.Rect {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleMenu {
				return a.Bounds
			}
		}
		t.Fatal("no menu")
		return ui.Rect{}
	}
	if p := popup(); p.Y+p.H > 400 {
		t.Fatalf("the popup ends at %v in a 400 high window", p.Y+p.H)
	}
	last, ok := tt.AccessByRole(ui.RoleMenuItem, "Entrée N"+"b")
	if !ok {
		t.Fatalf("no last item in %q", tt.Texts())
	}
	if last.Bounds.Y < 400 && !last.Offscreen {
		t.Fatalf("the last of %d items is already visible: the menu was not constrained (%+v)", n, last.Bounds)
	}
	// Scrolling the popup brings it into view.
	p := popup()
	for i := 0; i < 60; i++ {
		tt.Scroll(p.X+p.W/2, p.Y+p.H/2, 0, 200)
		tt.Frame()
	}
	kittest.Settle(tt)
	last, _ = tt.AccessByRole(ui.RoleMenuItem, "Entrée N"+"b")
	if last.Bounds.Y+last.Bounds.H > 400 || last.Bounds.Y < 0 {
		t.Errorf("the last item is not reachable by scrolling: %+v", last.Bounds)
	}
}

// 3.5.3: the check at the end of an icon entry is 16 DIPs, not the radio's 14.
func TestTrailingCheckIsSixteen(t *testing.T) {
	if tokens.MenuTrailingCheckSize != 16 || tokens.MenuIconSize != 14 {
		t.Fatalf("trailing %v leading %v", tokens.MenuTrailingCheckSize, tokens.MenuIconSize)
	}
}

// Wrapping the entries in a scroll container must not change a short menu: it
// keeps the height of its entries and still widens for a long label.
func TestShortMenuKeepsItsNaturalSizeAndWidensForALongLabel(t *testing.T) {
	open := true
	long := "Une entrée au libellé très long, bien plus large que la largeur minimale de deux cent soixante-seize points du menu"
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
			Menu(c, MenuProps{Open: &open, Key: "short", Label: "Options", Trigger: func(t ui.Element) { t.Width(30).Height(28) }},
				func(m *MenuBuilder) {
					m.Item(MenuItemProps{Label: "Un"})
					m.Item(MenuItemProps{Label: long})
					m.Item(MenuItemProps{Label: "Trois"})
				})
		})
	}, kittest.Options{W: 900, H: 600})
	kittest.Settle(tt)
	var popup ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleMenu {
			popup = a.Bounds
		}
	}
	if popup.W <= tokens.MenuMinWidth {
		t.Errorf("a long label did not widen the popup: %v wide, minimum %v", popup.W, tokens.MenuMinWidth)
	}
	for _, name := range []string{"Un", "Trois", long} {
		it, ok := tt.AccessByRole(ui.RoleMenuItem, name)
		if !ok || it.Bounds.Y < popup.Y || it.Bounds.Y+it.Bounds.H > popup.Y+popup.H+0.5 || it.Offscreen {
			t.Errorf("%q is not fully inside the popup %+v: %+v", name, popup, it.Bounds)
		}
	}
	// Three entries of MenuItemMinHeight plus the padding and the accent rule:
	// the height the popup had before the scroll container (150).
	want := 3*tokens.MenuItemMinHeight + 2*tokens.MenuPadding + tokens.MenuTopBorderWidth + tokens.BorderWidth
	if popup.H < want-3 || popup.H > want+3 {
		t.Errorf("popup %v high for three entries, want about %v", popup.H, want)
	}
}

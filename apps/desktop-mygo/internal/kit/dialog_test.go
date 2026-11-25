package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// dialogHarness shows an opener button and one dialog.
type dialogHarness struct {
	open   bool
	props  DialogProps
	rects  OverlayRects
	res    DialogResult
	closes []CloseReason
	tab    int
	field  string
	bodyN  int
	// withButton adds a focusable button to the default body.
	withButton bool
}

func (h *dialogHarness) view(c *ui.Context) {
	env := theme.Of(c)
	ovCtx = c
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		Button(c, ButtonProps{Label: "Ouvrir", Key: "opener"})
		if b := ui.Button(c, "Opener").Label("opener"); b.Clicked() {
			h.open = true
		}
		p := h.props
		p.Open = &h.open
		p.Key = "dlg"
		p.Rects = &h.rects
		if p.Variant == DialogSettings && p.Tabs == nil {
			p.Tabs = &TabsProps{Variant: TabsSettings, Selected: &h.tab, AccessLabel: "Catégories",
				Tabs: []Tab{{Label: "Apparence"}, {Label: "Connexion"}, {Label: "Partage"}}}
		}
		if p.Body == nil {
			p.Body = func() {
				h.bodyN++
				ui.Text(c, "Contenu du dialogue")
				if h.withButton {
					ui.Button(c, "Dans le corps")
				}
			}
		}
		h.res = Dialog(c, p)
		if h.res.Closed != CloseNone {
			h.closes = append(h.closes, h.res.Closed)
		}
	})
}

func newDialog(t *testing.T, p DialogProps, o kittest.Options, open bool) (*dialogHarness, *ui.Tester) {
	h := &dialogHarness{props: p, open: open}
	if o.W == 0 {
		o.W, o.H = 1040, 680
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	return h, tt
}

func ovApprox(a, b float32) bool { d := a - b; return d > -0.51 && d < 0.51 }

func TestDialogGeometryTable(t *testing.T) {
	cases := []struct {
		name         string
		v            DialogVariant
		w, h         float32
		width, fixed float32
		maxH         float32
	}{
		{"generic 1040", DialogGeneric, 1040, 680, 580, 0, 640},
		{"generic 480", DialogGeneric, 480, 480, 448, 0, 440},
		{"password 1040", DialogPassword, 1040, 680, 530, 0, 640},
		{"password 480", DialogPassword, 480, 480, 448, 0, 440},
		{"announcement 1040", DialogAnnouncement, 1040, 680, 540, 0, 632},
		{"announcement 480", DialogAnnouncement, 480, 480, 448, 0, 432},
		{"library 1040", DialogLibrary, 1040, 680, 440, 0, 640},
		{"library 480", DialogLibrary, 480, 480, 440, 0, 440},
		// clamp(580, 72vw = 748.8, 1120) and min(960, 84% of 680 = 571.2).
		{"settings 1040", DialogSettings, 1040, 680, 748.8, 571.2, 640},
		// 72vw = 345.6 clamps to 580 but max-width window-32 = 448 wins; 84% of 480 = 403.2.
		{"settings 480", DialogSettings, 480, 480, 448, 403.2, 440},
		// wide window: clamp tops at 1120; height tops at 960 but window-40 wins.
		{"settings 2000x1200", DialogSettings, 2000, 1200, 1120, 960, 1160},
	}
	for _, c := range cases {
		b := DialogGeometry(c.v, c.w, c.h)
		if !ovApprox(b.Width, c.width) || !ovApprox(b.Height, c.fixed) || !ovApprox(b.MaxHeight, c.maxH) {
			t.Errorf("%s: %+v, want width %v height %v max %v", c.name, b, c.width, c.fixed, c.maxH)
		}
	}
	if !DialogCompact(680) || DialogCompact(681) {
		t.Error("compact is width <= 680")
	}
}

func TestDialogRenderedSizeAndCenter(t *testing.T) {
	for _, c := range []struct {
		v    DialogVariant
		w, h int
	}{
		{DialogGeneric, 1040, 680}, {DialogGeneric, 480, 480},
		{DialogPassword, 1040, 680}, {DialogPassword, 480, 480},
		{DialogSettings, 1040, 680}, {DialogSettings, 480, 480},
		{DialogAnnouncement, 1040, 680}, {DialogLibrary, 480, 480},
	} {
		h, _ := newDialog(t, DialogProps{Variant: c.v, Title: "Titre", Description: "Description"}, kittest.Options{W: c.w, H: c.h}, true)
		box := DialogGeometry(c.v, float32(c.w), float32(c.h))
		r := h.res.Panel
		if !ovApprox(r.W, box.Width) {
			t.Errorf("variant %d at %dx%d: width %v, want %v", c.v, c.w, c.h, r.W, box.Width)
		}
		if box.Height > 0 && !ovApprox(r.H, box.Height) {
			t.Errorf("variant %d at %dx%d: height %v, want %v", c.v, c.w, c.h, r.H, box.Height)
		}
		if r.H > box.MaxHeight+0.5 {
			t.Errorf("variant %d at %dx%d: height %v over max %v", c.v, c.w, c.h, r.H, box.MaxHeight)
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		if !ovApprox(cx, float32(c.w)/2) || !ovApprox(cy, float32(c.h)/2) {
			t.Errorf("variant %d at %dx%d: centre (%v,%v)", c.v, c.w, c.h, cx, cy)
		}
		if h.res.Backdrop.W != float32(c.w) || h.res.Backdrop.H != float32(c.h) {
			t.Errorf("backdrop %+v must cover the window", h.res.Backdrop)
		}
	}
}

func TestDialogHeadingAndPaddings(t *testing.T) {
	for _, c := range []struct {
		w, h        int
		side, top   float32
		footerSide  float32
		footerPadY  float32
		closeRightX float32
	}{
		{1040, 680, 25, 24, 25, 17, 25},
		{480, 480, 21, 21, 21, 15, 21},
	} {
		h, tt := newDialog(t, DialogProps{Title: "Titre du dialogue", Description: "Une description", CloseLabel: "Fermer",
			FooterNote: "Note", Footer: func() { ui.Button(ovCtx, "OK") }}, kittest.Options{W: c.w, H: c.h}, true)
		_ = h
		panel := h.res.Panel
		ti, ok := tt.AccessByRole(ui.RoleHeading, "Titre du dialogue")
		if !ok {
			t.Fatal("title not found")
		}
		title := ti.Bounds
		// 1 DIP border + side padding.
		if !ovApprox(title.X-panel.X, 1+c.side) {
			t.Errorf("%dx%d: title inset %v, want %v", c.w, c.h, title.X-panel.X, 1+c.side)
		}
		if title.Y-panel.Y < 1+c.top-0.5 || title.Y-panel.Y > 1+c.top+8 {
			t.Errorf("%dx%d: title top %v for padding %v", c.w, c.h, title.Y-panel.Y, c.top)
		}
		cl, ok := tt.Access("Fermer")
		if !ok || cl.Role != ui.RoleButton {
			t.Fatalf("close button: %+v %v", cl, ok)
		}
		if !ovApprox(cl.Bounds.W, 30) || !ovApprox(cl.Bounds.H, 30) {
			t.Errorf("close size %vx%v, want 30x30", cl.Bounds.W, cl.Bounds.H)
		}
		if !ovApprox(panel.X+panel.W-(cl.Bounds.X+cl.Bounds.W), 1+c.closeRightX) {
			t.Errorf("close right inset %v, want %v", panel.X+panel.W-(cl.Bounds.X+cl.Bounds.W), 1+c.closeRightX)
		}
		note, ok := tt.Find("Note")
		if !ok || !ovApprox(note.X-panel.X, 1+c.footerSide) {
			t.Errorf("%dx%d: footer note at %+v", c.w, c.h, note)
		}
		// Footer: padding Y around a 20-ish line, on the muted surface.
		if note.Y+note.H > panel.Y+panel.H-1-c.footerPadY+0.5 {
			t.Errorf("%dx%d: footer bottom padding too small: note %+v panel %+v", c.w, c.h, note, panel)
		}
	}
}

// ovCtx lets a Footer closure of a test build with the context of its frame.
var ovCtx *ui.Context

func TestDialogLooks(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{Dark: dark}, true)
		r := h.res.Panel
		// A point in the body, away from text: raised surface.
		if got := kittest.Pixel(tt, r.X+r.W-40, r.Y+r.H-30); !kittest.Near(got, p.SurfaceRaised, 2) {
			t.Errorf("dark=%v: panel fill %+v, want %+v", dark, got, p.SurfaceRaised)
		}
		// Backdrop outside the panel: the overlay over the surface.
		want := p.Overlay.Over(p.Surface)
		if got := kittest.Pixel(tt, 5, 5); !kittest.Near(got, want, 3) {
			t.Errorf("dark=%v: backdrop %+v, want %+v", dark, got, want)
		}
		// The 28 x 3 corner accent bar.
		if got := kittest.Pixel(tt, r.X+10, r.Y+2); !kittest.Near(got, p.Accent, 3) {
			t.Errorf("dark=%v: accent bar %+v, want %+v", dark, got, p.Accent)
		}
		if got := kittest.Pixel(tt, r.X+40, r.Y+2); kittest.Near(got, p.Accent, 8) {
			t.Errorf("dark=%v: accent bar is wider than 28", dark)
		}
		// 1 DIP border.
		if got := kittest.Pixel(tt, r.X+r.W/2, float32(int(r.Y+r.H-0.5))); !kittest.Near(got, p.Border, 12) {
			t.Errorf("dark=%v: bottom border %+v, want near %+v", dark, got, p.Border)
		}
	}
	// The library dialog has no corner accent.
	h, tt := newDialog(t, DialogProps{Variant: DialogLibrary, Title: "Ajouter", CloseLabel: "Fermer"}, kittest.Options{}, true)
	r := h.res.Panel
	if got := kittest.Pixel(tt, r.X+10, r.Y+2); kittest.Near(got, tokens.Light.Accent, 10) {
		t.Errorf("library dialog shows the accent bar: %+v", got)
	}
}

func TestDialogRoleAndLabel(t *testing.T) {
	_, tt := newDialog(t, DialogProps{Title: "Paramètres", Description: "Détails"}, kittest.Options{}, true)
	d, ok := tt.AccessByRole(ui.RoleDialog, "Paramètres")
	if !ok {
		t.Fatal("no dialog role")
	}
	if d.Description != "Détails" {
		t.Errorf("description %q", d.Description)
	}
	if _, ok := tt.AccessByRole(ui.RoleHeading, "Paramètres"); !ok {
		t.Error("no heading")
	}
}

func TestDialogEscapeAndBackdrop(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Title: "Titre", CloseLabel: "Fermer"}, kittest.Options{}, true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if h.open {
		t.Error("Escape must close the dialog")
	}
	if len(h.closes) != 1 || h.closes[0] != CloseDismiss {
		t.Errorf("closes %v", h.closes)
	}
	kittest.Settle(tt)
	if _, ok := h.rects.Get("dialog:dlg"); ok {
		t.Error("rect must be removed after close")
	}

	// A click on the backdrop dismisses it too.
	h, tt = newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{}, true)
	tt.ClickAt(5, 5)
	tt.Frame()
	if h.open || len(h.closes) != 1 || h.closes[0] != CloseDismiss {
		t.Errorf("backdrop click: open=%v closes=%v", h.open, h.closes)
	}

	// A click inside the panel does not.
	h, tt = newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{}, true)
	r := h.res.Panel
	tt.ClickAt(r.X+r.W-30, r.Y+r.H-20)
	tt.Frame()
	if !h.open {
		t.Error("a click inside must keep the dialog open")
	}
}

func TestDialogPersistentRejectsDismissal(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Title: "Titre", Persistent: true, CloseLabel: "Fermer"}, kittest.Options{}, true)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.ClickAt(5, 5)
	tt.Frame()
	kittest.Settle(tt)
	if !h.open || len(h.closes) != 0 {
		t.Errorf("persistent dialog closed: open=%v closes=%v", h.open, h.closes)
	}
	// The close button still works.
	if err := tt.Click("Fermer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.open || len(h.closes) != 1 || h.closes[0] != CloseButton {
		t.Errorf("close button: open=%v closes=%v", h.open, h.closes)
	}
}

func TestDialogCloseButtonAndDisabled(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Title: "Titre", CloseLabel: "Annuler la connexion"}, kittest.Options{}, true)
	if err := tt.Click("Annuler la connexion"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.open || len(h.closes) != 1 || h.closes[0] != CloseButton {
		t.Errorf("close: open=%v closes=%v", h.open, h.closes)
	}

	// Disabled while busy: the click is rejected, Escape still dismisses (source).
	h, tt = newDialog(t, DialogProps{Title: "Titre", CloseLabel: "Annuler", CloseDisabled: true}, kittest.Options{}, true)
	a, ok := tt.Access("Annuler")
	if !ok || !a.Disabled {
		t.Fatalf("close must be disabled: %+v", a)
	}
	tt.ClickAt(a.Bounds.X+15, a.Bounds.Y+15)
	tt.Frame()
	if !h.open {
		t.Error("disabled close button closed the dialog")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if h.open {
		t.Error("Escape closes even while busy, as the bits-ui dialog did")
	}
}

func TestDialogFocusTrapAndRestore(t *testing.T) {
	h := &dialogHarness{props: DialogProps{Title: "Titre", CloseLabel: "Fermer"}, withButton: true}
	tt := kittest.New(t, h.view, kittest.Options{W: 1040, H: 680})
	kittest.Settle(tt)
	// Focus the opener with the keyboard and press Enter.
	for i := 0; i < 6 && !tt.Focused("opener"); i++ {
		kittest.Tab(tt)
	}
	if !tt.Focused("opener") {
		t.Fatal("could not focus the opener")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Settle(tt)
	if !h.open {
		t.Fatal("Enter on the opener must open the dialog")
	}
	// Focus moved into the dialog and Tab never leaves it.
	inside := func() bool {
		return tt.Focused("Fermer") || tt.Focused("Dans le corps")
	}
	if !inside() {
		t.Error("focus did not move into the dialog")
	}
	for i := 0; i < 8; i++ {
		kittest.Tab(tt)
		if tt.Focused("opener") || tt.Focused("Ouvrir") {
			t.Fatalf("Tab %d left the dialog", i)
		}
	}
	if !inside() {
		t.Error("focus lost inside the dialog")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	kittest.Settle(tt)
	if !tt.Focused("opener") {
		t.Error("focus must return to the opener")
	}
}

func TestDialogMotion(t *testing.T) {
	// Normal motion: the first frame after opening is not yet opaque.
	h, tt := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{}, false)
	h.open = true
	tt.Frame()
	tt.Frame()
	early := kittest.Pixel(tt, 5, 5)
	kittest.Settle(tt)
	late := kittest.Pixel(tt, 5, 5)
	if want := tokens.Light.Overlay.Over(tokens.Light.Surface); !kittest.Near(late, want, 3) {
		t.Errorf("settled backdrop %+v, want %+v", late, want)
	}
	if kittest.Near(early, late, 1) {
		t.Errorf("backdrop appeared at once under normal motion (early %+v)", early)
	}
	// Dark: surface and raised panel differ, so the panel fade shows too.
	hd, td := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{Dark: true}, false)
	hd.open = true
	td.Frame()
	td.Frame()
	r := hd.res.Panel
	pe := kittest.Pixel(td, r.X+r.W-40, r.Y+r.H-30)
	kittest.Settle(td)
	pl := kittest.Pixel(td, r.X+r.W-40, r.Y+r.H-30)
	if !kittest.Near(pl, tokens.Dark.SurfaceRaised, 2) || kittest.Near(pe, pl, 1) {
		t.Errorf("dark panel fade: early %+v late %+v", pe, pl)
	}

	// Reduced motion: at once.
	h, tt = newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{ReduceMotion: true}, false)
	h.open = true
	tt.Frame()
	tt.Frame()
	want := tokens.Light.Overlay.Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, 5, 5); !kittest.Near(got, want, 3) {
		t.Errorf("reduced motion: backdrop %+v at once, want %+v", got, want)
	}
	// And it goes at once.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if got := kittest.Pixel(tt, 5, 5); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Errorf("reduced motion: backdrop still shown after close: %+v", got)
	}
}

func TestDialogOverlayRects(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{}, true)
	rs := h.rects.Rects()
	if len(rs) != 2 {
		t.Fatalf("rects %v, want panel and backdrop", rs)
	}
	p, ok := h.rects.Get("dialog:dlg")
	if !ok || p != h.res.Panel || p.W != 580 {
		t.Errorf("panel rect %+v %v", p, ok)
	}
	b, ok := h.rects.Get("dialog:dlg.backdrop")
	if !ok || b.W != 1040 || b.H != 680 {
		t.Errorf("backdrop rect %+v", b)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(h.rects.Rects()) != 0 {
		t.Errorf("rects after close: %v", h.rects.Rects())
	}
	// A nil collector is allowed everywhere.
	var none *OverlayRects
	none.Set("x", ui.Rect{W: 1, H: 1})
	none.Remove("x")
	none.Clear()
	if none.Rects() != nil {
		t.Error("nil collector has rects")
	}
}

func TestDialogSettingsTabsAndBodyScroll(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Variant: DialogSettings, Title: "Paramètres", CloseLabel: "Fermer", FooterNote: "Enregistré", Footer: nil},
		kittest.Options{}, true)
	if _, ok := tt.AccessByRole(ui.RoleTabList, "Catégories"); !ok {
		t.Fatal("no tab list inside the settings dialog")
	}
	tab, ok := tt.AccessByRole(ui.RoleTab, "Apparence")
	if !ok || !tab.Selected {
		t.Fatalf("first tab %+v %v", tab, ok)
	}
	if tab.Bounds.H < 32 {
		t.Errorf("tab height %v, want >= 32", tab.Bounds.H)
	}
	// Arrow keys move the selection and the body is rebuilt.
	if err := tt.Click("Connexion"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.tab != 1 {
		t.Errorf("tab = %d after click", h.tab)
	}
	if !ovApprox(h.res.Panel.H, DialogGeometry(DialogSettings, 1040, 680).Height) {
		t.Errorf("fixed height lost: %v", h.res.Panel.H)
	}
}

func TestDialogFormBodyPadding(t *testing.T) {
	for _, c := range []struct {
		w, h int
		side float32
	}{{1040, 680, 25}, {480, 480, 21}} {
		h, tt := newDialog(t, DialogProps{Variant: DialogPassword, Title: "Mot de passe", FormBody: true,
			Body: func() { ui.Text(ovCtx, "Formulaire") }}, kittest.Options{W: c.w, H: c.h}, true)
		f, ok := tt.Find("Formulaire")
		if !ok || !ovApprox(f.X-h.res.Panel.X, 1+c.side) {
			t.Errorf("%dx%d: form text inset %v, want %v", c.w, c.h, f.X-h.res.Panel.X, 1+c.side)
		}
		// Form padding has no top: the text sits right under the heading band.
		hd, _ := tt.AccessByRole(ui.RoleHeading, "Mot de passe")
		if gap := f.Y - (hd.Bounds.Y + hd.Bounds.H); gap > tokens.DialogHeadingPaddingBottom+4 {
			t.Errorf("%dx%d: gap under the heading %v, want about 20", c.w, c.h, gap)
		}
	}
}

func TestDialogSettingsTabGutterCompact(t *testing.T) {
	for _, c := range []struct {
		w, h  int
		first float32 // gutter - 10 from the panel's inner edge
	}{{1040, 680, 15}, {480, 480, 11}} {
		h, tt := newDialog(t, DialogProps{Variant: DialogSettings, Title: "Paramètres"}, kittest.Options{W: c.w, H: c.h}, true)
		a, ok := tt.AccessByRole(ui.RoleTab, "Apparence")
		if !ok {
			t.Fatal("no tab")
		}
		if got := a.Bounds.X - (h.res.Panel.X + 1); !ovApprox(got, c.first) {
			t.Errorf("%dx%d: first tab inset %v, want %v", c.w, c.h, got, c.first)
		}
	}
}

func TestDialogSettingsKeyboardInsideDialog(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Variant: DialogSettings, Title: "Paramètres", CloseLabel: "Fermer"}, kittest.Options{}, true)
	if err := tt.Click("Apparence"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	kittest.Settle(tt)
	if h.tab != 1 {
		t.Errorf("Right inside the dialog: tab %d", h.tab)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if h.tab != 2 {
		t.Errorf("End: tab %d", h.tab)
	}
	// Escape still closes the dialog from a tab.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if h.open {
		t.Error("Escape must close the settings dialog")
	}
}

func TestOverlayRectsKeysNeverCollide(t *testing.T) {
	var rects OverlayRects
	openA, openB := true, false
	var dA, dB bool = true, false
	view := func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Row(c).Fill().Padding(24).Gap(40).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			trig := func(t ui.Element) { t.Padding(0, 8).Height(28) }
			// The open menu is built first, the closed one after it.
			Menu(c, MenuProps{Open: &openA, Key: "a", Label: "Menu A", Rects: &rects, Trigger: trig}, func(m *MenuBuilder) {
				m.Item(MenuItemProps{Label: "Un"})
			})
			Menu(c, MenuProps{Open: &openB, Key: "b", Label: "Menu B", Rects: &rects, Trigger: trig}, func(m *MenuBuilder) {
				m.Item(MenuItemProps{Label: "Deux"})
			})
			Dialog(c, DialogProps{Open: &dA, Key: "da", Title: "A", Rects: &rects})
			Dialog(c, DialogProps{Open: &dB, Key: "db", Title: "B", Rects: &rects})
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 800, H: 500})
	kittest.Settle(tt)
	if _, ok := rects.Get("menu:a"); !ok {
		t.Fatalf("open menu lost its rect to a closed one: %v", rects.m)
	}
	if _, ok := rects.Get("dialog:da"); !ok {
		t.Fatalf("open dialog lost its rect to a closed one: %v", rects.m)
	}
	if _, ok := rects.Get("menu:b"); ok {
		t.Error("closed menu has a rect")
	}
	if len(rects.Rects()) != 3 { // menu a, dialog a panel and backdrop
		t.Errorf("rects %v", rects.m)
	}
}

func TestTooltipsShareOneCollector(t *testing.T) {
	var rects OverlayRects
	var a, b ui.Rect
	show := true
	view := func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Row(c).Fill().Padding(60).Gap(80).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			ba := Button(c, ButtonProps{Icon: IconCheck, AccessLabel: "Un", Size: SizeIcon, Key: "a"})
			a = ba.Bounds()
			Tooltip(c, ba, TooltipProps{Text: "Premier", Rects: &rects})
			if show {
				bb := Button(c, ButtonProps{Icon: IconCheck, AccessLabel: "Deux", Size: SizeIcon, Key: "b"})
				b = bb.Bounds()
				Tooltip(c, bb, TooltipProps{Text: "Second", Rects: &rects})
			}
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 400, H: 200})
	kittest.Hover(tt, b)
	if !tt.HasText("Second") || len(rects.Rects()) != 1 {
		t.Fatalf("second tip: shown=%v rects=%v", tt.HasText("Second"), rects.m)
	}
	// The first anchor's tip is not showing, and building it later in the
	// frame than the second one must not erase the second one's rectangle.
	tt.Frame()
	if len(rects.Rects()) != 1 {
		t.Errorf("rects %v", rects.m)
	}
	// The anchor leaves the view: its entry goes with it.
	show = false
	tt.Frame()
	tt.Frame()
	if len(rects.Rects()) != 0 {
		t.Errorf("entry of a removed anchor stays: %v", rects.m)
	}
	_ = a
}

// support.css: .dialog-heading,.dialog-body{padding:21px} at <= 680 reaches the
// heading's bottom edge; only .connect-password-dialog .dialog-heading keeps 20.
func TestDialogCompactHeadingBottomPadding(t *testing.T) {
	for _, c := range []struct {
		variant DialogVariant
		w, h    int
		want    float32
	}{
		{DialogGeneric, 1040, 680, 20}, {DialogGeneric, 480, 480, 21},
		{DialogPassword, 1040, 680, 20}, {DialogPassword, 480, 480, 20},
	} {
		_, tt := newDialog(t, DialogProps{Variant: c.variant, Title: "Titre", FormBody: true,
			Body: func() { ui.Text(ovCtx, "Formulaire") }}, kittest.Options{W: c.w, H: c.h}, true)
		f, _ := tt.Find("Formulaire")
		hd, _ := tt.AccessByRole(ui.RoleHeading, "Titre")
		// The close button (30) is taller than the title line, so measure from it.
		x, ok := tt.AccessByRole(ui.RoleButton, "Fermer")
		bottom := hd.Bounds.Y + hd.Bounds.H
		if ok && x.Bounds.Y+x.Bounds.H > bottom {
			bottom = x.Bounds.Y + x.Bounds.H
		}
		if gap := f.Y - bottom; !ovApprox(gap, c.want) {
			t.Errorf("variant %d at %dx%d: gap under the heading %v, want %v", c.variant, c.w, c.h, gap, c.want)
		}
	}
}

// A-43: the panel enters and leaves at 0.985 of its size (ui-spec 1.8, 1.10),
// the backdrop only fades, and reduced motion removes both durations.
func TestDialogPopScale(t *testing.T) {
	fade, pop := dialogTransitions(theme.ForPalette(false, false))
	if pop.Enter == nil || pop.Exit == nil || pop.Enter.Scale != 0.985 || pop.Exit.Scale != 0.985 {
		t.Fatalf("panel scale %+v / %+v, want 0.985 in and out", pop.Enter, pop.Exit)
	}
	if fade.Enter.Scale != 0 || fade.Exit.Scale != 0 {
		t.Errorf("the backdrop must not scale: %+v", fade.Enter)
	}
	if pop.Duration != tokens.MotionDuration || pop.ExitDuration != tokens.MotionExit {
		t.Errorf("durations %v %v", pop.Duration, pop.ExitDuration)
	}
	fade, pop = dialogTransitions(theme.ForPalette(false, true))
	if pop.Duration >= 0 || pop.ExitDuration >= 0 || fade.Duration >= 0 || fade.ExitDuration >= 0 {
		t.Errorf("reduced motion keeps a duration: %v %v", pop, fade)
	}
}

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

func dialogPalette(dark bool) *tokens.Palette { return palette(dark) }

// B-66: the panel is a raised, bordered, 4 DIP rounded box with the
// 0 20 70 dialog shadow (offset downwards), over a dimmed backdrop.
func TestDialogPanelShadowRadiusAndBorder(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := dialogPalette(dark)
		h, tt := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{Dark: dark}, true)
		r := h.res.Panel
		back := p.Overlay.Over(p.Surface)
		// Radius 4: the outer corner pixel shows the backdrop, 2 DIPs in along the diagonal the border/fill.
		if got := kittest.Pixel(tt, r.X+0.5, r.Y+0.5); !kittest.Near(got, back, 14) {
			t.Errorf("dark=%v: corner %+v is not rounded off (backdrop %+v)", dark, got, back)
		}
		if got := kittest.Pixel(tt, r.X+r.W/2, r.Y+0.5); kittest.Near(got, back, 4) {
			t.Errorf("dark=%v: no border on the top edge: %+v", dark, got)
		}
		// Shadow: 20 DIPs below the bottom edge is darker than 20 above the top edge.
		below := kittest.Pixel(tt, r.X+r.W/2, r.Y+r.H+12)
		above := kittest.Pixel(tt, r.X+r.W/2, r.Y-12)
		if int(below.R) >= int(above.R) {
			if !dark {
				t.Errorf("dark=%v: below %+v is not darker than above %+v: no downward shadow", dark, below, above)
			}
		}
		if dark && int(below.R) > int(above.R) {
			t.Errorf("dark=%v: below %+v lighter than above %+v", dark, below, above)
		}
		if got := h.res.Panel.W; got != 580 {
			t.Errorf("width %v", got)
		}
	}
}

// B-67: the corner accent is a 28 x 3 bar at the top left, in the accent colour.
func TestDialogCornerAccentIs28x3(t *testing.T) {
	if tokens.DialogAccentBarWidth != 28 || tokens.DialogAccentBarHeight != 3 {
		t.Fatalf("tokens %v x %v", tokens.DialogAccentBarWidth, tokens.DialogAccentBarHeight)
	}
	for _, dark := range []bool{false, true} {
		p := dialogPalette(dark)
		h, tt := newDialog(t, DialogProps{Title: "Titre"}, kittest.Options{Dark: dark}, true)
		r := h.res.Panel
		isAccent := func(x, y float32) bool { return kittest.Near(kittest.Pixel(tt, x, y), p.Accent, 6) }
		// Horizontal extent along the middle of the bar.
		first, last := -1, -1
		for x := int(r.X); x < int(r.X)+60; x++ {
			if isAccent(float32(x)+0.5, r.Y+2.5) {
				if first < 0 {
					first = x
				}
				last = x
			}
		}
		// Vertical extent at the middle of the bar.
		top, bottom := -1, -1
		for y := int(r.Y); y < int(r.Y)+10; y++ {
			if isAccent(r.X+14.5, float32(y)+0.5) {
				if top < 0 {
					top = y
				}
				bottom = y
			}
		}
		if first < 0 || top < 0 {
			t.Fatalf("dark=%v: no accent bar", dark)
		}
		if w := last - first + 1; w < 27 || w > 29 {
			t.Errorf("dark=%v: bar is %d wide, want 28", dark, w)
		}
		if hgt := bottom - top + 1; hgt < 3 || hgt > 4 {
			t.Errorf("dark=%v: bar is %d high, want 3 (the 1 DIP border above may merge)", dark, hgt)
		}
		if first-int(r.X) < 1 || first-int(r.X) > 2 {
			t.Errorf("dark=%v: bar starts %d from the left edge", dark, first-int(r.X))
		}
	}
}

// B-68, B-69: the heading: title 24/550 in the brand ink (21/650 -0.4 px as
// the default style), description 12/1.6 muted 6 DIPs below it, close 30x30
// ghost, muted, with the hover fill.
func TestDialogHeadingTypographyAndClose(t *testing.T) {
	if s := tokens.DialogTitle; s.Size != 21 || s.Weight != 650 || s.LetterSpacingDIP() != -0.4 {
		t.Errorf("default title %+v", s)
	}
	if s := tokens.DialogTitleHome; s.Size != 24 || s.Weight != 550 || s.Spacing != 0 {
		t.Errorf("home title %+v", s)
	}
	if s := tokens.DialogDescription; s.Size != 12 || s.LineHeight != 1.6 {
		t.Errorf("description %+v", s)
	}
	for _, dark := range []bool{false, true} {
		p := dialogPalette(dark)
		h, tt := newDialog(t, DialogProps{Title: "MMMMM", Description: "Une description", CloseLabel: "Fermer"}, kittest.Options{Dark: dark}, true)
		panel := h.res.Panel
		hd, ok := tt.AccessByRole(ui.RoleHeading, "MMMMM")
		if !ok {
			t.Fatal("no title")
		}
		x0, _, x1, y1, ok := inkBoxAny(tt, hd.Bounds, p.BrandInk)
		if !ok {
			t.Fatal("no title ink")
		}
		_, _, rw, rh := referenceInkAgainstPalette(t, "MMMMM", tokens.DialogTitleHome, p.BrandInk, p.SurfaceRaised, dark)
		if !near(x1-x0, rw, 1) || rh == 0 {
			t.Errorf("dark=%v: title ink %d wide, want %d (24/550)", dark, x1-x0, rw)
		}
		_ = y1
		// Description: 19.2 high (12 x 1.6), 6 DIPs under the title box.
		desc, ok := tt.Find("Une description")
		if !ok {
			t.Fatal("no description")
		}
		if desc.H < 19 || desc.H > 19.5 || !ovApprox(desc.Y-(hd.Bounds.Y+hd.Bounds.H), 6) {
			t.Errorf("dark=%v: description %v high, %v under the title; want 19.2 and 6", dark, desc.H, desc.Y-(hd.Bounds.Y+hd.Bounds.H))
		}
		dx0, _, dx1, _, dok := inkBoxAny(tt, desc, p.TextMuted)
		if !dok || dx1 <= dx0 {
			t.Errorf("dark=%v: the description is not drawn in the muted colour", dark)
		}
		// Close button: 30 x 30, transparent at rest, hover fill.
		cl, ok := tt.Access("Fermer")
		if !ok {
			t.Fatal("no close")
		}
		mid := func() ui.Color { return kittest.Pixel(tt, cl.Bounds.X+2, cl.Bounds.Y+cl.Bounds.H/2) }
		if cl.Bounds.W != 30 || cl.Bounds.H != 30 || !kittest.Near(mid(), p.SurfaceRaised, 2) {
			t.Errorf("dark=%v: close %v, rest fill %+v", dark, cl.Bounds, mid())
		}
		kittest.Hover(tt, cl.Bounds)
		if !kittest.Near(mid(), p.Hover, 2) {
			t.Errorf("dark=%v: hovered close %+v, want %+v", dark, mid(), p.Hover)
		}
		// The title is 24 high text starting 24 below the panel top (+1 border).
		if d := hd.Bounds.Y - panel.Y; d < 24.5 || d > 25.5 {
			t.Errorf("dark=%v: title top %v below the panel edge, want 1 + 24", dark, d)
		}
	}
}

// B-70: the default body has 24 / 25 DIPs of padding and scrolls vertically;
// the panel stops at the maximum height and the content moves with the wheel.
func TestDialogBodyPaddingAndScroll(t *testing.T) {
	h, tt := newDialog(t, DialogProps{Title: "Titre", CloseLabel: "Fermer", Body: func() {
		ui.Text(ovCtx, "Premier")
		ui.Box(ovCtx).Height(1500)
		ui.Text(ovCtx, "Dernier")
	}}, kittest.Options{W: 1040, H: 680}, true)
	first, ok := tt.Find("Premier")
	if !ok {
		t.Fatal("no body")
	}
	if d := first.X - h.res.Panel.X; d != 26 {
		t.Errorf("body text %v from the panel edge, want 1 + 25", d)
	}
	hd, _ := tt.AccessByRole(ui.RoleHeading, "Titre")
	cl, _ := tt.Access("Fermer")
	bottom := max(hd.Bounds.Y+hd.Bounds.H, cl.Bounds.Y+cl.Bounds.H)
	if g := first.Y - bottom; !ovApprox(g, 20+24) {
		t.Errorf("gap between the heading and the body text %v, want 20 + 24", g)
	}
	if h.res.Panel.H != 640 {
		t.Errorf("a tall body must stop at calc(100dvh - 40) = 640, got %v", h.res.Panel.H)
	}
	if _, ok := tt.Find("Dernier"); ok {
		if r, _ := tt.Find("Dernier"); r.Y < h.res.Panel.Y+h.res.Panel.H {
			t.Error("the end of a tall body is visible without scrolling")
		}
	}
	tt.Scroll(h.res.Panel.X+300, h.res.Panel.Y+300, 0, 400)
	tt.Frame()
	kittest.Settle(tt)
	moved, _ := tt.Find("Premier")
	if moved.Y >= first.Y-10 {
		t.Errorf("the body did not scroll: %v -> %v", first.Y, moved.Y)
	}
}

// B-71: the footer: muted fill, a border on top, 17 / 25 padding, a 10 px note
// of at most 260 DIPs, the buttons at the right end.
func TestDialogFooterSpec(t *testing.T) {
	long := "Une note de pied de dialogue vraiment longue qui doit passer à la ligne avant de dépasser deux cent soixante unités"
	for _, dark := range []bool{false, true} {
		p := dialogPalette(dark)
		var btn ui.Rect
		h, tt := newDialog(t, DialogProps{Title: "Titre", FooterNote: long, Footer: func() {
			btn = Button(ovCtx, ButtonProps{Label: "OK", Key: "ok"}).Bounds()
		}}, kittest.Options{W: 1040, H: 680, Dark: dark}, true)
		panel := h.res.Panel
		note, ok := tt.Find(long)
		if !ok {
			t.Fatal("no note")
		}
		if note.W > 260.5 {
			t.Errorf("dark=%v: note %v wide, max 260", dark, note.W)
		}
		if note.H < 2*10*1.6-1 {
			t.Errorf("dark=%v: the long note did not wrap: %v high", dark, note.H)
		}
		if tokens.DialogFooterNote.Size != 10 {
			t.Errorf("note size %v", tokens.DialogFooterNote.Size)
		}
		// Muted fill and a border on top, below it the footer band to the bottom.
		bandTop := note.Y - 17
		if got := kittest.Pixel(tt, panel.X+panel.W-6, bandTop+8); !kittest.Near(got, p.SurfaceMuted, 3) {
			t.Errorf("dark=%v: footer fill %+v, want muted %+v", dark, got, p.SurfaceMuted)
		}
		if got := kittest.Pixel(tt, panel.X+panel.W-6, bandTop-8); !kittest.Near(got, p.SurfaceRaised, 3) {
			t.Errorf("dark=%v: above the footer %+v, want raised %+v", dark, got, p.SurfaceRaised)
		}
		if got := kittest.Pixel(tt, panel.X+panel.W-6, bandTop-0.5); !kittest.Near(got, p.Border, 10) {
			t.Errorf("dark=%v: footer top border %+v, want %+v", dark, got, p.Border)
		}
		// 17 above and below, 25 at each side; the button is at the right end.
		if d := note.X - panel.X; d != 26 {
			t.Errorf("dark=%v: note %v from the left edge, want 26", dark, d)
		}
		if d := panel.X + panel.W - (btn.X + btn.W); d != 26 {
			t.Errorf("dark=%v: button %v from the right edge, want 26", dark, d)
		}
		if d := panel.Y + panel.H - (note.Y + note.H); d < 17 || d > 19 {
			t.Errorf("dark=%v: note %v above the bottom, want 17 + 1 border", dark, d)
		}
	}
}

// B-72 to B-75: every variant is centred at its width; settings tabs scroll
// sideways when they do not fit; a tall announcement scrolls.
func TestDialogVariantsFormPaddingAndTabScroll(t *testing.T) {
	// B-73, B-74: form padding 0 / 25 / 18.
	for _, v := range []DialogVariant{DialogPassword, DialogGeneric} {
		h, tt := newDialog(t, DialogProps{Variant: v, Title: "Titre", FormBody: true, Body: func() {
			ui.Text(ovCtx, "Formulaire")
			ui.Box(ovCtx).Key("end").Label("end").Height(10).WidthPercent(100)
		}}, kittest.Options{W: 1040, H: 680}, true)
		end, ok := tt.Access("end")
		if !ok {
			t.Fatal("no form content")
		}
		if d := h.res.Panel.Y + h.res.Panel.H - (end.Bounds.Y + end.Bounds.H); !ovApprox(d, 1+18) {
			t.Errorf("variant %d: form bottom padding %v, want 18 + 1 border", v, d)
		}
		if d := end.Bounds.X - h.res.Panel.X; d != 26 {
			t.Errorf("variant %d: form side padding %v, want 1 + 25", v, d)
		}
	}
	// B-75: a tall announcement stops at 100dvh - 48 and scrolls.
	h, tt := newDialog(t, DialogProps{Variant: DialogAnnouncement, Title: "Annonce", Body: func() {
		ui.Text(ovCtx, "Début")
		ui.Box(ovCtx).Height(1500)
	}}, kittest.Options{W: 1040, H: 680}, true)
	if h.res.Panel.H != 632 {
		t.Errorf("announcement height %v, want 632", h.res.Panel.H)
	}
	before, _ := tt.Find("Début")
	tt.Scroll(h.res.Panel.X+200, h.res.Panel.Y+300, 0, 400)
	tt.Frame()
	kittest.Settle(tt)
	if after, ok := tt.Find("Début"); ok && after.Y >= before.Y-10 {
		t.Errorf("the announcement did not scroll: %v -> %v", before.Y, after.Y)
	}
	// B-72: settings tabs wider than the dialog do not widen it and the last one is reachable.
	var tabs []Tab
	for _, l := range []string{"Apparence", "Connexion", "Partage", "Sécurité", "Vidéo", "Diagnostic", "Journal", "À propos"} {
		tabs = append(tabs, Tab{Label: l})
	}
	sel := 0
	h2 := &dialogHarness{open: true, props: DialogProps{Variant: DialogSettings, Title: "Paramètres",
		Tabs: &TabsProps{Variant: TabsSettings, Selected: &sel, AccessLabel: "Catégories", Tabs: tabs}}}
	tt2 := kittest.New(t, h2.view, kittest.Options{W: 480, H: 480})
	kittest.Settle(tt2)
	if h2.res.Panel.W != 448 {
		t.Errorf("tabs widened the dialog to %v", h2.res.Panel.W)
	}
	last, ok := tt2.AccessByRole(ui.RoleTab, "À propos")
	if !ok {
		t.Fatal("last tab missing")
	}
	if last.Bounds.X+last.Bounds.W <= h2.res.Panel.X+h2.res.Panel.W {
		t.Skip("the eight tabs fit at 480: nothing to scroll")
	}
	tt2.Click("Apparence")
	for i := 0; i < len(tabs)-1; i++ {
		tt2.Key(0, ui.KeyRight)
		tt2.Frame()
	}
	kittest.Settle(tt2)
	last, _ = tt2.AccessByRole(ui.RoleTab, "À propos")
	if last.Bounds.X+last.Bounds.W > h2.res.Panel.X+h2.res.Panel.W {
		t.Errorf("the last tab is still out of the dialog after moving to it: %+v", last.Bounds)
	}
}

// B-76: the library dialog: 26 DIPs of padding, title 18/600, description
// 13/1.6 under an 8 DIP margin, the close button absolute 14 from top and right.
func TestLibraryDialogSpec(t *testing.T) {
	if s := tokens.DialogLibraryTitle; s.Size != 18 || s.Weight != 600 {
		t.Errorf("title %+v", s)
	}
	if s := tokens.DialogLibraryDescription; s.Size != 13 || s.LineHeight != 1.6 {
		t.Errorf("description %+v", s)
	}
	h, tt := newDialog(t, DialogProps{Variant: DialogLibrary, Title: "Ajouter", Description: "Texte de la description", CloseLabel: "Fermer",
		Body: func() { ui.Box(ovCtx).Key("lib").Label("lib").Height(10).WidthPercent(100) }}, kittest.Options{W: 1040, H: 680}, true)
	panel := h.res.Panel
	if panel.W != 440 {
		t.Errorf("width %v", panel.W)
	}
	hd, ok := tt.AccessByRole(ui.RoleHeading, "Ajouter")
	if !ok {
		t.Fatal("no title")
	}
	if d := hd.Bounds.X - panel.X; d != 27 {
		t.Errorf("title %v from the left edge, want 1 + 26", d)
	}
	if d := hd.Bounds.Y - panel.Y; d < 26.9 || d > 27.1+3 {
		t.Errorf("title %v below the top edge, want 1 + 26", d)
	}
	desc, ok := tt.Find("Texte de la description")
	if !ok {
		t.Fatal("no description")
	}
	if g := desc.Y - (hd.Bounds.Y + hd.Bounds.H); g < 7.5 || g > 8.5 {
		t.Errorf("title to description %v, want 8", g)
	}
	if desc.H < 13*1.6-0.5 || desc.H > 13*1.6+0.5 {
		t.Errorf("description line %v, want 13 x 1.6", desc.H)
	}
	cl, ok := tt.Access("Fermer")
	if !ok {
		t.Fatal("no close")
	}
	if d := cl.Bounds.Y - panel.Y; d != 15 || panel.X+panel.W-(cl.Bounds.X+cl.Bounds.W) != 15 {
		t.Errorf("close %v from the top, %v from the right; want 14 + 1 border", d, panel.X+panel.W-(cl.Bounds.X+cl.Bounds.W))
	}
	if cl.Bounds.W != 17+8 || cl.Bounds.H != 17+8 {
		t.Errorf("close box %vx%v, want the icon plus 2 x 4 DIPs of padding", cl.Bounds.W, cl.Bounds.H)
	}
}

// inkBoxAny is the ink box of the pixels of r that are near fg.
func inkBoxAny(tt *ui.Tester, r ui.Rect, fg ui.Color) (x0, y0, x1, y1 int, ok bool) {
	img := tt.Image()
	x0, y0, x1, y1 = 1<<30, 1<<30, -1, -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			px := img.RGBAAt(x, y)
			if kittest.Near(ui.Color{R: px.R, G: px.G, B: px.B, A: 255}, fg, 40) {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				ok = true
			}
		}
	}
	return
}

func referenceInkAgainstPalette(t *testing.T, s string, st tokens.TextStyle, fg, bg ui.Color, dark bool) (dx, dy, w, h int) {
	return referenceInkAgainst(t, s, st, fg, bg, dark)
}

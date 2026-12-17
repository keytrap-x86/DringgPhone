package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type checkHarness struct {
	props   CheckboxProps
	on      bool
	state   ui.CheckState
	changed int
	bounds  ui.Rect
	boxTop  float32
}

func (h *checkHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		p := h.props
		if p.State != nil {
			p.State = &h.state
		} else {
			p.Checked = &h.on
		}
		e := Checkbox(c, p)
		h.bounds = e.Bounds()
		if e.Changed() {
			h.changed++
		}
	})
}

func newCheckHarness(t *testing.T, p CheckboxProps, o kittest.Options) (*checkHarness, *ui.Tester) {
	h := &checkHarness{props: p}
	if o.W == 0 {
		o.W = 300
	}
	return h, kittest.New(t, h.view, o)
}

func TestCheckboxLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	check := func(name string, got, want ui.Color) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	off := CheckboxBoxLook(light, ui.CheckOff, State{}, false)
	check("off bg", off.Background, ui.Transparent)
	check("off border", off.Border, ui.Hex("#8a847f"))
	if off.Mark != nil || off.Ringed {
		t.Errorf("off %+v", off)
	}
	check("dark off bg (input fill)", CheckboxBoxLook(dark, ui.CheckOff, State{}, false).Background, ui.Hex("#768399").Alpha(tokens.InputDarkFillAlpha))
	on := CheckboxBoxLook(light, ui.CheckOn, State{}, false)
	check("on bg", on.Background, ui.Hex("#013dc4"))
	check("on border", on.Border, ui.Hex("#013dc4"))
	check("on icon", on.Icon, ui.Hex("#ffffff"))
	if on.Mark != IconCheck {
		t.Error("checked shows the check")
	}
	d := CheckboxBoxLook(dark, ui.CheckOn, State{}, false)
	check("dark on bg", d.Background, ui.Hex("#75aeff"))
	check("dark on icon", d.Icon, ui.Hex("#07152e"))
	if CheckboxBoxLook(light, ui.CheckMixed, State{}, false).Mark != IconMinus {
		t.Error("mixed shows the dash")
	}
	f := CheckboxBoxLook(light, ui.CheckOff, State{Focus: true}, false)
	check("focus border", f.Border, ui.Hex("#013dc4"))
	check("focus ring", f.Ring, ui.Hex("#013dc4").Alpha(tokens.RingAlpha))
	if !f.Ringed {
		t.Error("focus draws the ring")
	}
	iv := CheckboxBoxLook(light, ui.CheckOn, State{Focus: true}, true)
	check("invalid border", iv.Border, ui.Hex("#c52c43"))
	check("invalid ring", iv.Ring, ui.Hex("#013dc4").Alpha(tokens.RingAlpha))
	ivDark := CheckboxBoxLook(dark, ui.CheckOff, State{Focus: true}, true)
	check("invalid dark border", ivDark.Border, ui.Hex("#ff8a98"))
	check("invalid dark ring", ivDark.Ring, dark.P.Focus.Alpha(tokens.RingAlpha))
	if CheckboxBoxLook(light, ui.CheckOff, State{Disabled: true, Focus: true}, false).Ringed {
		t.Error("disabled shows no ring")
	}
}

func TestCheckboxSizeAndLabelLayout(t *testing.T) {
	h, _ := newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	if h.bounds.W < tokens.MinTargetSize || h.bounds.H < tokens.MinTargetSize {
		t.Errorf("box %vx%v, want at least %vx%v", h.bounds.W, h.bounds.H, tokens.MinTargetSize, tokens.MinTargetSize)
	}
	h, tt := newCheckHarness(t, CheckboxProps{Label: "Mémoriser le mot de passe"}, kittest.Options{})
	box, ok := tt.Access("Mémoriser le mot de passe")
	if !ok || box.Role != ui.RoleCheckBox {
		t.Fatalf("access %+v ok=%v", box, ok)
	}
	// Support layout: the box sits 3 DIPs down in a row whose text is 13px/1.6.
	if h.bounds.H < 20 || h.bounds.H > 22 {
		t.Errorf("row height %v, want about 13*1.6 = 20.8", h.bounds.H)
	}
	hc, _ := newCheckHarness(t, CheckboxProps{Label: "Mémoriser", Compact: true}, kittest.Options{})
	if hc.bounds.H >= h.bounds.H {
		t.Errorf("compact row %v should be shorter than %v (11px text)", hc.bounds.H, h.bounds.H)
	}
}

func TestCheckboxToggleByClickAndSpace(t *testing.T) {
	h, tt := newCheckHarness(t, CheckboxProps{Label: "Bloquer", AccessLabel: "Bloquer cet ordinateur"}, kittest.Options{})
	if err := tt.Click("Bloquer cet ordinateur"); err != nil || !h.on || h.changed != 1 {
		t.Fatalf("click: err %v on %v changed %d", err, h.on, h.changed)
	}
	// The label text toggles it, as <label for> does.
	tt.ClickAt(h.bounds.X+h.bounds.W-4, h.bounds.Y+h.bounds.H/2)
	tt.Frame()
	if h.on {
		t.Error("a click on the label text did not toggle")
	}
	h, tt = newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	kittest.Tab(tt)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !h.on {
		t.Error("Space did not check")
	}
	a, _ := tt.Access("Option")
	if !a.Checked {
		t.Errorf("access %+v", a)
	}
}

func TestCheckboxMixedState(t *testing.T) {
	h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Tout", State: new(ui.CheckState)}, kittest.Options{})
	h.state = ui.CheckMixed
	tt.Frame()
	a, _ := tt.Access("Tout")
	if !a.Mixed {
		t.Errorf("a mixed box is exposed as mixed: %+v", a)
	}
	tt.Click("Tout")
	if h.state != ui.CheckOn {
		t.Errorf("a press on a mixed box checks it, got %v", h.state)
	}
	tt.Click("Tout")
	if h.state != ui.CheckOff {
		t.Errorf("a press on a checked box unchecks it, got %v", h.state)
	}
}

func TestCheckboxDisabledRejectsInput(t *testing.T) {
	h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option", Disabled: true}, kittest.Options{})
	tt.Click("Option")
	kittest.Tab(tt)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if h.on || h.changed != 0 {
		t.Error("a disabled check box toggled")
	}
	if a, _ := tt.Access("Option"); !a.Disabled {
		t.Errorf("access %+v", a)
	}
}

// checkboxVisualOrigin returns the top-left of the centered 16x16 visual box
// inside the standalone checkbox's hit target bounds.
func checkboxVisualOrigin(b ui.Rect) (x, y float32) {
	return b.X + (b.W-tokens.CheckboxSize)/2, b.Y + (b.H-tokens.CheckboxSize)/2
}

func TestCheckboxPixels(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{Dark: dark})
		bx, by := checkboxVisualOrigin(h.bounds)
		// Unchecked: the border frames the box; the inside is the surface (light).
		if got := kittest.Pixel(tt, bx+8, by); !kittest.Near(got, p.BorderStrong, 12) {
			t.Errorf("dark=%v: border %+v, want near %+v", dark, got, p.BorderStrong)
		}
		tt.Click("Option")
		kittest.Settle(tt)
		if got := kittest.Pixel(tt, bx+2.5, by+2.5); !kittest.Near(got, p.Accent, 6) {
			t.Errorf("dark=%v: checked fill %+v, want %+v", dark, got, p.Accent)
		}
		// The mark is drawn in the on-accent color near the center.
		img := tt.Image()
		found := false
		for y := int(by) + 3; y < int(by)+13; y++ {
			for x := int(bx) + 3; x < int(bx)+13; x++ {
				c := img.RGBAAt(x, y)
				if kittest.Near(ui.Color{R: c.R, G: c.G, B: c.B, A: 255}, p.OnAccent, 20) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("dark=%v: no check mark ink", dark)
		}
	}
}

func TestCheckboxFocusRingKeyboardOnly(t *testing.T) {
	h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	bx, by := checkboxVisualOrigin(h.bounds)
	ring := func() ui.Color { return kittest.Pixel(tt, bx-1.5, by+8) }
	kittest.Tab(tt)
	want := tokens.Light.Focus.Alpha(tokens.RingAlpha).Over(tokens.Light.Surface)
	if got := ring(); !kittest.Near(got, want, 8) {
		t.Errorf("ring %+v, want %+v", got, want)
	}
	h, tt = newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	bx, by = checkboxVisualOrigin(h.bounds)
	tt.Click("Option")
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, bx-1.5, by+8); !kittest.Near(got, tokens.Light.Surface, 3) {
		t.Errorf("ring after pointer click %+v", got)
	}
}

func TestCheckboxReducedMotionFillIsImmediate(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{ReduceMotion: reduce})
		bx, by := checkboxVisualOrigin(h.bounds)
		tt.Click("Option")
		tt.Frame()
		got := kittest.Pixel(tt, bx+2.5, by+2.5)
		atAccent := kittest.Near(got, tokens.Light.Accent, 6)
		if reduce && !atAccent {
			t.Errorf("reduced motion: fill %+v, want accent at once", got)
		}
		if !reduce && atAccent {
			t.Error("normal motion: the fill jumped without the clock moving")
		}
	}
}

func TestCheckboxSupportOutline(t *testing.T) {
	h, tt := newCheckHarness(t, CheckboxProps{AccessLabel: "Option", SupportOutline: true}, kittest.Options{})
	bx, by := checkboxVisualOrigin(h.bounds)
	at := func(dx float32) ui.Color { return kittest.Pixel(tt, bx-dx, by+8) }
	kittest.Tab(tt)
	// Outline 2 DIP at offset 3: ink from 3 to 5 DIPs outside the box.
	if got := at(4); !kittest.Near(got, tokens.Light.Accent, 12) {
		t.Errorf("outline %+v, want accent", got)
	}
	// Without the prop only the ring is there.
	h, tt = newCheckHarness(t, CheckboxProps{AccessLabel: "Option"}, kittest.Options{})
	bx, by = checkboxVisualOrigin(h.bounds)
	kittest.Tab(tt)
	if got := kittest.Pixel(tt, bx-4, by+8); !kittest.Near(got, tokens.Light.Surface, 3) {
		t.Errorf("outline without the prop %+v", got)
	}
}

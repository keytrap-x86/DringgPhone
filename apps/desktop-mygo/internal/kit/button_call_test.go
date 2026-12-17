package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// The solid call variants (docs/ui-spec.md 4.1, 4.2): look table, sizes and
// pixels at rest, hover, focus and disabled in both themes.

// Parity rows: UI-230.
func TestCallVariantsLookTable(t *testing.T) {
	check := func(name string, got, want ui.Color) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		s := ButtonLook(env, VariantSuccess, State{})
		check("success bg", s.Background, p.SuccessSolid)
		check("success fg", s.Foreground, p.OnSuccess)
		check("success hover", ButtonLook(env, VariantSuccess, State{Hovered: true}).Background, p.SuccessSolid.Alpha(0.9))
		check("success ring (the Focus token, drawn as an outline)", s.Ring, p.Focus)
		d := ButtonLook(env, VariantDanger, State{})
		check("danger bg (full strength in both themes)", d.Background, p.DangerSolid)
		check("danger fg", d.Foreground, p.OnDanger)
		check("danger hover", ButtonLook(env, VariantDanger, State{Hovered: true}).Background, p.DangerSolid.Alpha(0.9))
		check("danger ring (the Focus token, drawn as an outline)", d.Ring, p.Focus)
		// A disabled button never shows hover; focus is independent.
		check("disabled no hover", ButtonLook(env, VariantSuccess, State{Disabled: true, Hovered: true}).Background, p.SuccessSolid)
		if !s.Shadow || !d.Shadow {
			t.Error("solid variants carry shadow-xs like the default one")
		}
	}
	// Destructive keeps full strength in dark so fill-vs-surface stays >= 3:1 (WCAG 1.4.11).
	if got := ButtonLook(theme.ForPalette(true, false), VariantDestructive, State{}).Background; got != tokens.Dark.DangerSolid {
		t.Errorf("destructive dark changed: %+v", got)
	}
}

func TestCallVariantPixels(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, v := range []struct {
			name string
			v    ButtonVariant
			fill ui.Color
		}{{"success", VariantSuccess, pal.SuccessSolid}, {"danger", VariantDanger, pal.DangerSolid}} {
			props := ButtonProps{Label: "Appeler", Variant: v.v, Icon: IconPhone}
			h, tt := newHarness(t, props, kittest.Options{Dark: dark})
			x, y := pad(h.bounds)
			if got := kittest.Pixel(tt, x, y); !kittest.Near(got, v.fill, 2) {
				t.Errorf("%s dark=%v rest %+v, want %+v", v.name, dark, got, v.fill)
			}
			// Hover: 90 % of the fill over the surface, once settled.
			kittest.Hover(tt, h.bounds)
			want := v.fill.Alpha(0.9).Over(pal.Surface)
			if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 3) {
				t.Errorf("%s dark=%v hover %+v, want %+v", v.name, dark, got, want)
			}
			// Keyboard focus: a full-strength accent outline 3 DIPs off the box (the old ring,
			// the fill at 50 %, was 1.7:1 to 2.3:1 on the surface). The 3 DIP gap shows the surface,
			// so the outline never merges with the fill, and it is 3:1 or more against the surface.
			h, tt = newHarness(t, props, kittest.Options{Dark: dark})
			kittest.Tab(tt)
			midY := h.bounds.Y + h.bounds.H/2
			if got := kittest.Pixel(tt, h.bounds.X-1.5, midY); !kittest.Near(got, pal.Surface, 3) {
				t.Errorf("%s dark=%v: the gap between the box and the outline %+v, want the surface %+v", v.name, dark, got, pal.Surface)
			}
			outline := kittest.Pixel(tt, h.bounds.X-4, midY)
			if !kittest.Near(outline, pal.Focus, 12) {
				t.Errorf("%s dark=%v focus outline %+v, want the Focus token %+v", v.name, dark, outline, pal.Focus)
			}
			if r := wcag(outline, pal.Surface); r < 3 {
				t.Errorf("%s dark=%v focus outline is %.2f:1 on the surface, want >= 3:1", v.name, dark, r)
			}
			if kittest.Near(outline, v.fill, 20) {
				t.Errorf("%s dark=%v focus outline %+v is the button fill %+v", v.name, dark, outline, v.fill)
			}
			// All four sides, and on top as well.
			for name, pt := range map[string][2]float32{"top": {h.bounds.X + h.bounds.W/2, h.bounds.Y - 4}, "right": {h.bounds.X + h.bounds.W + 4, midY}, "bottom": {h.bounds.X + h.bounds.W/2, h.bounds.Y + h.bounds.H + 4}} {
				if got := kittest.Pixel(tt, pt[0], pt[1]); !kittest.Near(got, pal.Focus, 14) {
					t.Errorf("%s dark=%v outline %s %+v", v.name, dark, name, got)
				}
			}
			// Disabled: dimmed in light, calm muted slate in dark.
			props.Disabled = true
			h, tt = newHarness(t, props, kittest.Options{Dark: dark})
			x, y = pad(h.bounds)
			dis, _, _ := DisabledSolidLook(theme.ForPalette(dark, false), v.v)
			if got := kittest.Pixel(tt, x, y); !kittest.Near(got, dis, 4) {
				t.Errorf("%s dark=%v disabled %+v, want %+v", v.name, dark, got, dis)
			}
		}
	}
}

// Parity rows: UI-071.
func TestCallSizeIs56High(t *testing.T) {
	h, _ := newHarness(t, ButtonProps{Label: "Appeler", Size: SizeCall, Variant: VariantSuccess, Icon: IconPhone}, kittest.Options{W: 320, H: 120})
	if h.bounds.H != 56 || tokens.ControlHeightLg != 56 {
		t.Errorf("call button height %v, want 56", h.bounds.H)
	}
	// An icon-less call button keeps 24 DIPs of padding each side.
	plain, _ := newHarness(t, ButtonProps{Label: "Appeler", Size: SizeCall}, kittest.Options{})
	tw, _ := textWidth(t, "Appeler", tokens.CallButtonText)
	if plain.bounds.W != tw+48 {
		t.Errorf("call button %v wide, want text %v + 48", plain.bounds.W, tw)
	}
	// The old sizes are untouched.
	if boxes[SizeLg].height != 40 || boxes[SizeDefault].height != 36 {
		t.Error("existing sizes changed")
	}
}

func TestCallVariantsClickAndName(t *testing.T) {
	h, tt := newHarness(t, ButtonProps{Label: "Répondre", AccessLabel: "Répondre à Alice", Variant: VariantSuccess}, kittest.Options{})
	if err := tt.Click("Répondre à Alice"); err != nil || h.clicked != 1 {
		t.Fatalf("click: %v %d", err, h.clicked)
	}
	h, tt = newHarness(t, ButtonProps{Label: "Raccrocher", Variant: VariantDanger, Disabled: true}, kittest.Options{})
	tt.Click("Raccrocher")
	if h.clicked != 0 {
		t.Error("a disabled button reports no click")
	}
}

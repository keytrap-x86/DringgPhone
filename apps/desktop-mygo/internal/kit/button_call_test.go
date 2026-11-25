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
		check("success ring", s.Ring, p.SuccessSolid.Alpha(0.5))
		d := ButtonLook(env, VariantDanger, State{})
		check("danger bg (full strength in both themes)", d.Background, p.DangerSolid)
		check("danger fg", d.Foreground, p.OnDanger)
		check("danger hover", ButtonLook(env, VariantDanger, State{Hovered: true}).Background, p.DangerSolid.Alpha(0.9))
		check("danger ring", d.Ring, p.DangerSolid.Alpha(0.5))
		// A disabled button never shows hover; focus is independent.
		check("disabled no hover", ButtonLook(env, VariantSuccess, State{Disabled: true, Hovered: true}).Background, p.SuccessSolid)
		if !s.Shadow || !d.Shadow {
			t.Error("solid variants carry shadow-xs like the default one")
		}
	}
	// The existing destructive look stays at 60 % in dark.
	if got := ButtonLook(theme.ForPalette(true, false), VariantDestructive, State{}).Background; got != tokens.Dark.DangerSolid.Alpha(0.6) {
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
			// Keyboard focus: the 3 DIP ring outside the box, the fill at 50 %.
			h, tt = newHarness(t, props, kittest.Options{Dark: dark})
			kittest.Tab(tt)
			ring := v.fill.Alpha(0.5).Over(pal.Surface)
			if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, ring, 8) {
				t.Errorf("%s dark=%v focus ring %+v, want %+v", v.name, dark, got, ring)
			}
			// Disabled: half opacity.
			props.Disabled = true
			h, tt = newHarness(t, props, kittest.Options{Dark: dark})
			x, y = pad(h.bounds)
			dis := v.fill.Alpha(0.5).Over(pal.Surface)
			if got := kittest.Pixel(tt, x, y); !kittest.Near(got, dis, 4) {
				t.Errorf("%s dark=%v disabled %+v, want %+v", v.name, dark, got, dis)
			}
		}
	}
}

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

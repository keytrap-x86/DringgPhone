package tokens

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestPhone2Contrast checks WCAG AA for every foreground and background pair
// that the composed call components of kit lot 2 draw, in both themes and in
// both high-contrast variants: 4.5:1 for text, 3:1 for glyphs and the shapes
// that carry a state or a focus. Run with -v for the ratios.
func TestPhone2Contrast(t *testing.T) {
	type pair struct {
		name   string
		fg, bg ui.Color
		min    float64
	}
	for _, tc := range []struct {
		name string
		p    *Palette
		dark bool
	}{{"light", &Light, false}, {"dark", &Dark, true}, {"light-hc", &LightContrast, false}, {"dark-hc", &DarkContrast, true}} {
		p := tc.p
		hover := p.Hover.Alpha(0.6).Over(p.Surface) // a row under the pointer
		pairs := []pair{
			// Text on the surface (cards, rows, banners, history and contact rows).
			{"text on surface", p.Text, p.Surface, 4.5},
			{"text-secondary on surface (address, caption)", p.TextSecondary, p.Surface, 4.5},
			{"text-muted on surface (shortcut hint, group heading)", p.TextMuted, p.Surface, 4.5},
			{"call-ringing label on surface (incoming)", p.CallRinging, p.Surface, 4.5},
			{"danger on surface (missed, error line)", p.Danger, p.Surface, 4.5},
			{"success on surface (secure)", p.Success, p.Surface, 4.5},
			{"warning on surface (not encrypted)", p.Warning, p.Surface, 4.5},
			{"accent on surface (new tag)", p.Accent, p.Surface, 4.5},
			// Rows and cards on a call tint.
			{"text on call-live tint", p.Text, p.CallLiveSoft, 4.5},
			{"text-secondary on call-live tint", p.TextSecondary, p.CallLiveSoft, 4.5},
			{"text on call-held tint", p.Text, p.CallHeldSoft, 4.5},
			{"text-secondary on call-held tint", p.TextSecondary, p.CallHeldSoft, 4.5},
			{"text on call-ringing tint", p.Text, p.CallRingingSoft, 4.5},
			{"text-secondary on call-ringing tint", p.TextSecondary, p.CallRingingSoft, 4.5},
			{"text on call-ended tint", p.Text, p.CallEndedSoft, 4.5},
			{"text-secondary on call-ended tint", p.TextSecondary, p.CallEndedSoft, 4.5},
			{"text on danger tint (failed call)", p.Text, p.DangerSoft, 4.5},
			{"text-secondary on danger tint", p.TextSecondary, p.DangerSoft, 4.5},
			{"danger on danger tint", p.Danger, p.DangerSoft, 4.5},
			{"call-ringing on its tint hovered", p.CallRinging, p.Hover.Alpha(0.6).Over(p.CallRingingSoft), 4.5},
			{"call-held on its tint hovered", p.CallHeld, p.Hover.Alpha(0.6).Over(p.CallHeldSoft), 4.5},
			{"call-live on its tint hovered", p.CallLive, p.Hover.Alpha(0.6).Over(p.CallLiveSoft), 4.5},
			{"text-secondary on call-live tint hovered (call bar)", p.TextSecondary, p.Hover.Alpha(0.6).Over(p.CallLiveSoft), 4.5},
			{"text-secondary on call-held tint hovered", p.TextSecondary, p.Hover.Alpha(0.6).Over(p.CallHeldSoft), 4.5},
			// Rows under the pointer or highlighted (suggestions, history, contacts).
			{"text on hover row", p.Text, p.Hover, 4.5},
			{"text-secondary on hover row", p.TextSecondary, p.Hover, 4.5},
			{"text-muted on hover row (Enter hint)", p.TextMuted, p.Hover, 4.5},
			{"text-secondary on hovered surface row", p.TextSecondary, hover, 4.5},
			{"danger on hovered surface row (missed)", p.Danger, hover, 4.5},
			{"text on accent-soft (selected row)", p.Text, p.AccentSoft, 4.5},
			{"text-secondary on accent-soft", p.TextSecondary, p.AccentSoft, 4.5},
			{"accent on accent-soft (toggled action, count pill)", p.Accent, p.AccentSoft, 4.5},
			{"danger on accent-soft (missed, selected)", p.Danger, p.AccentSoft, 4.5},
			// The suggestions panel.
			{"text on raised surface", p.Text, p.SurfaceRaised, 4.5},
			{"text-secondary on raised surface", p.TextSecondary, p.SurfaceRaised, 4.5},
			{"text-muted on raised surface (group heading)", p.TextMuted, p.SurfaceRaised, 4.5},
			{"on-success on success-solid (Call row icon)", p.OnSuccess, p.SuccessSolid, 4.5},
			// The dial field's hand-drawn placeholder, on the field's fill.
			{"text-muted placeholder on the field fill", p.TextMuted, p.Surface, 4.5},
			// Key caps.
			{"key cap text on key cap", p.TextSecondary, p.SurfaceMuted, 4.5},
			// Glyphs and shapes (3:1).
			{"presence available on surface", p.Success, p.Surface, 3},
			{"presence busy on surface", p.Danger, p.Surface, 3},
			{"presence away on surface", p.Warning, p.Surface, 3},
			{"presence offline on surface", p.TextMuted, p.Surface, 3},
			{"presence available on hover row", p.Success, p.Hover, 3},
			{"presence busy on hover row", p.Danger, p.Hover, 3},
			{"presence away on hover row", p.Warning, p.Hover, 3},
			{"presence offline on hover row", p.TextMuted, p.Hover, 3},
			{"presence away on accent-soft", p.Warning, p.AccentSoft, 3},
			{"accent bar (selection, highlight) on surface", p.Accent, p.Surface, 3},
			{"accent bar on hover row", p.Accent, p.Hover, 3},
			{"accent selection border on call tint", p.Accent, p.CallHeldSoft, 3},
			{"call-ringing ring on surface (pulse, still ring)", p.CallRinging, p.Surface, 3},
			{"call-ringing border on surface (incoming card)", p.CallRingingBorder, p.Surface, 3},
			{"call-ringing ring on the popup (surface)", p.CallRingingBorder, p.Surface, 3},
			{"danger-solid on surface (hang up glyph, decline)", p.DangerSolid, p.Surface, 3},
			{"success-solid on surface (answer, call back)", p.SuccessSolid, p.Surface, 3},
			{"call-live ring on its tint (state glyph)", p.CallLive, p.CallLiveSoft, 3},
			// The incoming surface's header band (label 16 px, glyph) and the banner's tint.
			{"call-ringing label on its tint (incoming band)", p.CallRinging, p.CallRingingSoft, 4.5},
			{"text-secondary account on the ringing band (popup)", p.TextSecondary, p.CallRingingSoft, 4.5},
			{"call-ringing halo on the ringing tint (banner avatar)", p.CallRinging, p.CallRingingSoft, 3},
		}
		if tc.dark {
			pairs = append(pairs, pair{"text-muted placeholder on the dark field fill", p.TextMuted, p.BorderStrong.Alpha(InputDarkFillAlpha).Over(p.Surface), 4.5})
		}
		for _, c := range pairs {
			got := contrast(c.fg, c.bg)
			t.Logf("%-9s %-62s %5.2f:1 (min %.1f)", tc.name, c.name, got, c.min)
			if got < c.min {
				t.Errorf("%s: %s: %.2f:1, want >= %.1f:1", tc.name, c.name, got, c.min)
			}
		}
	}
}

// TestPhone2Metrics pins the spec numbers of kit lot 2.
func TestPhone2Metrics(t *testing.T) {
	if IncomingBannerHeight != 80 || IncomingPopupWidth != 380 || IncomingPopupHeight != 148 {
		t.Errorf("incoming sizes %v %v %v", IncomingBannerHeight, IncomingPopupWidth, IncomingPopupHeight)
	}
	if CallBarHeight != 56 || CallCardAvatar != 72 || DialFieldHeight != 56 {
		t.Errorf("bar %v avatar %v dial field %v", CallBarHeight, CallCardAvatar, DialFieldHeight)
	}
	if SuggestionMaxRows != 6 || SuggestionRowHeight != 48 {
		t.Errorf("suggestions %v %v", SuggestionMaxRows, SuggestionRowHeight)
	}
	if MotionPulse.Milliseconds() != 1200 || IncomingGuard.Milliseconds() != 600 {
		t.Errorf("pulse %v guard %v", MotionPulse, IncomingGuard)
	}
	if !DialInput.Mono || !DialInput.Tabular || DialInput.Size != 28 || DialInputSans.Mono {
		t.Errorf("dial input styles %+v %+v", DialInput, DialInputSans)
	}
	if !CallTimer.Mono || !CallTimer.Tabular || CallTimer.Size != 20 || !CallTimerSmall.Tabular || !CallerNumber.Mono || !KeyCap.Mono {
		t.Error("mono styles")
	}
	if CallerName.Size != 20 || CallerNameRoomy.Size != 24 {
		t.Error("caller name sizes")
	}
	if CallActionHeight < 36 || CallActionHeightStacked < 36 || CallRowAction < 32 || RowAction < 32 {
		t.Error("touch targets below the minimum")
	}
	if ListPaneMin != 280 || ListPaneMax != 320 || ListPaneFraction <= 0 || ListPaneFraction >= 1 {
		t.Error("list pane widths")
	}
	if PulseScale <= 1 || PulseAlpha <= 0 || PulseAlpha > 1 {
		t.Error("pulse")
	}
}

// TestHighContrastCallStateBordersAreFullStrength: in both high-contrast
// palettes the outlines that tell a card or a row by its state, and the incoming
// card's border, are at least 3:1 against the surface (they are 1.2:1 to 2:1
// tints in the regular palettes) and against their own tint.
func TestHighContrastCallStateBordersAreFullStrength(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    *Palette
	}{{"light-hc", &LightContrast}, {"dark-hc", &DarkContrast}} {
		p := tc.p
		for _, b := range []struct {
			name         string
			border, tint ui.Color
		}{
			{"live", p.CallLiveBorder, p.CallLiveSoft},
			{"held", p.CallHeldBorder, p.CallHeldSoft},
			{"ringing (incoming card)", p.CallRingingBorder, p.CallRingingSoft},
			{"ended", p.CallEndedBorder, p.CallEndedSoft},
			{"success", p.SuccessBorder, p.SuccessSoft},
			{"warning", p.WarningBorder, p.WarningSoft},
			{"danger", p.DangerBorder, p.DangerSoft},
		} {
			if got := contrast(b.border, p.Surface); got < 3 {
				t.Errorf("%s: %s border on the surface: %.2f:1, want >= 3:1", tc.name, b.name, got)
			}
			if got := contrast(b.border, b.tint); got < 3 {
				t.Errorf("%s: %s border on its tint: %.2f:1, want >= 3:1", tc.name, b.name, got)
			}
		}
	}
	// The regular palettes keep their tints: only high contrast changes them.
	if Light.CallLiveBorder == LightContrast.CallLiveBorder {
		t.Error("the high-contrast live border is the regular tint")
	}
}

package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

// textScale returns the OS text scaling factor (e.g. Windows Accessibility ->
// Text size at 120% or 150%), clamped to [tokens.TextScaleMin, tokens.TextScaleMax].
// Unset or zero values default to 1.
func textScale(c *ui.Context) float32 {
	if c == nil {
		return 1
	}
	s := c.Preferences().TextScale
	if s <= 0 {
		return 1
	}
	return max(tokens.TextScaleMin, min(s, tokens.TextScaleMax))
}

// scaledStyle returns s with its font size scaled by the OS text scale factor.
// At 100% scale it returns s unchanged.
func scaledStyle(c *ui.Context, s tokens.TextStyle) tokens.TextStyle {
	if sc := textScale(c); sc != 1 {
		s.Size *= sc
	}
	return s
}

// Style applies a tokens.TextStyle to an element: family (Geist or Geist
// Mono), size, weight, line height and letter spacing. Color stays with the
// caller (TextColor) because it depends on the role, not on the style.
//
// Tabular numerals (A-33) are requested with the "tnum" OpenType feature.
func Style(e ui.Element, s tokens.TextStyle) ui.Element {
	e = e.Font(s.Family()).FontSize(s.Size).FontWeight(s.Weight)
	if s.LineHeight > 0 {
		e = e.LineHeight(s.LineHeight)
	}
	if ls := s.LetterSpacingDIP(); ls != 0 {
		e = e.LetterSpacing(ls)
	}
	if s.Tabular {
		e = e.FontFeatures("tnum")
	}
	return e
}

// styleFor applies s scaled by the context's OS text scale factor.
func styleFor(c *ui.Context, e ui.Element, s tokens.TextStyle) ui.Element {
	return Style(e, scaledStyle(c, s))
}

// Text is ui.Text with a style: kit.Text(c, "Cet ordinateur", tokens.PageTitle).
func Text(c *ui.Context, text string, s tokens.TextStyle) ui.Element {
	return styleFor(c, ui.Text(c, text), s)
}

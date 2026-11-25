package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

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

// Text is ui.Text with a style: kit.Text(c, "Cet ordinateur", tokens.PageTitle).
func Text(c *ui.Context, text string, s tokens.TextStyle) ui.Element {
	return Style(ui.Text(c, text), s)
}

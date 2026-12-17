package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/tokens"
)

// measureLine returns the width in DIPs of text drawn on one line in style s,
// as Text(...).SingleLine() lays it out (a test compares the two). It lets a
// component decide what fits (the title bar's wordmark, the status chip's
// text) while building, without waiting for the layout of the previous frame.
func measureLine(c *ui.Context, text string, s tokens.TextStyle) float32 {
	if text == "" {
		return 0
	}
	s = scaledStyle(c, s)
	sp := ui.Span{Text: text, Font: s.Family(), Size: s.Size, Weight: s.Weight, LetterSpacing: s.LetterSpacingDIP(), NoLetterSpacing: s.LetterSpacingDIP() == 0}
	if s.Tabular {
		sp.Features = "tnum"
	}
	w, _ := c.MeasureText(0, sp)
	return w
}

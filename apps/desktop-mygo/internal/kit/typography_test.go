package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

// A-33: a Tabular style gives every digit the same advance (the "tnum"
// feature), so a counter does not jitter; a plain style may not.
func TestTabularFiguresHaveEqualAdvance(t *testing.T) {
	width := func(style tokens.TextStyle, text string) float32 {
		var b ui.Rect
		kittest.New(t, func(c *ui.Context) {
			ui.Column(c).Fill().AlignItems(ui.Start).Children(func() {
				b = Text(c, text, style).Bounds()
			})
		}, kittest.Options{W: 300, H: 80})
		return b.W
	}
	tab := tokens.Body // a counter style: the body type with tabular figures
	tab.Tabular = true
	if a, b := width(tab, "1111"), width(tab, "0000"); a != b {
		t.Errorf("tabular widths differ: %v vs %v", a, b)
	}
	plain := tab
	plain.Tabular = false
	if a, b := width(plain, "1111"), width(plain, "0000"); a == b {
		t.Skipf("Geist digits are already tabular without tnum (%v): the flag cannot be observed", a)
	}
}

// The metric token that carries counters in this module is tabular.
func TestMetricStylesAreTabular(t *testing.T) {
	for name, s := range map[string]tokens.TextStyle{
		"CaptureMetricValue": tokens.CaptureMetricValue,
	} {
		if !s.Tabular {
			t.Errorf("%s is not tabular", name)
		}
	}
}

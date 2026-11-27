package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// B-92: list row: rule + 16 padding, a 20 DIP muted icon, a 10 DIP gap,
// name 14/500, mono 11 metadata, presence line with a 6 DIP dot and 11 DIP text.
func TestListRowAnatomySpec(t *testing.T) {
	if tokens.ListRowIconSize != 20 || tokens.ListRowGap != 10 || tokens.ListRowPaddingY != 16 || tokens.ListRowTextGap != 3 || tokens.ListRowActionsGap != 4 {
		t.Fatal("row tokens differ from ui-spec 5.3.1")
	}
	if s := tokens.ListRowName; s.Size != 14 || s.Weight != 500 {
		t.Errorf("name style %+v", s)
	}
	if s := tokens.ListRowMeta; s.Size != 11 || !s.Mono {
		t.Errorf("meta style %+v", s)
	}
	if tokens.ListRowPresenceText.Size != 11 || tokens.ListRowPresenceDot != 6 || tokens.ListRowPresenceTop != 2 {
		t.Errorf("presence tokens")
	}
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		env := theme.ForPalette(dark, false)
		var row, act ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			e := theme.Of(c)
			ui.Column(c).Fill().Padding(0, 24).Background(e.P.Surface).Children(func() {
				row = ListRow(c, ListRowProps{Icon: IconMonitor, Name: "MMMMM", Meta: "0123456789", Presence: PresenceOnline,
					PresenceLabel: "En ligne", Divider: true, Actions: func() {
						act = Button(c, ButtonProps{Label: "Se connecter", Variant: VariantOutline, Size: SizeSm}).Bounds()
					}}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 300, Dark: dark})
		// Icon: 20 DIP box at the left edge, muted ink, vertically centred in the content.
		ix0, iy0, ix1, iy1, ok := inkBoxAny(tt, ui.Rect{X: row.X, Y: row.Y + 2, W: 20, H: row.H - 4}, p.TextMuted)
		if !ok || ix1-ix0 > 20 || iy1-iy0 > 20 || ix1-ix0 < 12 {
			t.Errorf("dark=%v: icon ink %dx%d, want a muted glyph within 20x20", dark, ix1-ix0, iy1-iy0)
		}
		// Name: 14/500, 1 rule + 16 padding from the top, 20 + 10 from the left.
		nx, ny := textOrigin(t, tt, ui.Rect{X: row.X + 28, Y: row.Y + 2, W: 120, H: 24}, "MMMMM", tokens.ListRowName, p.Text, p.Surface, dark)
		if d := nx - row.X; !ovApprox(d, 30) {
			t.Errorf("dark=%v: name %v from the left, want 20 icon + 10 gap", dark, d)
		}
		if d := ny - row.Y; d < 17-1.5 || d > 17+1.5 {
			t.Errorf("dark=%v: name %v below the row top, want 1 rule + 16", dark, d)
		}
		// Meta: mono 11 muted, below the name, same left edge.
		_, _, _, _, mok := inkBoxAny(tt, ui.Rect{X: row.X + 30, Y: row.Y + 30, W: 120, H: 20}, p.TextMuted)
		if !mok {
			t.Errorf("dark=%v: no muted metadata line", dark)
		}
		// Presence: a 6x6 dot in the success colour, then 11 DIP text starting 6 DIPs later.
		succ := PresenceColor(env, PresenceOnline)
		var dx0, dy0, dx1, dy1 int
		found := false
		for y := int(row.Y) + 40; y < int(row.Y+row.H); y++ {
			x0, _, x1, _, ok := inkBoxAny(tt, ui.Rect{X: row.X + 28, Y: float32(y), W: 9, H: 1}, succ)
			if ok && !found {
				dx0, dy0, dx1, dy1, found = x0, y, x1, y, true
			} else if ok {
				dy1 = y
				dx0, dx1 = min(dx0, x0), max(dx1, x1)
			}
		}
		if !found || dx1-dx0+1 < 5 || dx1-dx0+1 > 7 || dy1-dy0+1 < 5 || dy1-dy0+1 > 7 {
			t.Errorf("dark=%v: presence dot %dx%d, want 6x6", dark, dx1-dx0+1, dy1-dy0+1)
		}
		if d := float32(dx0) - row.X; d < 29 || d > 31 {
			t.Errorf("dark=%v: dot %v from the left, want 30", dark, d)
		}
		// A-35: the presence dot is a circle: the corner of its bounding square is not the dot colour.
		if found && kittest.Near(kittest.Pixel(tt, float32(dx0)+0.5, float32(dy0)+0.5), succ, 12) {
			t.Errorf("dark=%v: the presence dot is square", dark)
		}
		// Actions: right-aligned, centred on the content, 32 high (sm).
		if g := row.X + row.W - (act.X + act.W); g != 0 || act.H != 32 {
			t.Errorf("dark=%v: action %+v in row %+v", dark, act, row)
		}
		// 1 DIP rule above, then 16 DIPs of padding below the content.
		if got := kittest.Pixel(tt, row.X+row.W/2, row.Y+0.5); !kittest.Near(got, p.Border, 3) {
			t.Errorf("dark=%v: row rule %+v", dark, got)
		}
		_ = iy0
	}
}

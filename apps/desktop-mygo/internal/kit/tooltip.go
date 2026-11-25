package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TooltipProps describes the tip of one control.
type TooltipProps struct {
	// Text is the tip, already translated. Empty shows nothing.
	Text string
	// Rects, when set, receives the tip's rectangle while it shows, so that
	// the viewer can cut it out of the native video surface. Each anchor gets
	// an entry of its own ("tooltip#n", or RectKey when set) that goes when
	// the tip hides and when the anchor leaves the view, so many tips can
	// share one collector.
	Rects   *OverlayRects
	RectKey string
}

// Tooltip gives anchor a tip, the port of the source's `title` attribute
// (ui-spec 8.12 leaves the look open; parity B-105 asks for tips on tab
// titles and icon buttons). Call it after building the anchor's children.
//
// Timing and placement are MyGo's TooltipBase rules, the same as a native
// title tip: it shows after the pointer rests 0.6 s on the anchor (theme
// TooltipDelay), at once for keyboard focus, hides on press, leave and
// Escape, shows above the anchor centered, or below where there is no room.
// The tip never takes the pointer. The anchor also gets the text as its
// accessible description, since assistive technology does not read tips.
//
// The look is the flat card of the app: muted surface, 1 DIP border,
// 4 DIP radius, 12 px text, the small viewer shadow.
func Tooltip(c *ui.Context, anchor ui.Element, p TooltipProps) {
	if p.Text == "" {
		return
	}
	env := theme.Of(c)
	anchor.Description(p.Text)
	var slot *tipSlot
	if p.Rects != nil {
		slot = *ui.Local(anchor, "kit-tooltip-rect", func() *tipSlot {
			id := p.RectKey
			if id == "" {
				id = p.Rects.newID("tooltip")
			}
			return &tipSlot{rects: p.Rects, id: id}
		})
	}
	shown := false
	tip := ui.TooltipBase(c, anchor, func(tip ui.Element) {
		shown = true
		sh := tokens.ShadowViewerSmall
		tip.Padding(tokens.TooltipPaddingY, tokens.TooltipPaddingX).MaxWidth(tokens.TooltipMaxWidth).
			Background(env.P.SurfaceMuted).Border(tokens.BorderWidth, env.P.Border).Radius(tokens.Radius).
			Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Resolve(env.P)).TextColor(env.P.Text)
		tip.Children(func() { Text(c, p.Text, tokens.TooltipText) })
	})
	if slot != nil {
		if shown {
			slot.rects.Set(slot.id, tip.Bounds())
		} else {
			slot.rects.Remove(slot.id)
		}
	}
}

// tipSlot is the anchor's entry in an OverlayRects. It is the anchor's
// Local value, so its Close removes the entry when the anchor leaves the view.
type tipSlot struct {
	rects *OverlayRects
	id    string
}

func (s *tipSlot) Close() error {
	s.rects.Remove(s.id)
	return nil
}

package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// disclosureTriangle is the closed marker of a <details> summary: a small
// filled triangle that turns down while the block is open.
var disclosureTriangle = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10" viewBox="0 0 10 10"><path d="M2 1.2 L8.6 5 L2 8.8 Z" fill="currentColor"/></svg>`))

// DisclosureProps describes a <details> block.
type DisclosureProps struct {
	// Key identifies the block when a view builds several.
	Key string
	// Probe optionally registers the summary button for native UI autopilot.
	Probe string
	// Label is the summary text, already translated; it names the button.
	Label string
	// Summary is an optional muted subtitle rendered under Label inside the summary button.
	Summary string
	// Open is owned by the caller; a click, Enter or Space on the summary flips it.
	Open *bool
	// Style and Color of the summary (marker included). The zero Style is
	// tokens.AdvancedSummary; the zero Color is the muted text color.
	Style tokens.TextStyle
	Color ui.Color
	// SummaryMarginTop and SummaryMarginBottom space the summary from its
	// neighbours (an "Advanced options" summary in a dialog).
	SummaryMarginTop, SummaryMarginBottom float32
	// Body builds the content below the summary while open.
	Body func()
}

// Disclosure is a <details> element: a summary button (marker and label, the
// 2 DIP accent outline on keyboard focus, aria-expanded) and, while Open, what
// Body builds under it.
func Disclosure(c *ui.Context, p DisclosureProps) ui.Element {
	env := theme.Of(c)
	style, color := p.Style, p.Color
	if style == (tokens.TextStyle{}) {
		style = tokens.AdvancedSummary
	}
	if color == (ui.Color{}) {
		color = env.P.TextMuted
	}
	open := p.Open != nil && *p.Open
	cc := c.Key("disclosure:" + p.Key)
	return ui.Column(cc).Children(func() {
		head := ui.ButtonBase(cc.Key("summary")).Label(p.Label).Expanded(open).AlignSelf(ui.Start).Row().AlignItems(ui.Center).
			MinWidth(tokens.MinTargetSize).MinHeight(tokens.MinTargetSize).
			Gap(tokens.DisclosureGap).Cursor(ui.CursorPointer).FocusRing(true).FocusRingColor(env.P.Focus).
			FocusRingOffset(tokens.OutlineOffsetSupport).Radius(tokens.Radius).Margin(p.SummaryMarginTop, 0, p.SummaryMarginBottom, 0)
		if p.Probe != "" {
			head = Probe(cc, p.Probe, head)
		}
		head.Children(func() {
			marker := ui.Icon(cc, disclosureTriangle).FontSize(tokens.DisclosureMarker).TextColor(color).Shrink(0)
			if open {
				marker.Rotate(90)
			}
			if p.Summary != "" {
				ui.Column(cc.Key("text")).AlignItems(ui.Start).Children(func() {
					Text(cc, p.Label, style).TextColor(color)
					Text(cc, p.Summary, tokens.FieldHelp).TextColor(env.P.TextMuted)
				})
			} else {
				Text(cc, p.Label, style).TextColor(color)
			}
		})
		if head.Clicked() && p.Open != nil {
			*p.Open = !*p.Open
		}
		if open && p.Body != nil {
			p.Body()
		}
	})
}

// DisclosureMarker draws the triangle of a <summary>: pointing right, turned
// down while open. Disclosure uses it; a summary that lays out its own button
// (a statistics panel) draws the same marker.
func DisclosureMarker(c *ui.Context, size float32, color ui.Color, open bool) ui.Element {
	marker := ui.Icon(c, disclosureTriangle).FontSize(size).TextColor(color).Shrink(0)
	if open {
		marker = marker.Rotate(90)
	}
	return marker
}

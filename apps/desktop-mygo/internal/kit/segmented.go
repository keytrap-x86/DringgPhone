package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SegmentedOption is one choice of a Segmented control.
type SegmentedOption struct {
	// Label is the visible text, already translated; it is also the accessible
	// name unless AccessLabel is set. At least one of Label and Icon is needed.
	Label string
	// AccessLabel names an icon-only option.
	AccessLabel string
	Icon        *ui.SVG
	Disabled    bool
}

// SegmentedSize is the height of a Segmented control.
type SegmentedSize uint8

const (
	SegmentedDefault SegmentedSize = iota // 32 high (pointer)
	SegmentedTouch                        // 40 high (compact layout)
)

// SegmentedProps describes one Segmented control (docs/ui-spec.md 4.1, 4.6, 8.2).
//
// Tabs does not cover it: Tabs is a tab list with a sliding underline that
// switches a panel; a segmented control is a radio group that picks one value
// ("Send tones" or "Dial a new call", UDP, TCP or TLS, System, Light or Dark).
// Roles, arrows and Tab behaviour differ, so it is its own widget over
// ui.SegmentedBase, as Tabs is over ui.TabsBase.
type SegmentedProps struct {
	// Options are the 2 to 4 choices (more work, but the spec keeps to 4;
	// above that use Select).
	Options []SegmentedOption
	// Selected is the application's index of the chosen option; the control
	// writes it when the user chooses another.
	Selected *int
	// AccessLabel names the group for screen readers (required).
	AccessLabel string
	Size        SegmentedSize
	// Fill makes the control as wide as its parent, the options sharing the
	// width; by default it is as wide as its labels.
	Fill bool
	Key  any
}

// SegmentedResult is what a Segmented control reports for one frame.
type SegmentedResult struct {
	// Changed is true in the frame the user chose another option.
	Changed bool
	// Rect is the control's rectangle.
	Rect ui.Rect
}

// SegmentedLook is the colors of one option in a state (pure; tested).
type SegmentedLook struct {
	Background, Foreground, Border ui.Color
}

// SegmentedOptionLook returns what an option draws. The chosen one is a raised
// pill over the track (tokens.SegmentedThumb: the surface in light, a lighter
// step than the track in dark, with a subtle border and the shadow of
// Segmented), its text at full strength; it never rests on colour alone (the
// pill, the border, the weight of the contrast and the radio state tell it).
// The accent outline is kept for keyboard focus, so selection and focus never
// look alike. A hovered option takes the hover fill.
func SegmentedOptionLook(env theme.Env, selected bool, s State) SegmentedLook {
	p := env.P
	l := SegmentedLook{Background: ui.Transparent, Foreground: p.TextSecondary, Border: ui.Transparent}
	switch {
	case selected:
		l.Background, l.Border = tokens.SegmentedThumb(p, env.Dark)
		l.Foreground = p.Text
	case s.Hovered && !s.Disabled:
		l.Background, l.Foreground = p.Hover, p.Text
	}
	return l
}

// Segmented builds a segmented control and reports what the user did. Build it
// every frame with the same Key.
func Segmented(c *ui.Context, p SegmentedProps) SegmentedResult {
	var res SegmentedResult
	n := len(p.Options)
	if p.Selected == nil || n == 0 {
		return res
	}
	key := p.Key
	if key == nil {
		key = "segmented"
	}
	cc := c.Key(key)
	env := theme.Of(cc)
	if *p.Selected < 0 || *p.Selected >= n {
		*p.Selected = 0
	}
	sel := *p.Selected
	height := tokens.SegmentedHeight
	if p.Size == SegmentedTouch {
		height = tokens.SegmentedHeightTouch
	}

	parts := ui.SegmentedBase(cc, p.Selected, n)
	track := parts.Track.Label(p.AccessLabel).AlignSelf(ui.Start).Height(height).Shrink(0).
		Padding(tokens.SegmentedPad).Gap(tokens.SegmentedGap).Radius(tokens.Radius).
		Background(env.P.SurfaceMuted).Border(tokens.BorderWidth, env.P.Border)
	if p.Fill {
		track = track.AlignSelf(ui.Stretch)
	}
	res.Rect = track.Bounds()
	track.Children(func() {
		for i, o := range p.Options {
			seg := parts.Segment(i).Disabled(o.Disabled).DimDisabled(false)
			st := stateOf(seg, o.Disabled)
			look := SegmentedOptionLook(env, i == sel, st)
			name := o.AccessLabel
			if name == "" {
				name = o.Label
			}
			seg = seg.Label(name).Radius(tokens.Radius-1).Padding(0, tokens.SegmentedPadX).Gap(tokens.SegmentedSegGap).
				AlignItems(ui.Center).Justify(ui.Center).Shrink(0).FocusRing(false).
				Border(tokens.BorderWidth, fade(seg, env, "border", look.Border)).
				Background(fade(seg, env, "bg", look.Background)).TextColor(fade(seg, env, "fg", look.Foreground))
			if p.Fill {
				seg = seg.Grow(1).Shrink(1)
			}
			if i == sel && !o.Disabled {
				seg = seg.Shadow(tokens.ShadowXS.X, tokens.ShadowXS.Y, tokens.ShadowXS.Blur, tokens.ShadowXS.Spread, tokens.ShadowXS.Resolve(env.P))
			}
			if o.Disabled {
				seg = seg.Opacity(tokens.DisabledOpacity)
			} else {
				seg = seg.Cursor(ui.CursorPointer)
			}
			if st.Focus {
				seg = supportOutline(seg, env, tokens.OutlineOffsetInset)
			}
			seg.Children(func() {
				if o.Icon != nil {
					ui.Icon(c, o.Icon).FontSize(tokens.SegmentedIcon).Shrink(0)
				}
				if o.Label != "" {
					Text(c, o.Label, tokens.SegmentedText).SingleLine().Shrink(0)
				}
			})
		}
	})
	res.Changed = track.Changed()
	return res
}

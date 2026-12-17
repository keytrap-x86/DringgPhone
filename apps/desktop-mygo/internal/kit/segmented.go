package kit

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SegmentedOption is one choice of a Segmented control.
type SegmentedOption struct {
	// Probe is an optional development automation name for this actual option.
	Probe string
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
	// Probe names the whole group; individual choices have their own option Probe names.
	Probe string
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
	// Wrap lets a label that does not fit take a second line, the track growing with it (the default keeps every label on one
	// line at the size's height, so a screen laid out for that height is never pushed). Without Wrap a label that does not fit
	// even with tight padding ends with an ellipsis and carries its full text as a tooltip.
	Wrap bool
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
	track := parts.Track.Label(p.AccessLabel).AlignSelf(ui.Start).Shrink(0).MaxWidthPercent(100).
		Padding(tokens.SegmentedPad).Gap(tokens.SegmentedGap).Radius(tokens.Radius).
		Background(env.P.SurfaceMuted).Border(tokens.BorderWidth, env.P.Border)
	scaled := textScale(c) > 1
	if p.Wrap || scaled {
		track = track.MinHeight(height)
	} else {
		track = track.Height(height)
	}
	if p.Fill {
		track = track.AlignSelf(ui.Stretch)
	}
	track = Probe(c, p.Probe, track)
	res.Rect = track.Bounds()
	plan := segmentedPlan(c, &p, res.Rect.W)
	track.Children(func() {
		for i, o := range p.Options {
			seg := parts.Segment(i).Disabled(o.Disabled).DimDisabled(false)
			seg = Probe(c, o.Probe, seg)
			st := stateOf(seg, o.Disabled)
			look := SegmentedOptionLook(env, i == sel, st)
			name := o.AccessLabel
			if name == "" {
				name = o.Label
			}
			padY := float32(0)
			if p.Wrap || scaled {
				padY = tokens.SegmentedWrapPadY
			}
			seg = seg.Label(name).Radius(tokens.Radius-1).Padding(padY, plan.padX).Gap(tokens.SegmentedSegGap).
				AlignItems(ui.Center).Justify(ui.Center).Shrink(plan.shrink).MinWidth(0).FocusRing(false).
				Border(tokens.BorderWidth, fade(seg, env, "border", look.Border)).
				Background(fade(seg, env, "bg", look.Background)).TextColor(fade(seg, env, "fg", look.Foreground))
			switch {
			case plan.widths != nil:
				// Grow keeps the options filling the track in the frame after the pane grew (the widths come from the previous frame)
				seg = seg.Grow(1).Basis(plan.widths[i])
			case p.Fill:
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
					t := Text(c, o.Label, tokens.SegmentedText).Shrink(plan.shrink).MinWidth(0)
					if p.Wrap {
						t = t.MaxLines(tokens.SegmentedWrapLines).TextAlign(ui.Center)
					} else {
						t = t.SingleLine()
						// a label that ends with an ellipsis (decided from the previous frame's width of the text, or by the plan)
						// carries its full text as a tooltip, with or without Fill
						if plan.cut || t.Bounds().W+0.5 < measureLine(c, o.Label, tokens.SegmentedText) {
							t = t.Tooltip(o.Label)
						}
					}
				}
			})
		}
	})
	res.Changed = track.Changed()
	return res
}

// segmentedWordSlack is the room a wrapping option keeps beyond the width of its longest word, so that rounding never breaks it.
const segmentedWordSlack float32 = 2

// segPlan is how the options of a Segmented control share the room: the horizontal padding of an option, an explicit width for
// each (nil: the flex layout of the default, equal shares for Fill, content widths otherwise) and the shrink factor of options
// and labels (0 while every label fits).
type segPlan struct {
	padX   float32
	widths []float32
	shrink float32
	// cut: the labels certainly do not fit on one line (a single-line label ends with an ellipsis and a tooltip).
	cut bool
}

// segmentedPlan decides, from the width the track had in the previous frame (trackW, 0 while unknown), how the options share
// it so that labels are not clipped. Stages, in order, taking the first that fits:
//  1. the default: equal shares (Fill) or content widths, tokens.SegmentedPadX, all labels fit: nothing changes;
//  2. Fill with equal shares too small for the longest label: each option gets the width its own label needs, the room that is
//     left shared equally (a long « Transfert supervisé » no longer loses its end to an equal split);
//  3. the same with tight padding (tokens.SegmentedPadXTight);
//  4. nothing fits on one line: tight padding, options and labels shrink, a label wraps to two lines (Wrap) or ends with an
//     ellipsis and a tooltip.
func segmentedPlan(c *ui.Context, p *SegmentedProps, trackW float32) segPlan {
	plan := segPlan{padX: tokens.SegmentedPadX}
	n := len(p.Options)
	if !p.Fill {
		plan.shrink = 1 // content widths, shrinking together only if the pane is narrower than the labels
		return plan
	}
	if trackW <= 0 || n == 0 {
		return plan
	}
	inner := max(float32(0), trackW-2*(tokens.SegmentedPad+tokens.BorderWidth)-float32(n-1)*tokens.SegmentedGap)
	labelW := make([]float32, n)
	baseW := make([]float32, n)
	for i, o := range p.Options {
		lw := measureLine(c, o.Label, tokens.SegmentedText)
		labelW[i] = lw
		bw := 2*tokens.BorderWidth + lw // the option has a 1 DIP border (transparent unless chosen)
		if o.Icon != nil {
			bw += tokens.SegmentedIcon
			if o.Label != "" {
				bw += tokens.SegmentedSegGap
			}
		}
		baseW[i] = bw
	}
	need := func(padX float32) []float32 {
		w := make([]float32, n)
		for i := range w {
			w[i] = baseW[i] + 2*padX
		}
		return w
	}
	sum := func(w []float32) (t, longest float32) {
		for _, v := range w {
			t += v
			longest = max(longest, v)
		}
		return
	}
	natural := need(tokens.SegmentedPadX)
	natTotal, natLongest := sum(natural)
	if natLongest <= inner/float32(n) {
		return plan // 1
	}
	if natTotal <= inner {
		extra := (inner - natTotal) / float32(n)
		for i := range natural {
			natural[i] += extra
		}
		plan.padX, plan.widths, plan.shrink = tokens.SegmentedPadX, natural, 1
		return plan // 2
	}
	w := need(tokens.SegmentedPadXTight)
	tightTotal, _ := sum(w)
	if tightTotal <= inner {
		extra := (inner - tightTotal) / float32(n)
		for i := range w {
			w[i] += extra
		}
		// shrink stays on: the widths come from the previous frame's track, so after a resize the flex layout corrects them at once
		plan.padX, plan.widths, plan.shrink = tokens.SegmentedPadXTight, w, 1
		return plan // 3
	}
	// 4: shares of what there is, labels shrink. A wrapping label first gets the width of its longest word (never broken in the
	// middle of a word), then the rest is shared by what each still needs; without Wrap the shares are proportional.
	if p.Wrap {
		minW := make([]float32, n)
		var sumMin, sumGap float32
		for i, o := range p.Options {
			var word float32
			for _, f := range strings.Fields(o.Label) {
				word = max(word, measureLine(c, f, tokens.SegmentedText))
			}
			minW[i] = min(w[i], w[i]-labelW[i]+word+segmentedWordSlack)
			sumMin += minW[i]
			sumGap += w[i] - minW[i]
		}
		if sumMin <= inner && sumGap > 0 {
			k := min(1, (inner-sumMin)/sumGap)
			for i := range w {
				w[i] = minW[i] + (w[i]-minW[i])*k
			}
			plan.padX, plan.widths, plan.shrink, plan.cut = tokens.SegmentedPadXTight, w, 1, true
			return plan
		}
	}
	if tightTotal > 0 {
		for i := range w {
			w[i] = w[i] * inner / tightTotal
		}
	}
	plan.padX, plan.widths, plan.shrink, plan.cut = tokens.SegmentedPadXTight, w, 1, true
	return plan
}

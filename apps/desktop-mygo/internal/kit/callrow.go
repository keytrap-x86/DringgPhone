package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// RowActionKind is the look of a quick action of a call row.
type RowActionKind uint8

const (
	// RowActionNeutral is the outline look (Switch, Hold).
	RowActionNeutral RowActionKind = iota
	// RowActionDanger is the danger solid look (Hang up, Decline).
	RowActionDanger
	// RowActionSuccess is the success solid look (Answer).
	RowActionSuccess
)

// RowAction is one quick action of a call row. With a Label it is a small text
// button, without one a 32 square icon button named by AccessLabel (and its
// tooltip). At narrow widths a labelled action also shows as an icon.
type RowAction struct {
	Label, AccessLabel string
	Icon               *ui.SVG
	Kind               RowActionKind
	Disabled           bool
	// Reason says why it is disabled (tooltip and description).
	Reason string
}

// CallRowProps describes one secondary call of the list (docs/ui-spec.md 4.4).
type CallRowProps struct {
	Name string
	// AccessLabel names the row ("Bob Durand, On hold"); empty uses Name.
	AccessLabel string
	Status      CallStatus
	// Duration is the formatted time, DurationLabel its accessible name.
	Duration, DurationLabel string
	// Selected marks the call the card shows.
	Selected bool
	// Primary and Secondary are the quick actions (zero Icon and Label: absent).
	Primary, Secondary RowAction
	// Overflow, when set, builds the overflow menu (Transfer...); OverflowOpen is
	// the caller's open flag, OverflowLabel the trigger's name ("More actions").
	Overflow      func(m *MenuBuilder)
	OverflowOpen  *bool
	OverflowLabel string
	// Notice is the transfer progress line, drawn under the state.
	Notice *CallNotice
	// Width is the width of the list; below tokens.CallRowWideWidth the row has
	// two lines. Zero uses the window width.
	Width float32
	Key   any
}

// CallRowResult is what a row reports for one frame.
type CallRowResult struct {
	// Select: the row itself was pressed (click, Enter, Space).
	Select bool
	// Primary and Secondary: the quick actions were pressed.
	Primary, Secondary bool
	Rect               ui.Rect
}

// CallRowCompact reports whether a row of width w uses the two-line layout; below
// tokens.CallRowStackedWidth the actions take a third line of their own.
func CallRowCompact(w float32) bool { return w < tokens.CallRowWideWidth }

// CallRowLook returns the fill and border of a row: the tint of its state, a
// hover fill, an accent border when selected. Pure.
func CallRowLook(env theme.Env, tone CallTone, selected, hovered bool) (bg, border ui.Color) {
	t := CallToneColors(env, tone)
	bg, border = t.Soft, t.Border
	if tone == ToneNone || tone == ToneLive {
		// A live row stays quiet: surface with the live border, so that a held
		// or ringing row is the one that catches the eye.
		bg = env.P.Surface
		if tone == ToneNone {
			border = env.P.Border
		}
	}
	if hovered {
		bg = env.P.Hover.Alpha(tokens.HoverRowAlpha).Over(bg)
	}
	if selected {
		border = env.P.Accent
	}
	return bg, border
}

func (a RowAction) present() bool { return a.Icon != nil || a.Label != "" }

func (a RowAction) name() string {
	if a.AccessLabel != "" {
		return a.AccessLabel
	}
	return a.Label
}

// rowActionButton draws a quick action and reports whether it was pressed.
func rowActionButton(c *ui.Context, a RowAction, key string, iconOnly bool) bool {
	v := VariantOutline
	switch a.Kind {
	case RowActionDanger:
		v = VariantDanger
	case RowActionSuccess:
		v = VariantSuccess
	}
	p := ButtonProps{Key: key, AccessLabel: a.name(), Variant: v, Icon: a.Icon, Disabled: a.Disabled}
	if iconOnly || a.Label == "" {
		p.Size = SizeIconSm
	} else {
		p.Size, p.Label = SizeSm, a.Label
	}
	b := Button(c, p)
	tip := a.name()
	if a.Disabled && a.Reason != "" {
		tip = a.Reason
	}
	if iconOnly || a.Label == "" || (a.Disabled && a.Reason != "") {
		Tooltip(c, b, TooltipProps{Text: tip})
	}
	return b.Clicked() && !a.Disabled
}

// CallRow draws one secondary call. The row is a button that selects the call;
// its quick actions and overflow menu are buttons of their own inside it. It is
// rebuilt every frame while the duration ticks: no formatting, no joins.
func CallRow(c *ui.Context, p CallRowProps) CallRowResult {
	var res CallRowResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w := p.Width
	if w == 0 {
		ww, _ := cc.Size()
		w = ww
	}
	compact := CallRowCompact(w)
	// The row is a plain container; the select button is its first child, so Tab
	// reaches it before the quick actions (a button cannot hold other buttons: the
	// actions are its siblings). Wide: [select (avatar, name, state, time)] [actions].
	// Compact: the select button holds both lines and the actions float over the
	// right end of the second, which is kept free for them.
	stacked := w < tokens.CallRowStackedWidth
	e := ui.Row(cc)
	if stacked {
		e = ui.Column(cc)
	}
	bg, border := CallRowLook(env, p.Status.Tone, p.Selected, e.Hovered() || e.FocusWithin())
	e = e.AlignSelf(ui.Stretch).Shrink(0).Radius(tokens.Radius).Gap(tokens.CallGapTight).TextColor(env.P.Text).
		Background(fade(e, env, "bg", bg)).Border(tokens.BorderWidth, fade(e, env, "border", border))
	if stacked {
		e = e.AlignItems(ui.Stretch)
	} else {
		e = e.AlignItems(ui.Center).Gap(tokens.CallRowGap)
	}
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	res.Rect = e.Bounds()
	var main ui.Element
	e.Children(func() {
		main = ui.ButtonBase(c.Key("select"))
		st := stateOf(main, false)
		main = main.Label(name).Description(p.DurationLabel).AccessSelected(p.Selected).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).
			Radius(tokens.Radius).FocusRing(false).Cursor(ui.CursorPointer)
		switch {
		case stacked:
			main = main.Column().AlignItems(ui.Stretch).Justify(ui.Center).Padding(tokens.CallRowPadY, tokens.CallRowPadX, 0, tokens.CallRowPadX).Gap(tokens.CallGapTight)
		case compact:
			main = main.Column().AlignItems(ui.Stretch).Justify(ui.Center).MinHeight(tokens.CallRowHeightCompact).
				Padding(tokens.CallRowPadY, tokens.CallRowPadX).Gap(tokens.CallGapTight)
		default:
			main = main.AlignItems(ui.Center).Gap(tokens.CallRowGap).MinHeight(tokens.CallRowHeightWide).
				Padding(tokens.CallRowPadY, 0, tokens.CallRowPadY, tokens.CallRowPadX)
		}
		if st.Focus {
			main = supportOutline(main, env, tokens.OutlineOffsetInset)
		}
		main.Children(func() {
			if p.Selected {
				ui.Box(c.Key("bar")).Absolute().Left(0).Top(tokens.SelectionBarInset).Bottom(tokens.SelectionBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
					Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
			}
			if compact {
				callRowCompactBody(c, env, &p, stacked)
			} else {
				callRowWideBody(c, env, &p)
			}
		})
		switch {
		case stacked:
			ui.Row(c.Key("actions")).Justify(ui.End).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Padding(0, tokens.CallRowPadX, tokens.CallRowPadY, tokens.CallRowPadX).Children(func() {
				rowActions(c, env, &p, &res, true)
			})
		case compact:
			// Absolute: after the select button in Tab order, above it for the pointer.
			ui.Row(c.Key("actions")).Absolute().Right(tokens.CallRowPadX).Bottom(tokens.CallRowPadY).AlignItems(ui.Center).Gap(tokens.CallGapSmall).ZIndex(1).Children(func() {
				rowActions(c, env, &p, &res, true)
			})
		default:
			ui.Row(c.Key("actions")).Shrink(0).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Padding(0, tokens.CallRowPadX, 0, 0).Children(func() {
				rowActions(c, env, &p, &res, false)
			})
		}
	})
	if main.Clicked() {
		res.Select = true
	}
	return res
}

// rowActionsWidth is the width the compact row keeps free at the end of its
// second line for the floating actions.
func rowActionsWidth(p *CallRowProps) float32 {
	n := 0
	if p.Primary.present() {
		n++
	}
	if p.Secondary.present() {
		n++
	}
	if p.Overflow != nil && p.OverflowOpen != nil {
		n++
	}
	if n == 0 {
		return 0
	}
	return float32(n)*tokens.CallRowAction + float32(n-1)*tokens.CallGapSmall + tokens.CallRowGap
}

func rowDuration(c *ui.Context, env theme.Env, p *CallRowProps) {
	if p.Duration == "" {
		return
	}
	Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).TextColor(env.P.Text)
}

func rowActions(c *ui.Context, env theme.Env, p *CallRowProps, res *CallRowResult, iconOnly bool) {
	if p.Primary.present() && rowActionButton(c, p.Primary, "a1", iconOnly) {
		res.Primary = true
	}
	if p.Secondary.present() && rowActionButton(c, p.Secondary, "a2", iconOnly) {
		res.Secondary = true
	}
	if p.Overflow != nil && p.OverflowOpen != nil {
		Menu(c, MenuProps{Key: "more", Open: p.OverflowOpen, Label: p.OverflowLabel, Trigger: func(t ui.Element) {
			look := ButtonLook(env, VariantGhost, stateOf(t, false))
			t.Size(tokens.CallRowAction, tokens.CallRowAction).Shrink(0).Radius(tokens.Radius).Center().
				Background(fade(t, env, "bg", look.Background)).TextColor(fade(t, env, "fg", look.Foreground)).Border(tokens.BorderWidth, env.P.Border)
			t.Children(func() { ui.Icon(c, IconEllipsis).FontSize(tokens.ActionIconSize).Shrink(0) })
		}}, p.Overflow)
	}
}

func callRowWideBody(c *ui.Context, env theme.Env, p *CallRowProps) {
	Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.CallRowAvatar})
	ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
		Text(c, p.Name, tokens.CallRowName).SingleLine()
		statusLine(c, env, p.Status, tokens.CallRowState, "status")
		if n := p.Notice; n != nil {
			Text(c, n.Text, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine()
		}
	})
	rowDuration(c, env, p)
}

func callRowCompactBody(c *ui.Context, env theme.Env, p *CallRowProps, stacked bool) {
	ui.Row(c.Key("l1")).AlignItems(ui.Center).Gap(tokens.CallRowGap).Children(func() {
		Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.AvatarSmall})
		Text(c, p.Name, tokens.CallRowName).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		rowDuration(c, env, p)
	})
	free := rowActionsWidth(p) // the end of the line stays free for the floating actions
	if stacked {
		free = 0 // the actions have their own line
	}
	ui.Column(c.Key("st")).MinWidth(0).Padding(0, free, 0, tokens.AvatarSmall+tokens.CallRowGap).Children(func() {
		statusLine(c, env, p.Status, tokens.CallRowState, "status")
		if n := p.Notice; n != nil {
			Text(c, n.Text, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine()
		}
	})
}

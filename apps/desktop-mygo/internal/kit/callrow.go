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
	// Handle binds this action's quick button, or the overflow trigger when the
	// action is a menu item, so its caller can restore the actual opener.
	Handle             *ui.Handle
	Label, AccessLabel string
	Icon               *ui.SVG
	Kind               RowActionKind
	Disabled           bool
	// Reason says why it is disabled (tooltip and description).
	Reason string
	// Prominent marks the action to emphasise (present.CallRowPresentation.
	// Prominent): it is drawn first of the inline ones.
	Prominent bool
	// Control says what the action does to the call: ControlAnswer,
	// ControlDecline or ControlHangUp make it a protected call control (key
	// only on a fresh press, 600 ms after it gained the focus, one report per
	// CallID: callguard.go); the others, ControlNone included, only ignore key
	// auto-repeat. An action left at ControlNone with Kind RowActionSuccess is
	// treated as Answer, and one with Kind RowActionDanger as Decline on a
	// ringing row and as Hang up on any other, so that a forgotten flag never
	// leaves an answer, decline or hang up unprotected.
	Control ControlKind
}

// control is the effective kind of the action on a row of the given status tone.
func (a RowAction) control(tone CallTone) ControlKind {
	if a.Control != ControlNone {
		return a.Control
	}
	switch a.Kind {
	case RowActionSuccess:
		return ControlAnswer
	case RowActionDanger:
		if tone == ToneRinging {
			return ControlDecline
		}
		return ControlHangUp
	}
	return ControlNone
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
	// CallID identifies the call the row shows (the application passes the
	// call's id, never the row's position). It must be comparable. The guard of
	// the row's call controls and their one-report latch are kept per CallID
	// and start over when it changes, so a row that comes to show another call
	// (a list reordered, a call replaced under the same Key) never carries an
	// armed Answer, Decline or Hang up over to it. Give the list rows a Key that
	// is the call id as well. nil is one call.
	CallID any
	// Rearm re-arms the latch of the row's call controls after an attempt that
	// failed (a hang up the core refused): the application raises this counter
	// (monotonically) and the controls report once more. The guard clock is not
	// touched.
	Rearm uint64

	// Latch is the screen's shared report latch (see CallLatch): set it when this control can be swapped for, or shown beside,
	// another one of the same call. Nil keeps the control's own.
	Latch *CallLatch // Actions are the call's actions in display order (present.CallRowPresentation.
	// Actions): the first two, the Prominent one first, are quick buttons on the
	// row; the others go to the overflow menu (named like the buttons, in order),
	// before the entries of Overflow. An action with neither Icon nor Label is
	// absent.
	Actions []RowAction
	// Primary and Secondary are the legacy form of Actions (used only when
	// Actions is empty).
	Primary, Secondary RowAction
	// OnSpeaker marks the call that has the speaker and the microphone: a
	// speaker glyph named OnSpeakerLabel ("On speaker"), distinct from Selected
	// (the call the card shows).
	OnSpeaker      bool
	OnSpeakerLabel string
	// RecordingLabel is the short recording badge (e.g. "REC") shown when recording is active.
	RecordingLabel string
	// Overflow, when set, adds entries to the overflow menu (Transfer...);
	// OverflowOpen is the caller's open flag (required for a menu), OverflowLabel
	// the trigger's name ("More actions").
	Overflow      func(m *MenuBuilder)
	OverflowOpen  *bool
	OverflowLabel string
	// Notice is the transfer progress line, drawn under the row in every layout
	// with its tone, glyph, alert role and its dismiss button.
	Notice *CallNotice
	// Width is the width of the list; below tokens.CallRowWideWidth the row has
	// two lines. Zero uses the row's own width of the previous frame.
	Width float32
	// List draws the row as the row of a RowList: the list chooses it, so there
	// is no select button here, and the quick actions are tab stops only while
	// the row is the current one.
	List *RowListRow
	Key  any
}

// CallRowResult is what a row reports for one frame.
type CallRowResult struct {
	// Select: the row itself was pressed (click, Enter, Space).
	Select bool
	// Action is the index in Actions of the action pressed (a quick button or
	// an overflow entry), ActionPressed whether one was. Primary and Secondary
	// report the first two of Actions (or the legacy fields).
	Action             int
	ActionPressed      bool
	Primary, Secondary bool
	// DismissNotice: the dismiss button of the notice was pressed.
	DismissNotice bool
	// Guarded: a key press on a call control of the row (Answer, Decline, Hang
	// up) was dropped by the guard in this frame (the app may flash a hint).
	Guarded bool
	Rect    ui.Rect
}

// CallRowCompact reports whether a row of width w uses the two-line layout; below
// tokens.CallRowStackedWidth the actions take a third line of their own.
func CallRowCompact(w float32) bool { return w < tokens.CallRowWideWidth }

// CallRowLook returns the fill and border of a row: the tint of its state and a
// hover fill. Selection does not touch them: it is the 3 DIP leading bar alone,
// so that a selected live row is never louder than a ringing one. Pure.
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
	return bg, border
}

func (a RowAction) present() bool { return a.Icon != nil || a.Label != "" }

func (a RowAction) name() string {
	if a.AccessLabel != "" {
		return a.AccessLabel
	}
	return a.Label
}

// rowActionButton draws a quick action and reports whether it was pressed
// (see RowAction.Control and callGuard for what counts).
func rowActionButton(c *ui.Context, g *callGuard, tone CallTone, a RowAction, key int, iconOnly, tab bool, guarded *bool) bool {
	v := VariantOutline
	switch a.Kind {
	case RowActionDanger:
		v = VariantDanger
	case RowActionSuccess:
		v = VariantSuccess
	}
	p := ButtonProps{Key: key, AccessLabel: a.name(), Variant: v, Icon: a.Icon, Disabled: a.Disabled, StrongFocus: true}
	if iconOnly || a.Label == "" {
		p.Size = SizeIconSm
	} else {
		p.Size, p.Label = SizeSm, a.Label
	}
	b := Button(c, p).TabStop(tab).Bind(a.Handle)
	tip := a.name()
	if a.Disabled && a.Reason != "" {
		tip = a.Reason
	}
	if iconOnly || a.Label == "" || (a.Disabled && a.Reason != "") {
		Tooltip(c, b, TooltipProps{Text: tip})
	}
	return g.press(c, b, a.control(tone), a.Disabled, guarded, nil)
}

// rowPlan is how the actions of a row are split: the (up to two) quick buttons
// and the overflow entries, as indexes into the actions slice.
type rowPlan struct {
	acts     []RowAction
	quick    [2]int
	nQuick   int
	overflow []int
}

// planRow splits the actions: the Prominent one first, then the next in order,
// two quick buttons at most; everything else is an overflow entry.
func planRow(p *CallRowProps, buf *[2]RowAction) rowPlan {
	pl := rowPlan{acts: p.Actions}
	if len(pl.acts) == 0 {
		n := 0
		for _, a := range [2]RowAction{p.Primary, p.Secondary} {
			if a.present() {
				buf[n] = a
				n++
			}
		}
		pl.acts = buf[:n]
	}
	prom := -1
	for i, a := range pl.acts {
		if a.present() && a.Prominent {
			prom = i
			break
		}
	}
	if prom >= 0 {
		pl.quick[0], pl.nQuick = prom, 1
	}
	for i, a := range pl.acts {
		if !a.present() || i == prom {
			continue
		}
		if pl.nQuick < 2 {
			pl.quick[pl.nQuick] = i
			pl.nQuick++
		} else {
			pl.overflow = append(pl.overflow, i)
		}
	}
	return pl
}

func (pl *rowPlan) hasMenu(p *CallRowProps) bool {
	return p.OverflowOpen != nil && (len(pl.overflow) > 0 || p.Overflow != nil)
}

// paneWidth: see callcommon.go. CallRow lays out for the width it is given.
//
// CallRow draws one secondary call. The row is a button that selects the call;
// its quick actions and overflow menu are buttons of their own beside it, and
// the notice, with its dismiss button, a line under all of them. It is rebuilt
// every frame while the duration ticks: no formatting, no joins.
func CallRow(c *ui.Context, p CallRowProps) CallRowResult {
	var res CallRowResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	box := ui.Column(cc)
	g, _ := guardOfL(box, p.CallID, p.Rearm, p.Latch)
	w := paneWidth(cc, box, p.Width)
	compact := CallRowCompact(w)
	var buf [2]RowAction
	pl := planRow(&p, &buf)
	// One button fits beside the state text at any width; only two or more need a line of their own.
	stacked := w < tokens.CallRowStackedWidth && rowButtons(&p, &pl) > 1
	hovered := false
	if p.List != nil {
		hovered = p.List.Hovered // asking the element would take the press from the list
	} else {
		hovered = box.Hovered() || box.FocusWithin()
	}
	bg, border := CallRowLook(env, p.Status.Tone, p.Selected || (p.List != nil && p.List.Current), hovered)
	box = box.AlignSelf(ui.Stretch).Shrink(0).Radius(tokens.Radius).TextColor(env.P.Text).AlignItems(ui.Stretch).
		Background(fade(box, env, "bg", bg)).Border(tokens.BorderWidth, fade(box, env, "border", border))
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	rowH, rowHCompact := tokens.CallRowHeightWide, tokens.CallRowHeightCompact
	padY, padX, rowGap := tokens.CallRowPadY, tokens.CallRowPadX, tokens.CallRowGap
	if env.Compact {
		rowH, rowHCompact = tokens.CompactCallRowHeightWide, tokens.CompactCallRowHeightCompact
		padY, padX, rowGap = tokens.CompactCallRowPadY, tokens.CompactCallRowPadX, tokens.CompactCallRowGap
	}
	res.Rect = box.Bounds()
	var main ui.Element
	box.Children(func() {
		// The row is a plain container; the select button is its first child, so Tab
		// reaches it before the quick actions (a button cannot hold other buttons: the
		// actions are its siblings). Wide: [select (avatar, name, state, time)] [actions].
		// Compact: the select button holds both lines and the actions float over the
		// right end of the second, which is kept free for them.
		var top ui.Element
		if stacked {
			top = ui.Column(c.Key("top")).AlignItems(ui.Stretch)
		} else {
			top = ui.Row(c.Key("top")).AlignItems(ui.Center).Gap(rowGap)
		}
		top.AlignSelf(ui.Stretch).Children(func() {
			if p.List != nil {
				main = ui.Row(c.Key("select"))
			} else {
				main = ui.ButtonBase(c.Key("select"))
			}
			st := State{}
			if p.List == nil {
				st = stateOf(main, false)
			}
			desc := p.DurationLabel
			if p.OnSpeaker && p.OnSpeakerLabel != "" {
				// A button's content is not read separately: the speaker cue goes in its description.
				desc = p.OnSpeakerLabel
				if p.DurationLabel != "" {
					desc = p.OnSpeakerLabel + ", " + p.DurationLabel
				}
			}
			main = main.Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).Radius(tokens.Radius)
			if p.List == nil {
				main = main.Label(name).Description(desc).AccessSelected(p.Selected).FocusRing(false).Cursor(ui.CursorPointer)
			}
			switch {
			case stacked:
				main = main.Column().AlignItems(ui.Stretch).Justify(ui.Center).Padding(padY, padX, 0, padX).Gap(tokens.CallGapTight)
			case compact:
				justify := ui.Center
				if env.Compact {
					justify = ui.Start
				}
				main = main.Column().AlignItems(ui.Stretch).Justify(justify).MinHeight(rowHCompact).
					Padding(padY, padX).Gap(tokens.CallGapTight)
			default:
				main = main.AlignItems(ui.Center).Gap(rowGap).MinHeight(rowH).
					Padding(padY, 0, padY, padX)
			}
			if st.Focus {
				main = supportOutline(main, env, tokens.OutlineOffsetInset)
			}
			main.Children(func() {
				if p.List != nil {
					rowListDecor(c, env, p.List)
				} else if p.Selected {
					ui.Box(c.Key("bar")).Absolute().Left(0).Top(tokens.SelectionBarInset).Bottom(tokens.SelectionBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
						Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
				}
				if compact {
					callRowCompactBody(c, env, &p, &pl, stacked)
				} else {
					callRowWideBody(c, env, &p)
				}
			})
			switch {
			case stacked:
				ui.Row(c.Key("actions")).Justify(ui.End).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Padding(0, padX, padY, padX).Children(func() {
					rowActions(c, env, &p, &pl, g, &res, true)
				})
			case compact:
				// Absolute: after the select button in Tab order, above it for the pointer.
				ui.Row(c.Key("actions")).Absolute().Right(padX).Bottom(padY).AlignItems(ui.Center).Gap(tokens.CallGapSmall).ZIndex(1).Children(func() {
					rowActions(c, env, &p, &pl, g, &res, true)
				})
			default:
				ui.Row(c.Key("actions")).Shrink(0).AlignItems(ui.Center).Gap(tokens.CallGapSmall).Padding(0, padX, 0, 0).Children(func() {
					rowActions(c, env, &p, &pl, g, &res, false)
				})
			}
		})
		if n := p.Notice; n != nil {
			// Under the row, outside the select button (it holds a button of its own).
			ui.Column(c.Key("notice-wrap")).Padding(0, padX, padY, padX).Children(func() {
				if noticeLine(c, env, n) {
					res.DismissNotice = true
				}
			})
		}
	})
	if p.List == nil && main.Clicked() {
		res.Select = true
	}
	return res
}

// rowButtons counts the buttons at the end of the row: the quick actions and the overflow menu.
func rowButtons(p *CallRowProps, pl *rowPlan) int {
	n := pl.nQuick
	if pl.hasMenu(p) {
		n++
	}
	return n
}

// rowActionsWidth is the width the compact row keeps free at the end of its
// second line for the floating actions.
func rowActionsWidth(p *CallRowProps, pl *rowPlan) float32 {
	n := rowButtons(p, pl)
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

// rowName is the name and, for the call that has the speaker, the speaker glyph.
func rowName(c *ui.Context, env theme.Env, p *CallRowProps, grow bool) {
	n := ui.Row(c.Key("name")).AlignItems(ui.Center).Gap(tokens.CallGapMid).MinWidth(0).Shrink(1)
	if grow {
		n = n.Grow(1)
	}
	n.Children(func() {
		Text(c, p.Name, tokens.CallRowName).SingleLine().Shrink(1).MinWidth(0)
		if p.OnSpeaker {
			spk := ui.Icon(c, IconVolume2).FontSize(tokens.StateIconSize).Shrink(0).TextColor(env.P.Accent).Label(p.OnSpeakerLabel)
			if p.OnSpeakerLabel != "" {
				Tooltip(c, spk, TooltipProps{Text: p.OnSpeakerLabel})
			}
		}
		if p.RecordingLabel != "" {
			tone := CallToneColors(env, ToneDanger)
			ui.Row(c.Key("rec-badge")).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).
				Padding(tokens.BadgePaddingY, tokens.BadgePaddingX).Radius(tokens.Radius).
				Background(tone.Soft).Border(tokens.BorderWidth, tone.Border).TextColor(tone.Text).
				Role(ui.RoleStatus).Label(p.RecordingLabel).Children(func() {
				Text(c, p.RecordingLabel, tokens.BadgeText).SingleLine().Shrink(0).TextColor(tone.Text)
			})
		}
	})
}

func rowActions(c *ui.Context, env theme.Env, p *CallRowProps, pl *rowPlan, g *callGuard, res *CallRowResult, iconOnly bool) {
	tab := p.List == nil || p.List.Current // in a RowList only the current row's actions are tab stops
	for k := 0; k < pl.nQuick; k++ {
		i := pl.quick[k]
		if rowActionButton(c, g, p.Status.Tone, pl.acts[i], k, iconOnly, tab, &res.Guarded) {
			res.Action, res.ActionPressed = i, true
			if k == 0 {
				res.Primary = true
			} else {
				res.Secondary = true
			}
		}
	}
	if pl.hasMenu(p) {
		Menu(c, MenuProps{Key: "more", Open: p.OverflowOpen, Label: p.OverflowLabel, Trigger: func(t ui.Element) {
			for _, i := range pl.overflow {
				t.Bind(pl.acts[i].Handle)
			}
			overflowTrigger(c, env, t.TabStop(tab))
		}}, func(m *MenuBuilder) {
			for _, i := range pl.overflow {
				a := pl.acts[i]
				// A call control in the menu has no key guard (the menu is the user's own
				// two-step choice) but keeps the one-report latch of its call.
				if m.Item(MenuItemProps{Label: a.name(), Icon: a.Icon, Disabled: a.Disabled, Detail: a.Reason}) && g.allow(a.control(p.Status.Tone)) {
					res.Action, res.ActionPressed = i, true
				}
			}
			if p.Overflow != nil {
				p.Overflow(m)
			}
		})
	}
}

// overflowTrigger styles the "..." button of a row: a ghost icon button with
// a border, and, with keyboard focus, the 2 DIP full-accent outline kept off
// the box (the solid-variant mechanism of Button).
func overflowTrigger(c *ui.Context, env theme.Env, t ui.Element) {
	st := stateOf(t, false)
	look := ButtonLook(env, VariantGhost, st)
	t = t.Size(tokens.CallRowAction, tokens.CallRowAction).Shrink(0).Radius(tokens.Radius).Center().
		Background(fade(t, env, "bg", look.Background)).TextColor(fade(t, env, "fg", look.Foreground)).Border(tokens.BorderWidth, env.P.Border)
	if st.Focus {
		t = supportOutline(t, env, tokens.OutlineOffsetSupport)
	}
	t.Children(func() { ui.Icon(c, IconEllipsis).FontSize(tokens.ActionIconSize).Shrink(0) })
}

func callRowWideBody(c *ui.Context, env theme.Env, p *CallRowProps) {
	Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.CallRowAvatar})
	ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
		rowName(c, env, p, false)
		statusLine(c, env, p.Status, tokens.CallRowState, "status")
	})
	rowDuration(c, env, p)
}

func callRowCompactBody(c *ui.Context, env theme.Env, p *CallRowProps, pl *rowPlan, stacked bool) {
	ui.Row(c.Key("l1")).AlignItems(ui.Center).Gap(tokens.CallRowGap).Children(func() {
		Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.AvatarSmall})
		rowName(c, env, p, true)
		rowDuration(c, env, p)
	})
	free := rowActionsWidth(p, pl) // the end of the line stays free for the floating actions
	if stacked {
		free = 0 // the actions have their own line
	}
	ui.Column(c.Key("st")).MinWidth(0).Padding(0, free, 0, tokens.AvatarSmall+tokens.CallRowGap).Children(func() {
		statusLine(c, env, p.Status, tokens.CallRowState, "status")
	})
}

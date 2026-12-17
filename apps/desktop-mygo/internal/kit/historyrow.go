package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// HistoryDirection is the kind of a history entry (present.HistoryKind without
// the import).
type HistoryDirection uint8

const (
	// DirOutgoing: an outgoing call.
	DirOutgoing HistoryDirection = iota
	// DirIncoming: an answered incoming call.
	DirIncoming
	// DirMissed: a missed incoming call; the icon and the label take the danger colour.
	DirMissed
	// DirNotAnswered: an incoming call that was not answered and not missed.
	DirNotAnswered
)

// DirectionIcon is the glyph of a history direction.
func DirectionIcon(d HistoryDirection) *ui.SVG {
	switch d {
	case DirIncoming:
		return IconPhoneIncoming
	case DirMissed:
		return IconPhoneMissed
	case DirNotAnswered:
		// A different glyph from a missed call: the call rang and nobody picked up.
		// Lucide has no handset-down icon; phone-off is the nearest.
		return IconPhoneOff
	}
	return IconPhoneOutgoing
}

// DirectionColor is the colour of a direction's glyph: outgoing in the accent, answered incoming in the success colour,
// missed in the danger colour, not answered in the warning one. The glyphs differ too, and a missed or unanswered call has
// its word, so the kind is never told by colour alone.
func DirectionColor(env theme.Env, d HistoryDirection) ui.Color {
	switch d {
	case DirIncoming:
		return env.P.Success
	case DirMissed:
		return env.P.Danger
	case DirNotAnswered:
		return env.P.Warning
	}
	return env.P.Accent
}

// The space between the main block (name, time) and the revealed trailing button is tokens.RowGap (10), and the button keeps
// tokens.RowTrailPadEnd from the right edge so that its own focus outline never touches the 2 DIP outline of the selected row.
//
// rowShell is the common frame of a list row (history entry, contact): the
// row, a main button that selects it, and a trailing button that appears on
// hover or focus and is always in the tab order (it only hides by opacity).
type rowShell struct {
	Selected   bool
	AccessName string
	Key        any
	// Divider draws the 1 DIP rule above the row.
	Divider bool
	// Reveal shows the trailing control all the time (the compact layout has no hover).
	Reveal bool
	// List, when set, draws the row as the row of a RowList: the list chooses and
	// activates it, so there is no select button here; the trailing control is a
	// tab stop only while the row is the current one.
	List *RowListRow
}

// rowLook is the background of a list row.
func rowLook(env theme.Env, selected, hovered bool) ui.Color {
	switch {
	case selected:
		return env.P.AccentSoft
	case hovered:
		return env.P.Hover.Alpha(tokens.HoverRowAlpha).Over(env.P.Surface)
	}
	return env.P.Surface
}

// run draws the shell: main builds the content of the main button, trailing the
// trailing control (tab says whether it is a tab stop). It reports (selected,
// activated, trailing visible).
func (s rowShell) run(c *ui.Context, env theme.Env, minH float32, main func(), trailing func(tab bool)) (clicked, activated bool, rect ui.Rect) {
	cc := c
	if s.Key != nil {
		cc = c.Key(s.Key)
	}
	if s.List != nil {
		return s.runInList(c, cc, env, minH, main, trailing)
	}
	rowGap, rowPadY, rowPadX := tokens.RowGap, tokens.RowPadY, tokens.RowPadX
	if env.Compact {
		rowGap, rowPadY, rowPadX = tokens.CompactRowGap, tokens.CompactRowPadY, tokens.CompactRowPadX
	}
	row := ui.Row(cc).AlignSelf(ui.Stretch).MinHeight(minH).AlignItems(ui.Center).Gap(rowGap).Shrink(0)
	rect = row.Bounds()
	hovered := row.Hovered()
	within := row.FocusWithin()
	row = row.Background(fade(row, env, "bg", rowLook(env, s.Selected, hovered || within)))
	if s.Divider {
		row = Rule(row, env, RuleTop, false)
	}
	var mainBtn ui.Element
	row.Children(func() {
		if s.Selected {
			ui.Box(c.Key("bar")).Absolute().Left(0).Top(tokens.SelectionBarInset).Bottom(tokens.SelectionBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
				Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
		}
		mainBtn = ui.ButtonBase(c.Key("main"))
		st := stateOf(mainBtn, false)
		mainBtn = mainBtn.Label(s.AccessName).AccessSelected(s.Selected).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).
			Gap(rowGap).Padding(rowPadY, 0, rowPadY, rowPadX).FocusRing(false).Cursor(ui.CursorPointer)
		if st.Focus {
			mainBtn = supportOutline(mainBtn, env, tokens.OutlineOffsetInset)
		}
		mainBtn.Children(main)
		// The trailing control: in the tree and focusable at all times, so
		// Tab reaches it with no pointer; opacity shows it on hover, focus or when selected.
		show := hovered || within || s.Selected || s.Reveal
		wrap := ui.Row(c.Key("trail")).Shrink(0).Padding(0, tokens.RowTrailPadEnd, 0, 0)
		wrap = wrap.Opacity(fadeValue(wrap, env, "reveal", revealTarget(show)))
		wrap.Children(func() { trailing(true) })
	})
	// Enter is claimed by the row with a shortcut: MyGo then never turns it into a
	// click, so activation does not depend on which frame a key and a click land in,
	// and a held Enter (auto-repeat) activates once. Space still presses (selects).
	enter := mainBtn.Shortcut(0, ui.KeyEnter)
	pressed := enter && !c.ShortcutRepeated()
	clicked = mainBtn.Clicked() || pressed
	activated = mainBtn.DoubleClicked() || pressed
	return clicked, activated, rect
}

// runInList draws the row of a RowList.
func (s rowShell) runInList(c, cc *ui.Context, env theme.Env, minH float32, main func(), trailing func(tab bool)) (clicked, activated bool, rect ui.Rect) {
	r := s.List
	rowGap, rowPadY, rowPadX := tokens.RowGap, tokens.RowPadY, tokens.RowPadX
	if env.Compact {
		rowGap, rowPadY, rowPadX = tokens.CompactRowGap, tokens.CompactRowPadY, tokens.CompactRowPadX
	}
	row := ui.Row(cc)
	row = row.AlignSelf(ui.Stretch).MinHeight(minH).AlignItems(ui.Center).Gap(rowGap).Shrink(0).
		Background(fade(row, env, "bg", rowListLook(c, env, r)))
	if s.Divider {
		row = Rule(row, env, RuleTop, false)
	}
	rect = row.Bounds()
	row.Children(func() {
		rowListDecor(c, env, r)
		ui.Row(c.Key("main")).Grow(1).Shrink(1).MinWidth(0).AlignSelf(ui.Stretch).AlignItems(ui.Center).
			Gap(rowGap).Padding(rowPadY, 0, rowPadY, rowPadX).Children(main)
		show := r.Hovered || r.Current || s.Reveal
		wrap := ui.Row(c.Key("trail")).Shrink(0).Padding(0, tokens.RowTrailPadEnd, 0, 0)
		wrap = wrap.Opacity(fadeValue(wrap, env, "reveal", revealTarget(show)))
		wrap.Children(func() { trailing(r.Current) })
	})
	return false, false, rect
}

// HistoryRowProps describes one history entry (docs/ui-spec.md 4.7).
type HistoryRowProps struct {
	Direction HistoryDirection
	// DirectionLabel is the word that goes with the icon ("Missed", "Not
	// answered"), shown under the name: in the danger colour for a missed call, in
	// the secondary one for a call not answered (a different word and a different
	// glyph, so the two are never told by colour alone). It is not shown for an
	// outgoing or an answered call.
	DirectionLabel string
	// Name is the title; Address the separate secondary line under it (the
	// "user@host" of the entry, Geist Mono, cut at its end when it does not fit),
	// empty when it equals the name; Detail the last line already joined by the
	// caller ("Office . 02:14", the note of a failed call); Time the right-aligned
	// time in Geist Mono ("14:02", "Yesterday").
	Name, Address, Detail, Time string
	// Secure shows the lock before Detail, named SecureLabel ("Encrypted").
	Secure      bool
	SecureLabel string
	// AccessLabel names the row (the core's own label, with "encrypted"); empty uses Name.
	AccessLabel string
	Selected    bool
	// CanCallBack enables the call-back button named CallBackLabel ("Call back
	// Alice Martin"), a 32 square success icon button shown on hover, focus or when
	// selected and always reachable by Tab (Reveal keeps it visible, for touch).
	CanCallBack   bool
	CallBackLabel string
	Reveal        bool
	// Divider draws the rule above the row.
	Divider bool
	// List draws the row as the row of a RowList (see rowShell.List).
	List *RowListRow
	Key  any
}

// HistoryRowResult is what a history row reports for one frame.
type HistoryRowResult struct {
	// Select: the row was pressed. Activate: it was double-clicked or pressed
	// with Enter: call back (a pointer click on a row that was reached with Tab is only a selection). CallBack: the
	// call-back button was pressed.
	Select, Activate, CallBack bool
	Rect                       ui.Rect
}

// HistoryRow draws one entry: the direction icon in its DirectionColor (a missed
// call with the word), the name, a second line, the time in mono and the
// call-back button.
func HistoryRow(c *ui.Context, p HistoryRowProps) HistoryRowResult {
	var res HistoryRowResult
	env := theme.Of(c)
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	missed := p.Direction == DirMissed
	showWord := (missed || p.Direction == DirNotAnswered) && p.DirectionLabel != ""
	iconCol, wordCol := DirectionColor(env, p.Direction), env.P.TextSecondary
	if missed {
		wordCol = env.P.Danger
	}
	sh := rowShell{Selected: p.Selected, AccessName: name, Key: p.Key, Divider: p.Divider, Reveal: p.Reveal, List: p.List}
	var back bool
	rowH := tokens.RowHeight
	if env.Compact {
		rowH = tokens.CompactRowHeight
	}
	res.Select, res.Activate, res.Rect = sh.run(c, env, rowH, func() {
		ui.Icon(c, DirectionIcon(p.Direction)).FontSize(tokens.RowDirIcon).Shrink(0).TextColor(iconCol).AccessHidden(true)
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
			Text(c, p.Name, tokens.ListRowName).SingleLine().TextColor(env.P.Text)
			if p.Address != "" {
				Text(c, p.Address, tokens.ListRowMeta).SingleLine().TextColor(env.P.TextSecondary)
			}
			ui.Row(c.Key("detail")).AlignItems(ui.Center).Gap(tokens.CallGapMid).MinWidth(0).Children(func() {
				if showWord {
					Text(c, p.DirectionLabel, tokens.CallRowState).SingleLine().Shrink(0).TextColor(wordCol)
				}
				if p.Secure {
					ui.Icon(c, IconLock).FontSize(tokens.SecurityIconSize).Shrink(0).TextColor(env.P.TextSecondary).Label(p.SecureLabel)
				}
				if p.Detail != "" {
					Text(c, p.Detail, tokens.CallCaption).SingleLine().Shrink(1).MinWidth(0).TextColor(env.P.TextSecondary)
				}
			})
		})
		Text(c, p.Time, tokens.HistoryTime).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
	}, func(tab bool) {
		if !p.CanCallBack {
			ui.Box(c.Key("none")).Size(tokens.RowAction, tokens.RowAction).Shrink(0)
			return
		}
		b := rowCallButton(c, env, "callback", p.CallBackLabel, tab)
		Tooltip(c, b, TooltipProps{Text: p.CallBackLabel})
		back = b.Clicked()
	})
	res.CallBack = back
	return res
}

// ContactRowProps describes one contact (docs/ui-spec.md 4.8).
type ContactRowProps struct {
	Name, Address string
	// Status is the presence glyph on the avatar; StatusLabel its text ("Available"),
	// shown after the address and in the accessible name.
	Status      PresenceStatus
	StatusLabel string
	// AccessLabel names the row ("Alice Martin, 602, Available"); empty uses Name.
	AccessLabel string
	Selected    bool
	// CanCall enables the call button named CallLabel ("Call Alice Martin").
	CanCall   bool
	CallLabel string
	Reveal    bool
	Divider   bool
	// List draws the row as the row of a RowList (see rowShell.List).
	List *RowListRow
	Key  any
}

// ContactRowResult is what a contact row reports for one frame.
type ContactRowResult struct {
	Select, Activate, Call bool
	Rect                   ui.Rect
}

// ContactRow draws a contact: avatar with its presence glyph, name, address in
// mono and status text, and the call button (revealed on hover and focus, always
// in the tab order).
func ContactRow(c *ui.Context, p ContactRowProps) ContactRowResult {
	var res ContactRowResult
	env := theme.Of(c)
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	sh := rowShell{Selected: p.Selected, AccessName: name, Key: p.Key, Divider: p.Divider, Reveal: p.Reveal, List: p.List}
	var call bool
	rowH := tokens.RowHeight
	if env.Compact {
		rowH = tokens.CompactRowHeight
	}
	res.Select, res.Activate, res.Rect = sh.run(c, env, rowH, func() {
		Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.AvatarMedium, Presence: p.Status, PresenceRing: rowLookIn(env, p.Selected, p.List)})
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
			Text(c, p.Name, tokens.ListRowName).SingleLine().TextColor(env.P.Text)
			ui.Row(c.Key("detail")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).MinWidth(0).Children(func() {
				if p.Address != "" {
					Text(c, p.Address, tokens.ListRowMeta).TruncateMiddle().SingleLine().Shrink(1).MinWidth(0).TextColor(env.P.TextSecondary)
				}
				if p.StatusLabel != "" {
					Text(c, p.StatusLabel, tokens.CallRowState).SingleLine().Shrink(0).TextColor(env.P.TextSecondary)
				}
			})
		})
	}, func(tab bool) {
		if !p.CanCall {
			ui.Box(c.Key("none")).Size(tokens.RowAction, tokens.RowAction).Shrink(0)
			return
		}
		b := rowCallButton(c, env, "call", p.CallLabel, tab)
		Tooltip(c, b, TooltipProps{Text: p.CallLabel})
		call = b.Clicked()
	})
	res.Call = call
	return res
}

// rowLookIn is the colour a row shows behind its avatar, for the halo of the
// presence glyph: the selected fill, else the surface.
func rowLookIn(env theme.Env, selected bool, l *RowListRow) ui.Color {
	if l != nil {
		selected = l.Current
	}
	return rowLook(env, selected, false)
}

// rowCallButton draws the 32x32 quick-call action button on a history or
// contact row. In dark mode it uses a quiet soft-emerald surface that fills to
// full emerald on hover so repeated rows do not visually overpower the primary
// Call button.
func rowCallButton(c *ui.Context, env theme.Env, key, label string, tab bool) ui.Element {
	if !env.Dark {
		return Button(c, ButtonProps{Key: key, AccessLabel: label, Icon: IconPhone, Variant: VariantSuccess, Size: SizeIconSm}).TabStop(tab)
	}
	e := ui.ButtonBase(c.Key(key))
	st := stateOf(e, false)
	bg, fg, border := env.P.SuccessSoft, env.P.Success, env.P.SuccessBorder
	if st.Hovered || st.Pressed {
		bg, fg, border = env.P.SuccessSolid, env.P.OnSuccess, env.P.SuccessSolid
	}
	if st.Focus {
		border = env.P.Focus
	}
	e = e.Label(label).Size(tokens.RowAction, tokens.RowAction).Radius(tokens.Radius).Center().Shrink(0).
		FocusRing(false).Cursor(ui.CursorPointer).TabStop(tab).
		Background(fade(e, env, "bg", bg)).TextColor(fade(e, env, "fg", fg)).
		Border(tokens.BorderWidth, fade(e, env, "border", border))
	if st.Focus {
		e = supportOutline(e, env, tokens.OutlineOffsetSupport)
	}
	if s := pressScale(e, env, st.Pressed); s != 1 {
		e = e.Scale(s, s)
	}
	return e.Children(func() {
		ui.Icon(c, IconPhone).FontSize(16).Shrink(0)
	})
}

// revealTarget is the opacity of a trailing control: shown on hover, focus or
// selection, else 0 (it stays in the tab order).
func revealTarget(show bool) float32 {
	if show {
		return 1
	}
	return 0
}

// Package calls is the Calls destination of the main window: the list of calls (the focused one as a card with its ordered
// actions, the others as rows), the in-call keypad, the transfer panel (blind and supervised), the consultation panel of a
// supervised transfer in progress, the transfer notices, the ended calls and their dismissal.
//
// Every control that answers, declines or hangs up is the kit's guarded one: it carries the call's id as its CallID and the
// failure counter of the window as its Rearm, so a key never activates it by accident and a failed attempt re-arms it.
package calls

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// Dest is the Calls destination.
type Dest struct {
	svc shell.Services

	// selected is the call the user picked for the card; none lets the core's choice (the call on the speaker) stand.
	selected domain.Option[domain.CallID]
	seen     map[domain.CallID]bool

	// keypad is the call whose in-call keypad is open; sent are the tones sent from it.
	keypad   domain.Option[domain.CallID]
	sent     string
	flash    kit.KeyFlash
	flashKey string

	// transfer is the open transfer panel, nil when none; move the open "Move to device" panel (move.go). One at a time.
	transfer *transferPanel
	move     *movePanel
	// moveOpeners are the focus handles of the "Move to device" actions; moveRestore the bounded watch to focus after closing.
	moveOpeners map[transferAnchor]*ui.Handle
	moveRestore *moveFocus
	// Focus handles belong to this destination, not to a transient card widget.
	transferOpeners map[transferAnchor]*ui.Handle
	transferRestore *transferFocus
	focusFallback   ui.Handle

	// list is the state of the list of calls of the medium and wide layouts (kit.RowList).
	list kit.RowListState

	// aud is the inline audio devices of the live call (UI-273).
	aud callAudio

	// need is the measured height of the kit card block (see short).
	// detailNeed and detailPin track the medium/wide detail card height so Hang up
	// pins outside the scroll area whenever the card exceeds a short zoomed pane.
	need       cardNeed
	detailNeed cardNeed
	detailPin  bool

	// viewport and detailViewport are the body scroll boxes from the last laid-out frame (headless layout audits).
	viewport       ui.Rect
	detailViewport ui.Rect
	pinnedBar      ui.Rect

	// hung is the failure counter (Rearm) at which a hang up of a call was reported to the core: the hang up controls of the card,
	// of the compact surface, of the summary and of the consultation do not share a latch, so the screen keeps it (hangUp).
	hung map[domain.CallID]uint64

	// voice is the voice visualizer of the call on screen (voice.go): its meter and its poller, one call at most.
	voice map[domain.CallID]*voiceEntry
}

// New builds the destination over the window's services.
func New(svc shell.Services) *Dest {
	return &Dest{svc: svc, seen: map[domain.CallID]bool{}}
}

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestCalls }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.TabCalls) }

// Entered: the card shows the call the core chose (a call just placed or answered takes it).
func (d *Dest) Entered(shell.Frame) { d.selected = domain.None[domain.CallID]() }

// Left closes the transfer panel ("leaving the destination closes it", UI-149).
func (d *Dest) Left() {
	d.stopVoice()
	d.closeTransfer()
	d.closeMove()
	d.cancelMoveFocus()
	d.cancelTransferFocus()
	d.viewport, d.detailViewport, d.pinnedBar = ui.Rect{}, ui.Rect{}, ui.Rect{}
	d.detailNeed, d.detailPin = cardNeed{}, false
}

// Hidden releases the audio controls when their toolkit window closes to the tray. A queued lane callback can be dropped while
// no window is bound, or delivered after another window is bound; neither may keep or overwrite the next window's busy state.
func (d *Dest) Hidden() {
	d.stopVoice()
	d.cancelTransferFocus()
	d.cancelMoveFocus()
	for _, handle := range d.transferOpeners {
		handle.CancelFocus()
	}
	d.transferOpeners = nil // handles must not retain the previous toolkit window's Context
	for _, handle := range d.moveOpeners {
		handle.CancelFocus()
	}
	d.moveOpeners = nil
	if d.move != nil {
		d.move.opener, d.move.handle = nil, ui.Handle{}
	}
	d.focusFallback.CancelFocus()
	d.focusFallback = ui.Handle{}
	if d.transfer != nil {
		d.transfer.restore = false // an old window's opener must never focus its replacement
		d.transfer.opener = nil
		d.transfer.handle = ui.Handle{}
		d.transfer.asked = ""
	}
	d.aud.open = false
	d.aud.Reset()
	d.viewport, d.detailViewport, d.pinnedBar = ui.Rect{}, ui.Rect{}, ui.Rect{}
	d.detailNeed, d.detailPin = cardNeed{}, false
}

// Observe follows the calls: a new call takes the card, the keypad closes when its call is no longer the one the tones go to,
// the transfer panel closes when its call has left the list (an ended call keeps it, UI-150).
func (d *Dest) Observe(f shell.Frame) {
	s := f.Snap.State
	for key, handle := range d.transferOpeners {
		if _, exists := s.Calls[key.call]; !exists {
			handle.CancelFocus()
			delete(d.transferOpeners, key)
		}
	}
	d.observeAudio(f)
	for id := range d.seen {
		if _, ok := s.Calls[id]; !ok {
			delete(d.seen, id)
		}
	}
	for id := range d.hung {
		if _, ok := s.Calls[id]; !ok {
			delete(d.hung, id)
		}
	}
	for _, c := range s.CallList() {
		if !d.seen[c.ID] {
			d.seen[c.ID] = true
			if c.State != domain.CallIncoming && !c.IsEnded() {
				d.selected = domain.None[domain.CallID]()
			}
		}
	}
	if sel, ok := d.selected.Get(); ok {
		if _, in := s.Calls[sel]; !in {
			d.selected = domain.None[domain.CallID]()
		}
	}
	if k, ok := d.keypad.Get(); ok && present.DTMFTarget(s.AudioFocusCall()) != domain.Some(k) {
		d.keypad, d.sent = domain.None[domain.CallID](), ""
	}
	// The sheet outlives the end of its call: Transfer is then disabled with "The call is no longer active." and Cancel still works
	// (UI-150). It closes only when the call has left the list altogether (dismissed), where there is nothing left to host it.
	if d.transfer != nil {
		if _, ok := s.Calls[d.transfer.call]; !ok {
			d.closeTransfer()
		}
	}
	// the move panel has nothing left to move once its call is over (a parked call ends here: the status notice follows it)
	if m := d.move; m != nil {
		if c, ok := s.Calls[m.call]; !ok || c.IsEnded() {
			d.closeMove()
		}
	}
	for key, handle := range d.moveOpeners {
		if _, exists := s.Calls[key.call]; !exists {
			handle.CancelFocus()
			delete(d.moveOpeners, key)
		}
	}
	if _, ok := d.voiceCall(f); !ok {
		d.stopVoice()
	}
}

// ShowsDetail: the compact layout has one pane.
func (d *Dest) ShowsDetail() bool { return false }

// Back implements shell.Destination.
func (d *Dest) Back() bool { return false }

// Escape closes the transfer panel (UI-148) or the move panel.
func (d *Dest) Escape() bool {
	if d.move != nil {
		d.closeMove()
		return true
	}
	if d.transfer != nil {
		d.closeTransfer()
		return true
	}
	return false
}

// Typed sends a typed digit, "*" or "#" as a tone while the in-call keypad is open (UI-110); with the transfer panel open the keys belong to
// its fields.
func (d *Dest) Typed(f shell.Frame, r rune) bool {
	if d.transfer != nil || d.move != nil {
		return true
	}
	k, ok := d.keypad.Get()
	if !ok || (r < '0' || r > '9') && r != '*' && r != '#' {
		return false
	}
	d.tone(k, r)
	return true
}

// TypedAsTones implements shell.TonesTyper: with the transfer panel open the keys are its fields', with the in-call keypad open they are
// tones, otherwise they follow the window's pad.
func (d *Dest) TypedAsTones(_ shell.Frame, pad bool) bool {
	if d.transfer != nil || d.move != nil {
		return false
	}
	if _, ok := d.keypad.Get(); ok {
		return true
	}
	return pad
}

func (d *Dest) tone(call domain.CallID, r rune) {
	if present.IsDTMFCharacter(r) {
		d.sent += string(r)
		d.flashKey = string(r)
		d.svc.KeyTone(r)
		d.svc.SendTones(call, string(r))
	}
}

// ---- choosing the call of the card ----

// cardCall is the call the card shows: the user's choice, else the core's (the one on the speaker, or the only call).
func (d *Dest) cardCall(f shell.Frame) (domain.CallInfo, bool) {
	s := f.Snap.State
	if sel, ok := d.selected.Get(); ok {
		if c, in := s.Calls[sel]; in && c.State != domain.CallIncoming {
			return c, true
		}
	}
	if id, ok := present.ExpandedCallID(s).Get(); ok {
		c, in := s.Calls[id]
		return c, in
	}
	return domain.CallInfo{}, false
}

// rowsOf are the calls shown as rows: every call but the one the incoming banner shows, live ones first, ended ones last.
func (d *Dest) rowsOf(loc i18n.Localizer, f shell.Frame) []present.CallRowPresentation {
	all := present.RowsBelowIncomingBanner(loc, f.Snap.State)
	var live, ended []present.CallRowPresentation
	for _, r := range all {
		if f.Snap.State.Calls[r.ID].IsEnded() {
			ended = append(ended, r)
		} else {
			live = append(live, r)
		}
	}
	return append(live, ended...)
}

// ---- views ----

// List builds the list pane; in the compact layout the whole destination: header, card and panels, rows.
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.reconcileVoice(f)
	defer d.restoreTransferFocus(c, f)
	defer d.restoreMoveFocus(c, f)
	d.viewport = ui.Rect{}
	d.detailViewport = ui.Rect{}
	d.pinnedBar = ui.Rect{}
	rows := d.rowsOf(loc, f)
	if len(f.Snap.State.CallList()) == 0 {
		ui.Column(c.Key("calls-empty-focus")).Fill().Role(ui.RoleGroup).Label(loc.T(i18n.TabCalls)).Focusable().TabStop(false).Bind(&d.focusFallback).Children(func() { d.empty(c, loc) })
		return
	}
	if f.Compact() {
		d.compact(c, env, loc, f, rows)
		return
	}
	sp := vm.Space(env)
	ui.Column(c.Key("calls-list")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Role(ui.RoleGroup).Label(loc.T(i18n.TabCalls)).Focusable().TabStop(false).Bind(&d.focusFallback).Children(func() {
		d.header(c, env, loc, f, f.Width)
		ui.Column(c.Key("rowlist")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Padding(0, sp.Pad).Children(func() {
			d.rowList(c, env, loc, f, rows, f.Width-2*sp.Pad)
		})
		ui.Column(c.Key("notes")).AlignItems(ui.Stretch).Padding(sp.GapSmall, sp.Pad, sp.Pad, sp.Pad).Gap(sp.GapSmall).Children(func() {
			d.notes(c, env, loc, f)
		})
	})
}

// rowList is the list of calls of the medium and wide layouts: ONE tab stop with roving focus (kit.RowList), the choice is the call
// of the card. Enter on a row only chooses it (or switches to it when it can be switched to): activation never answers, a ringing
// call is answered by its own guarded button.
func (d *Dest) rowList(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, rows []present.CallRowPresentation, width float32) {
	cc, hasCard := d.cardCall(f)
	if hasCard {
		for i, r := range rows {
			if r.ID == cc.ID && d.list.Selected() != i {
				d.list.Choose(i)
			}
		}
	}
	s := f.Snap.State
	res := kit.RowList(c, kit.RowListProps{
		State: &d.list, Count: len(rows), ListLabel: loc.T(i18n.TabCalls),
		Key: func(i int) any { return rows[i].ID },
		Label: func(i int) string {
			call := s.Calls[rows[i].ID]
			return vm.CallTitle(loc, rows[i].RemoteName, present.StateFor(loc, call, s.AudioFocus).Text)
		},
		Row: func(r kit.RowListRow) {
			row := rows[r.Index]
			opener := d.transferOpener(row.ID, anchorRow)
			rr := d.svc.CallRow(r.C, env, f, row, shell.RowOptions{Key: row.ID, List: &r, Selected: hasCard && cc.ID == row.ID, Width: width, TransferOpener: opener,
				OnTransfer: func(id domain.CallID) { d.openTransfer(f, loc, id, opener) }})
			if rr.ActionPressed || rr.Select {
				d.selected = domain.Some(row.ID) // acting on a call gives it the card
			}
		},
	})
	if res.Selected >= 0 && res.Selected < len(rows) && res.Changed {
		d.selected = domain.Some(rows[res.Selected].ID)
	}
	if a := res.Activated; a >= 0 && a < len(rows) {
		row := rows[a]
		d.selected = domain.Some(row.ID)
		for _, act := range row.Actions {
			if act == present.RowSwitchTo {
				d.svc.SwitchTo(row.ID)
			}
		}
	}
}

// Detail builds the detail pane of the medium and wide layouts: the call of the card with its panels.
// On short zoomed screens where the card would push Hang up below the fold, Hang up is pinned below the scroll area.
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.reconcileVoice(f)
	defer d.restoreMoveFocus(c, f)
	if f.Compact() {
		return
	}
	if len(f.Snap.State.CallList()) == 0 {
		return
	}
	pinCall, pinned := d.detailPinned(f)
	d.detailPin = pinned
	sp := vm.Space(env)
	cardW := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
	ui.Column(c.Key("calls-detail-root")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		scroll := kit.ScrollArea(c, kit.ScrollProps{}, func() {
			ui.Column(c.Key("calls-detail")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(cardW).MaxWidth(f.Width).
				Padding(sp.Pad).Gap(sp.Gap).Children(func() {
				inner := cardW - 2*sp.Pad
				if !d.cardBlock(c, env, loc, f, inner) {
					kit.EmptyState(c, kit.EmptyStateProps{Key: "select", Icon: kit.IconPhone, Title: uistr.T(loc, uistr.CallsSelect)})
				}
				if d.transfer == nil && d.move == nil {
					d.audioSection(c, env, loc, f)
				}
			})
		}).Grow(1).MinHeight(0)
		d.detailViewport = scroll.Bounds()
		if pinned {
			d.detailFooter(c, env, loc, f, pinCall, cardW)
		}
	})
}

func (d *Dest) empty(c *ui.Context, loc i18n.Localizer) {
	kit.EmptyState(c, kit.EmptyStateProps{Key: "calls-empty", Icon: kit.IconPhone, Title: loc.T(i18n.NoCalls), Body: loc.T(i18n.CallsAppearHere), Fill: true,
		Action: func() {
			if kit.Button(c, kit.ButtonProps{Key: "dial", Label: loc.T(i18n.DialNewCall), Icon: kit.IconGrid3x3, Variant: kit.VariantOutline}).Clicked() {
				d.svc.FocusDial()
			}
		}}).Role(ui.RoleStatus)
}

func (d *Dest) compact(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, rows []present.CallRowPresentation) {
	sp := vm.Space(env)
	inner := min(f.Width, vm.CardMaxWidth+2*sp.Pad) - 2*sp.Pad
	pin, pinned := d.pinned(f)
	ui.Column(c.Key("calls-compact")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Role(ui.RoleGroup).Label(loc.T(i18n.TabCalls)).Focusable().TabStop(false).Bind(&d.focusFallback).Children(func() {
		scroll := kit.ScrollArea(c, kit.ScrollProps{}, func() {
			ui.Column(c.Key("calls")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(inner + 2*sp.Pad).MaxWidth(f.Width).Gap(sp.Gap).Children(func() {
				// a short window has no room for the title line: the navigation already says "Calls (n)"
				if !d.short(f) {
					d.header(c, env, loc, f, inner+2*sp.Pad)
				}
				ui.Column(c.Key("body")).AlignItems(ui.Stretch).Padding(sp.Pad*d.headPad(f), sp.Pad, sp.Pad, sp.Pad).Gap(sp.Gap).Children(func() {
					showing := d.cardBlock(c, env, loc, f, inner)
					if d.transfer == nil && d.move == nil {
						d.audioSection(c, env, loc, f)
					}
					var others []present.CallRowPresentation
					cc, _ := d.cardCall(f)
					if t := d.transfer; t != nil {
						// The open panel keeps its source even when another call takes audio focus. Exclude the source the panel
						// actually shows, so the newly focused call keeps its row and its controls.
						if source, ok := f.Snap.State.Calls[t.call]; ok {
							cc = source
						}
					}
					for _, r := range rows {
						if showing && r.ID == cc.ID {
							continue
						}
						others = append(others, r)
					}
					if len(others) > 0 {
						ui.Column(c.Key("others")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
							d.rows(c, env, loc, f, others, inner)
						})
					}
					d.notes(c, env, loc, f)
				})
			})
		}).Grow(1).MinHeight(0)
		d.viewport = scroll.Bounds()
		if pinned {
			d.footer(c, loc, f, pin)
		}
	})
}

// CompactScrollViewport returns the last laid-out scroll viewport, or an empty rectangle outside the compact Calls surface.
// MyGo's accessibility bounds include the complete transformed box of a partially clipped element. Headless audits intersect
// scrolling controls with this viewport before comparing them with the pinned controls outside it.
func (d *Dest) CompactScrollViewport() ui.Rect { return d.viewport }

// DetailScrollViewport returns the medium/wide detail pane's last laid-out scroll viewport.
func (d *Dest) DetailScrollViewport() ui.Rect { return d.detailViewport }

// CompactPinnedBarBounds returns the compact call bar's last laid-out box, or an empty rectangle when it is not shown.
func (d *Dest) CompactPinnedBarBounds() ui.Rect { return d.pinnedBar }

// headPad is 1 when the header is not drawn above the body (the body then keeps its own top padding), else 0.
func (d *Dest) headPad(f shell.Frame) float32 {
	if d.short(f) {
		return 1
	}
	return 0
}

// FocusedCall is the call the card shows (shell.CallControls).
func (d *Dest) FocusedCall(f shell.Frame) (domain.CallID, bool) {
	if c, ok := d.cardCall(f); ok {
		return c.ID, true
	}
	return 0, false
}

// ToggleKeypad opens or closes the in-call keypad of a call (shell.CallControls).
func (d *Dest) ToggleKeypad(id domain.CallID) { d.toggleKeypad(id) }

// OpenTransfer opens the transfer panel of a call (shell.CallControls).
func (d *Dest) OpenTransfer(id domain.CallID) { d.openTransfer(d.svc.Frame(), d.svc.Loc(), id, nil) }

// Cycle gives the card to the next (+1) or the previous (-1) live call (shell.CallControls).
func (d *Dest) Cycle(step int) { d.cycle(d.svc.Loc(), step) }

// header is "Calls (2)" and the New call button.
// title is "Calls (n)" with n the calls the page lists (the rows, the card, the ringing one the banner shows: every call of the list,
// the ended ones that wait to be dismissed too), so the count and what is below it agree. The navigation's own "Calls (n), in progress"
// counts the live ones.
func (d *Dest) title(loc i18n.Localizer, f shell.Frame) string {
	if n := len(f.Snap.State.CallList()); n > 0 {
		return loc.Tr(i18n.TabCallsCount, i18n.A("n", n))
	}
	return loc.T(i18n.TabCalls)
}

func (d *Dest) header(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) {
	sp := vm.Space(env)
	ui.Row(c.Key("header")).AlignItems(ui.Center).Gap(sp.GapSmall).Padding(sp.Pad, sp.Pad, sp.GapSmall, sp.Pad).Children(func() {
		kit.Text(c, d.title(loc, f), tokens.PageTitle).Grow(1).MinWidth(0).SingleLine()
		if kit.Button(c, kit.ButtonProps{Key: "new-call", Label: uistr.T(loc, uistr.CallsNew), AccessLabel: loc.T(i18n.DialNewCall), Icon: kit.IconPlus,
			Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
			d.svc.FocusDial()
		}
	})
}

// rows draws the calls as rows; a press on a row gives it the card.
func (d *Dest) rows(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, rows []present.CallRowPresentation, width float32) {
	cc, hasCard := d.cardCall(f)
	for _, r := range rows {
		opener := d.transferOpener(r.ID, anchorRow)
		res := d.svc.CallRow(c, env, f, r, shell.RowOptions{Key: r.ID, Selected: hasCard && cc.ID == r.ID, Width: width, TransferOpener: opener,
			OnTransfer: func(id domain.CallID) { d.openTransfer(f, loc, id, opener) }})
		if res.Select {
			d.selected = domain.Some(r.ID)
		}
		if res.ActionPressed {
			d.selected = domain.Some(r.ID)
		}
	}
}

// notes are the lines under the list: the audio notice, the speaker hint, the limit of calls.
func (d *Dest) notes(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	s := f.Snap.State
	if n, ok := present.MakeAudioNotice(loc, s).Get(); ok {
		sev := kit.NoticeInfo
		if n.Kind == present.AudioNoticeFailed {
			sev = kit.NoticeError
		}
		kit.ErrorNotice(c, kit.NoticeProps{Key: "audio-notice", Severity: sev, Title: n.Text, Message: n.Detail.UnwrapOr("")})
	}
	if h, ok := present.NothingOnSpeakerHint(loc, s).Get(); ok {
		sp := vm.Space(env)
		ui.Row(c.Key("speaker")).AlignItems(ui.Center).Gap(sp.GapSmall).Role(ui.RoleStatus).Label(h).Children(func() {
			ui.Icon(c, kit.IconVolumeX).TextColor(env.P.TextMuted)
			kit.Text(c, h, tokens.FieldHelp).TextColor(env.P.TextSecondary).Grow(1).MinWidth(0)
		})
	}
	if len(s.LiveCalls()) >= engine.MaxCalls {
		kit.Text(c, loc.Tr(i18n.MaxCallsNote, i18n.A("max", engine.MaxCalls)), tokens.FieldHelp).TextColor(env.P.TextSecondary)
	}
}

var _ shell.CallControls = (*Dest)(nil)

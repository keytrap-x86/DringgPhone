package calls

import (
	"errors"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// movePanel is the open "Move to device" panel: the devices chosen, the request under way, the inline error. It has the
// transfer panel's frame, place and rules (kit.TransferPanel, ui-spec 4.6): non-modal, in place of the card, one panel at a
// time, Escape and Cancel close it, the focus goes back to the action that opened it.
type movePanel struct {
	call   domain.CallID
	name   string
	opener *ui.Handle
	handle ui.Handle
	// sel are the chosen devices (installation ids); init: the first selection was made (the only online device).
	sel  map[string]bool
	init bool
	busy bool
	err  string
	// fetchedAt is when the panel last asked for the devices (it asks when it opens, then every movePeersRefresh).
	fetchedAt time.Time
}

// movePeersRefresh is how often the open panel asks for the devices again.
const movePeersRefresh = 5 * time.Second

// moveOpener is the focus handle of the "Move to device" action of a call (card or compact surface).
func (d *Dest) moveOpener(call domain.CallID, kind uint8) *ui.Handle {
	if d.moveOpeners == nil {
		d.moveOpeners = map[transferAnchor]*ui.Handle{}
	}
	k := transferAnchor{call, kind}
	if d.moveOpeners[k] == nil {
		d.moveOpeners[k] = new(ui.Handle)
	}
	return d.moveOpeners[k]
}

// openMove opens the panel for a call. Ignored while another panel is open (one at a time).
func (d *Dest) openMove(f shell.Frame, loc i18n.Localizer, id domain.CallID, opener *ui.Handle) {
	call, ok := f.Snap.State.Calls[id]
	if !ok || d.move != nil || d.transfer != nil {
		return
	}
	d.keypad, d.sent = domain.None[domain.CallID](), ""
	d.move = &movePanel{call: id, name: present.Sanitize(present.RemotePartyName(loc, call.RemoteURI), present.RemoteNameLimit), opener: opener, sel: map[string]bool{}}
}

// closeMove closes the panel; the opener gets the focus back on the next frame when it is still on screen.
func (d *Dest) closeMove() {
	m := d.move
	d.move = nil
	if m != nil && m.opener != nil {
		d.moveRestore = m.opener
	}
}

// restoreMoveFocus gives the focus back to the action that opened the panel (once, if it is drawn; else the Calls container).
func (d *Dest) restoreMoveFocus(c *ui.Context) {
	h := d.moveRestore
	if h == nil {
		return
	}
	d.moveRestore = nil
	if h.Bounds(c).W > 0 {
		h.Focus(c)
		return
	}
	if !c.Root().FocusWithin() {
		d.focusFallback.Focus(c)
	}
}

// moveView draws the panel in place of the card.
func (d *Dest) moveView(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) {
	m := d.move
	// the devices are fetched for this panel only: when it opens, then every movePeersRefresh while it stays open
	if now := c.Now(); m.fetchedAt.IsZero() || now.Sub(m.fetchedAt) >= movePeersRefresh {
		m.fetchedAt = now
		d.svc.MoveFetchPeers(m.call)
	}
	c.After(movePeersRefresh - c.Now().Sub(m.fetchedAt))
	fetched, _ := d.svc.MovePeers(m.call)
	av := d.svc.MoveAvailability(m.call)
	choices := vm.MoveChoices(loc, av)
	if !m.init && len(choices) > 0 {
		m.sel, m.init = vm.InitialSelection(choices), true
	}
	targets := vm.Targets(choices, m.sel)
	online := slices.ContainsFunc(choices, func(ch vm.MoveChoice) bool { return ch.Online })
	reason := ""
	switch {
	case m.busy:
	case !av.Available:
		reason = vm.RefusalText(loc, av.Reason)
	case !fetched || !online:
		// the device list itself says "looking for your devices" or "no other device online"
	case len(targets) == 0:
		reason = vm.RefusalText(loc, intents.RefuseInvalidTargets)
	}
	res := kit.TransferPanel(c, kit.TransferPanelProps{
		Handle: &m.handle, Key: "move", Title: loc.H(i18n.MovePanelTitle, i18n.A("name", m.name)), CloseLabel: loc.H(i18n.MoveCancel),
		CancelLabel: loc.H(i18n.MoveCancel), ConfirmLabel: loc.H(i18n.MoveRing), ConfirmDisabled: reason != "" || len(targets) == 0 || !fetched || !online, DisabledReason: reason,
		Busy: m.busy, ResultsLabel: loc.H(i18n.MoveDevices), Width: width,
		Mode: func() {
			kit.Text(c, loc.H(i18n.MovePanelHint), tokens.FieldHelp).TextColor(env.P.TextSecondary)
		},
		Results: func() {
			if !fetched { // loading
				ui.Row(c.Key("move-loading")).AlignItems(ui.Center).Gap(vm.GapSmall).Role(ui.RoleStatus).Label(loc.H(i18n.MoveReasonPeersUnknown)).Children(func() {
					kit.Spinner(c, tokens.StateIconSize)
					kit.Text(c, loc.H(i18n.MoveReasonPeersUnknown), tokens.FieldHelp).TextColor(env.P.TextSecondary)
				})
				return
			}
			if !online {
				kit.Text(c, loc.H(i18n.MoveReasonNoDevice), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
			}
			if len(choices) == 0 {
				return
			}
			for _, ch := range choices {
				on := m.sel[ch.ID] && ch.Online
				ui.Row(c.Key("dev-" + ch.ID)).AlignItems(ui.Center).Gap(vm.GapSmall).Children(func() {
					cb := kit.Checkbox(c, kit.CheckboxProps{Key: "check", Checked: &on, Label: ch.Label, AccessLabel: ch.Label + ", " + ch.Kind, Disabled: !ch.Online || m.busy})
					cb.Grow(1).Shrink(1).MinWidth(0)
					ui.Icon(c, ch.Icon).FontSize(tokens.StateIconSize).TextColor(env.P.TextSecondary).Shrink(0).AccessHidden(true)
					kit.Text(c, ch.Kind, tokens.CallCaption).TextColor(env.P.TextSecondary).Shrink(0).AccessHidden(true)
				})
				if ch.Online && !m.busy && on != m.sel[ch.ID] {
					m.sel[ch.ID], m.err = on, ""
				}
			}
		},
		Destination: func() {
			if m.err == "" {
				return
			}
			ui.Row(c.Key("move-error")).AlignItems(ui.Center).Gap(vm.GapSmall).Role(ui.RoleAlert).Label(m.err).TextColor(env.P.Danger).Children(func() {
				ui.Icon(c, kit.IconCircleAlert).FontSize(tokens.StateIconSize).Shrink(0)
				kit.Text(c, m.err, tokens.CallCaption).Shrink(1).MinWidth(0)
			})
		},
	})
	switch {
	case res.Close || res.Cancel:
		d.closeMove()
	case res.Confirm:
		d.submitMove(loc, targets)
	}
}

// submitMove asks the core to park the call and ring the chosen devices. The panel closes when the core accepted (the status
// notice above the content takes over); a refusal stays in the panel.
func (d *Dest) submitMove(loc i18n.Localizer, targets []string) {
	m := d.move
	if m == nil || m.busy || len(targets) == 0 {
		return
	}
	m.busy, m.err = true, ""
	d.svc.BeginHandoff(m.call, targets, func(err error) {
		m.busy = false
		if err != nil {
			m.err = vm.MoveErrorText(loc, err)
			if errors.Is(err, intents.RefusePeersStale) {
				m.fetchedAt = time.Time{} // the devices are checked again at once; Ring is pressed again after
			}
			return
		}
		if d.move == m {
			d.closeMove()
		}
	})
}

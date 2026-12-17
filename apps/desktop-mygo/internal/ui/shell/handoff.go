package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/vm"
)

// "Move to device" at the window level (ui-spec "Move to device"):
//   - handoffNotice: the status of this device's handoff, above the content of every destination. It has to outlive the call
//     card: once the call is parked it has ended here and its card goes; the outcome stays until the core drops it (linger).
//   - takeOver: an incoming handoff, drawn where the incoming banner of a SIP call is (under it when both exist), with the kit's
//     incoming card (guarded buttons, shared latch); its busy and lost states take the card's place.

// handoffNotice draws the source's status line (kit.Alert), with Cancel while the offer can still be withdrawn.
func (w *Window) handoffNotice(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	src, ok := w.snap.Handoff.Source.Get()
	if !ok {
		return
	}
	n := vm.SourceNotice(loc, src, w.snap.HandoffInputs)
	sp := vm.Space(env)
	ui.Column(c.Key("handoff-notice")).AlignSelf(ui.Stretch).Padding(sp.GapSmall, sp.Pad).Children(func() {
		kit.Alert(c, kit.AlertProps{Key: "handoff", Variant: n.Variant, Icon: n.Icon, Title: n.Title, Body: func() {
			if !n.Busy && !n.CanCancel {
				return
			}
			ui.Row(c.Key("handoff-actions")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
				if n.Busy {
					kit.Spinner(c, tokens.StateIconSize)
				}
				ui.Box(c.Key("handoff-gap")).Grow(1)
				if n.CanCancel && kit.Button(c, kit.ButtonProps{Key: "handoff-cancel", Label: n.CancelLabel, AccessLabel: n.CancelAccess,
					Variant: kit.VariantOutline, Size: kit.SizeSm}).Clicked() {
					w.CancelHandoff()
				}
			})
		}})
	})
}

// takeOver draws the incoming handoffs: ringing ones as an incoming card (Take over / Decline), the ones being taken over as a
// busy line, the lost ones as a short outcome (the core removes them after its linger).
func (w *Window) takeOver(c *ui.Context, env theme.Env, loc i18n.Localizer, width float32) {
	for _, in := range w.snap.Handoff.Incoming {
		v := vm.TakeOverOf(loc, in)
		id := in.ID
		switch {
		case v.Ringing:
			w.cardBuilds++
			p := v.Card
			p.Variant, p.Key, p.Width, p.Latch, p.NoOpen = kit.IncomingBanner, "handoff-"+id, width, &w.latch, true
			p.Rearm = w.handoffAttempts[id]
			p.TakeFocus = !c.FocusTakesText()
			r := kit.IncomingCallCard(c, p)
			switch {
			case r.Answer:
				w.core.AcceptHandoff(id, w.handoffDone(id))
			case r.Decline:
				w.core.DeclineHandoff(id, w.handoffDone(id))
			}
		case v.Busy, v.Outcome != "":
			sp := vm.Space(env)
			ui.Row(c.Key("handoff-state-"+id)).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(sp.GapSmall).Padding(sp.GapSmall, sp.Pad).
				Background(env.P.CallRingingSoft).Role(ui.RoleStatus).Label(v.Text + " " + v.Outcome).Children(func() {
				if v.Busy {
					kit.Spinner(c, tokens.StateIconSize)
					kit.Text(c, v.Text, tokens.CallState).TextColor(env.P.CallRinging).Grow(1).MinWidth(0).SingleLine()
					return
				}
				ui.Icon(c, kit.IconInfo).FontSize(tokens.StateIconSize).TextColor(env.P.TextSecondary).Shrink(0)
				kit.Text(c, v.Outcome, tokens.CallState).TextColor(env.P.Text).Shrink(0)
				kit.Text(c, v.Text, tokens.CallState).TextColor(env.P.TextSecondary).Grow(1).MinWidth(0).SingleLine()
			})
		}
	}
}

// hostedTakeOver draws ringing incoming handoffs inside the quit confirmation dialog so they are never trapped behind it.
func (w *Window) hostedTakeOver(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	ww, _ := c.Size()
	for _, in := range w.snap.Handoff.Incoming {
		v := vm.TakeOverOf(loc, in)
		if !v.Ringing {
			continue
		}
		id := in.ID
		w.cardBuilds++
		p := v.Card
		p.Variant, p.Key, p.Latch, p.NoOpen = kit.IncomingPopup, "hosted-handoff-"+id, &w.latch, true
		if ww < hostedPopupMin {
			p.Variant = kit.IncomingBanner
		}
		p.Rearm = w.handoffAttempts[id]
		p.TakeFocus = !c.FocusTakesText()
		r := kit.IncomingCallCard(c, p)
		switch {
		case r.Answer:
			w.core.AcceptHandoff(id, w.handoffDone(id))
		case r.Decline:
			w.core.DeclineHandoff(id, w.handoffDone(id))
		}
	}
}

// handoffDone re-arms the takeover card after a refused request and shows why.
func (w *Window) handoffDone(id string) func(error) {
	return func(err error) {
		if err == nil {
			return
		}
		if w.handoffAttempts == nil {
			w.handoffAttempts = map[string]uint64{}
		}
		w.handoffAttempts[id]++
		w.localErr = domain.Some(domain.NewPresentableError(w.loc.H(i18n.TakeOver), vm.MoveErrorText(w.loc, err)))
	}
}

// popupHandoff is the incoming panel (PopupView) of the first incoming handoff: the takeover card in its popup form, with the
// same latch, re-arm and shortcuts as a ringing call's; Take over brings the main window forward, as Answer does.
func (w *Window) popupHandoff(c *ui.Context, s app.Snapshot, open func()) {
	for _, in := range s.Handoff.Incoming {
		v := vm.TakeOverOf(w.loc, in)
		if !v.Ringing {
			continue
		}
		id := in.ID
		p := v.Card
		p.Variant, p.Key, p.AppName, p.Latch = kit.IncomingPopup, "incoming-panel", w.name, &w.latch
		p.Rearm = w.handoffAttempts[id]
		p.TakeFocus = !c.FocusTakesText()
		r := kit.IncomingCallCard(c, p)
		answer, decline := kit.IncomingShortcuts(c, kit.IncomingShortcutProps{CallID: p.CallID, Rearm: p.Rearm, Latch: &w.latch, Mod: w.Mod()})
		switch {
		case r.Answer || answer:
			w.core.AcceptHandoff(id, w.handoffDone(id))
			if open != nil {
				open()
			}
		case r.Decline || decline:
			w.core.DeclineHandoff(id, w.handoffDone(id))
		case r.Open:
			if open != nil {
				open()
			}
		}
		return
	}
}

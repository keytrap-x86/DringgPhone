package shell

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/vm"
)

// RowOptions are the caller's choices for one call row.
type RowOptions struct {
	// Key identifies the row (the call's id).
	Key any
	// Selected marks the call the card shows.
	Selected bool
	// List draws the row as the row of a kit.RowList (the list chooses and activates it).
	List *kit.RowListRow
	// Width is the width the row gets.
	Width float32
	// OnTransfer is called when the row's Transfer action is chosen.
	OnTransfer func(id domain.CallID)
	// TransferOpener binds the Transfer quick button or its overflow trigger.
	TransferOpener *ui.Handle
}

func msDuration(ms int64) time.Duration { return time.Duration(ms) * time.Millisecond }

func (w *Window) rowMenu(id domain.CallID) *bool {
	m, ok := w.rowMenus[id]
	if !ok {
		m = new(bool)
		w.rowMenus[id] = m
	}
	return m
}

// CallRow draws one call as a row and acts on what the user did: every control passes the call's id (kit.CallRowProps.CallID),
// and the ones that answer, decline or hang up are the kit's guarded ones, re-armed after a failed attempt (Rearm). It reports
// the kit's result (Select: the row itself was pressed).
func (w *Window) CallRow(c *ui.Context, env theme.Env, f Frame, r present.CallRowPresentation, o RowOptions) kit.CallRowResult {
	src := domain.None[domain.CallID]()
	if cs, ok := w.snap.Consultation.Get(); ok {
		src = domain.Some(cs.Source)
	}
	row := vm.RowProps(vm.RowInput{Loc: w.loc, State: f.Snap.State, Row: r, Now: f.Now, ConsultSource: src, Selected: o.Selected})
	p := row.Props
	p.Key, p.Width, p.List, p.Rearm = o.Key, o.Width, o.List, w.Rearm(r.ID)
	p.Latch = &w.latch
	p.OverflowOpen = w.rowMenu(r.ID)
	for i, action := range row.Actions {
		if action == present.RowTransfer {
			p.Actions[i].Handle = o.TransferOpener
		}
	}
	if w.ringing() {
		*p.OverflowOpen = false // a popup takes the first press outside it: never one over the card of a ringing call
	}
	res := kit.CallRow(c, p)
	if res.ActionPressed && res.Action >= 0 && res.Action < len(row.Actions) {
		switch row.Actions[res.Action] {
		case present.RowAnswer:
			w.Answer(r.ID)
		case present.RowDecline, present.RowHangUp:
			w.HangUp(r.ID)
		case present.RowSwitchTo:
			w.SwitchTo(r.ID)
		case present.RowHold:
			w.ToggleHold(r.ID)
		case present.RowDismiss:
			w.DismissCall(r.ID)
		case present.RowTransfer:
			if o.OnTransfer != nil {
				o.OnTransfer(r.ID)
			}
		}
	}
	if res.DismissNotice {
		w.DismissTransferMessage(r.ID)
	}
	return res
}

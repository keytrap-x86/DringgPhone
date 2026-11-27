package calls

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/shell"
)

// Shortcuts: none of its own. The call shortcuts (mute, hold, keypad, transfer, next and previous call) are the window's: they work
// from every destination while a call is live and act on the call this destination's card shows when it is the current one
// (shell.CallControls), else on the one the docked bar shows. They never answer, decline or hang up (kit/doc.go, rule 11).
func (d *Dest) Shortcuts(kit.OS, i18n.Localizer) []shell.Shortcut { return nil }

// cycle gives the card to the next (or previous) live call.
func (d *Dest) cycle(loc i18n.Localizer, step int) {
	f := d.svc.Frame()
	var ids []domain.CallID
	for _, r := range d.rowsOf(loc, f) {
		if c := f.Snap.State.Calls[r.ID]; !c.IsEnded() {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	cur, _ := d.cardCall(f)
	at := 0
	for i, id := range ids {
		if id == cur.ID {
			at = i
		}
	}
	d.selected = domain.Some(ids[(at+step+len(ids))%len(ids)])
}

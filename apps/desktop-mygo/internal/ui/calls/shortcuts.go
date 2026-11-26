package calls

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
)

// Shortcuts are the keyboard shortcuts of the Calls destination (all new in this app, listed as such in the sheet): Mod+Shift+M
// mutes, Mod+Shift+H holds or resumes, Mod+Shift+K opens the in-call keypad, Mod+Shift+T opens the transfer panel, Mod+] and
// Mod+[ move the card to the next and the previous call. None of them answers, declines or hangs up: those keys would bypass
// the guard of the kit's call controls (kit/doc.go, rule 11).
func (d *Dest) Shortcuts(os kit.OS, loc i18n.Localizer) []shell.Shortcut {
	mod, modName := ui.Ctrl, "Ctrl"
	if os == kit.Darwin {
		mod, modName = ui.Super, "Cmd"
	}
	shift := uistr.T(loc, uistr.KeyCapShift)
	withCall := func(run func(f shell.Frame, call domain.CallInfo)) func() {
		return func() {
			f := d.svc.Frame()
			if c, ok := d.cardCall(f); ok && !c.IsEnded() {
				run(f, c)
			}
		}
	}
	return []shell.Shortcut{
		{Mods: mod | ui.Shift, Key: ui.KeyM, Caps: []string{modName, shift, "M"}, Label: uistr.T(loc, uistr.ShortcutMute), New: true,
			Run: withCall(func(_ shell.Frame, c domain.CallInfo) {
				if c.State == domain.CallActive {
					d.svc.ToggleMute(c.ID)
				}
			})},
		{Mods: mod | ui.Shift, Key: ui.KeyH, Caps: []string{modName, shift, "H"}, Label: uistr.T(loc, uistr.ShortcutHold), New: true,
			Run: withCall(func(_ shell.Frame, c domain.CallInfo) {
				if c.State == domain.CallActive {
					d.svc.ToggleHold(c.ID)
				}
			})},
		{Mods: mod | ui.Shift, Key: ui.KeyK, Caps: []string{modName, shift, "K"}, Label: uistr.T(loc, uistr.ShortcutKeypad), New: true,
			Run: withCall(func(f shell.Frame, c domain.CallInfo) {
				if present.DTMFTarget(f.Snap.State.AudioFocusCall()) == domain.Some(c.ID) {
					d.toggleKeypad(c.ID)
				}
			})},
		{Mods: mod | ui.Shift, Key: ui.KeyT, Caps: []string{modName, shift, "T"}, Label: uistr.T(loc, uistr.ShortcutTransfer), New: true,
			Run: withCall(func(f shell.Frame, c domain.CallInfo) {
				if c.State == domain.CallActive && d.svc.Consultation().IsNone() && present.CanStartTransfer(c.Transfer) {
					d.openTransfer(f, loc, c.ID)
				}
			})},
		{Mods: mod, Key: ui.KeyBracketRight, Caps: []string{modName, "]"}, Label: uistr.T(loc, uistr.ShortcutNextCall), New: true, Run: func() { d.cycle(loc, 1) }},
		{Mods: mod, Key: ui.KeyBracketLeft, Caps: []string{modName, "["}, Label: uistr.T(loc, uistr.ShortcutPreviousCall), New: true, Run: func() { d.cycle(loc, -1) }},
	}
}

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

package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
)

// digitKeys and letterKeys are the keys that type into the dial field with no text control focused (a Key per digit and letter).
// "*", "#" and "+" have no Key: observeText routes them from MyGo's text events instead.
var digitKeys = []ui.Key{ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

var letterKeys = []ui.Key{ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM,
	ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ}

// navKeys are the digits of the shortcuts Mod+1..4.
var navKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4}

// dialogOpen: a dialog holds the keyboard (kit.Dialog keeps the window's shortcuts waiting), so the typed-key routing waits too.
func (w *Window) dialogOpen() bool { return w.quitOpen || w.statusOpen || w.shortcutsOpen }

// shortcuts registers the window's keyboard shortcuts for this frame: the ones of the previous app (Mod+1..4, Mod+, Mod+L,
// Mod+Q, Escape, typed digits), the sheet and status keys, then the current destination's own. Keys never reach the guarded
// call controls: Answer, Decline and Hang up have no shortcut (kit/doc.go rule 11).
func (w *Window) shortcuts(c *ui.Context, loc i18n.Localizer) {
	mod := w.Mod()
	for i, d := range NavDests {
		d := d
		c.OnWindowShortcut(mod, navKeys[i], func() { w.Go(d) })
	}
	c.OnWindowShortcut(mod, ui.KeyComma, func() {
		if w.cur != DestSettings {
			w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
		}
	})
	c.OnWindowShortcut(mod, ui.KeyL, w.FocusDial)
	c.OnWindowShortcut(mod, ui.KeyQ, w.core.QuitConfirming)
	c.OnWindowShortcut(mod, ui.KeySlash, func() { w.shortcutsOpen = true })
	c.OnWindowShortcut(mod|ui.Shift, ui.KeyS, func() { w.statusOpen = !w.statusOpen })
	c.OnWindowShortcut(0, ui.KeyEscape, func() { w.dests[w.cur].Escape() })
	for _, s := range w.dests[w.cur].Shortcuts(w.os, loc) {
		if s.Run != nil {
			c.OnWindowShortcut(s.Mods, s.Key, s.Run)
		}
	}
	if w.dialogOpen() || c.FocusTakesText() {
		return
	}
	if c.Shortcut(ui.Shift, ui.KeySlash) {
		w.shortcutsOpen = true
	}
	for i, k := range digitKeys {
		if c.Shortcut(0, k) {
			w.typed(rune('0' + i))
		}
	}
	if w.cur == DestDial {
		for i, k := range letterKeys {
			if c.Shortcut(0, k) {
				w.typed(rune('a' + i))
			}
		}
	}
}

// observeText routes the characters that have no Key, "*", "#" and "+", typed while the focus is on something that takes no text
// (a button, a nav item, a pad key): MyGo has no window-level text event, but an element that observes its input (ObserveInput)
// sees the InputText events that come to the focus inside it, and the root is such an element. Digits and letters keep their per-key
// shortcuts (shortcuts above) because those work on every OS and layout where a Key exists; these three have no Key to bind (Shift+8
// is "*" only on some layouts), so the text event is the only way, and no key shortcut can type them twice.
//
// What this cannot do, from MyGo's documentation (InputText, ObserveInput) and verifiable only in a real window: on Linux the text
// comes only while the focus takes text, so there "*", "#" and "+" typed first still need the field to have the focus (a digit or
// letter typed before gives it the focus); and ObserveInput sees the text only while SOME element holds the focus, so after a click
// that left nothing focused (an empty area, a control that just went away) these three are not seen until something is focused
// again, while digits and letters (Shortcut, which needs no focus) still are.
func (w *Window) observeText(c *ui.Context, ev ui.InputEvent) {
	if ev.Kind != ui.InputText || w.dialogOpen() || c.FocusTakesText() {
		return
	}
	for _, r := range ev.Text {
		if r == '*' || r == '#' || r == '+' {
			w.typed(r)
		}
	}
}

// typed routes a digit, a letter or "*", "#", "+" typed with no text control focused: the current destination first (Dial types it
// into the field or sends it as a tone, Calls sends it to the keypad call), else a digit, "*" or "#" goes as a tone to the call on the speaker when
// the pad is in tones mode (UI-079, UI-183).
func (w *Window) typed(r rune) {
	if w.dests[w.cur].Typed(w.frame(), r) {
		return
	}
	if (r >= '0' && r <= '9' || r == '*' || r == '#') && w.PadSendsTones() {
		if t, ok := present.DTMFTarget(w.snap.State.AudioFocusCall()).Get(); ok {
			w.SendTones(t, string(r))
		}
	}
}

// ---- the shortcut sheet ----

func (w *Window) shortcutDialog(c *ui.Context, loc i18n.Localizer) {
	if !w.shortcutsOpen {
		_ = kit.Dialog(c, kit.DialogProps{Open: &w.shortcutsOpen, Key: "shortcuts"})
		return
	}
	mod, shift := w.ModName(), uistr.T(loc, uistr.KeyCapShift)
	enter, esc := uistr.T(loc, uistr.KeyCapEnter), uistr.T(loc, uistr.KeyCapEscape)
	groups := []kit.ShortcutGroup{
		{Title: uistr.T(loc, uistr.ShortcutsGroupNavigation), Items: []kit.Shortcut{
			{Keys: []string{mod, "1"}, Label: loc.T(i18n.TabDial)},
			{Keys: []string{mod, "2"}, Label: loc.T(i18n.TabCalls)},
			{Keys: []string{mod, "3"}, Label: loc.T(i18n.TabHistory)},
			{Keys: []string{mod, "4"}, Label: loc.T(i18n.TabContacts)},
			{Keys: []string{mod, ","}, Label: uistr.T(loc, uistr.ShortcutSettings)},
			{Keys: []string{mod, shift, "S"}, Label: uistr.T(loc, uistr.ShortcutStatus), New: true},
			{Keys: []string{mod, "/"}, Label: uistr.T(loc, uistr.ShortcutSheet), New: true},
			{Keys: []string{esc}, Label: uistr.T(loc, uistr.ShortcutEscape)},
			{Keys: []string{"Tab"}, Label: uistr.T(loc, uistr.ShortcutTab)},
			{Keys: []string{mod, "Q"}, Label: uistr.T(loc, uistr.ShortcutQuit)},
		}},
		{Title: uistr.T(loc, uistr.ShortcutsGroupDial), Items: []kit.Shortcut{
			{Keys: []string{mod, "L"}, Label: uistr.T(loc, uistr.ShortcutFocusDial)},
			{Keys: []string{"0-9"}, Label: uistr.T(loc, uistr.ShortcutType)},
			{Keys: []string{enter}, Label: uistr.T(loc, uistr.ShortcutEnterCall)},
		}},
	}
	var own []kit.Shortcut
	for _, d := range NavDests {
		for _, s := range w.dests[d].Shortcuts(w.os, loc) {
			own = append(own, kit.Shortcut{Keys: s.Caps, Label: s.Label, New: s.New})
		}
	}
	if len(own) > 0 {
		groups = append(groups, kit.ShortcutGroup{Title: loc.T(i18n.TabCalls), Items: own})
	}
	kit.Dialog(c, kit.DialogProps{
		Open: &w.shortcutsOpen, Key: "shortcuts", Variant: kit.DialogGeneric, Title: uistr.T(loc, uistr.ShortcutsTitle), CloseLabel: loc.T(i18n.Dismiss),
		Body: func() {
			kit.ShortcutSheet(c, kit.ShortcutSheetProps{Key: "sheet", Groups: groups, NewLabel: uistr.T(loc, uistr.ShortcutsNew)})
		},
	})
}

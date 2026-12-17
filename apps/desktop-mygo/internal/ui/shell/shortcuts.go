package shell

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/vm"
)

// digitKeys and letterKeys are the keys that type into the dial field with no text control focused (a Key per digit and letter).
// "*", "#" and "+" have no Key: observeText routes them from MyGo's text events instead.
var digitKeys = []ui.Key{ui.Key0, ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

var letterKeys = []ui.Key{ui.KeyA, ui.KeyB, ui.KeyC, ui.KeyD, ui.KeyE, ui.KeyF, ui.KeyG, ui.KeyH, ui.KeyI, ui.KeyJ, ui.KeyK, ui.KeyL, ui.KeyM,
	ui.KeyN, ui.KeyO, ui.KeyP, ui.KeyQ, ui.KeyR, ui.KeyS, ui.KeyT, ui.KeyU, ui.KeyV, ui.KeyW, ui.KeyX, ui.KeyY, ui.KeyZ}

// navKeys are the digits of the shortcuts Mod+1..3, one per item of the navigation.
var navKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3}

// dialogOpen: a dialog holds the keyboard (kit.Dialog keeps the window's shortcuts waiting), so the typed-key routing waits too.
func (w *Window) dialogOpen() bool { return w.quitOpen || w.statusOpen || w.shortcutsOpen }

// Chord is a key with its modifiers: what a shortcut is registered on.
type Chord struct {
	Mods ui.Modifiers
	Key  ui.Key
}

// SheetRow is one row of the shortcut sheet: the key caps, what they do, and the chord that is registered for them (nil for a row that
// only describes what the keyboard does: Tab, the digits that go to a field or are sent as tones).
type SheetRow struct {
	Group string
	Keys  []string
	Label string
	Chord *Chord
	// Plain: a character key, bound only while no text control has the focus (it types into the field otherwise).
	Plain bool
}

// sheetItem is a row with what runs on its chord. The table of the window (sheetItems) is the ONE place that says what is bound: the
// shortcuts are registered from it each frame and the sheet is drawn from it, so the sheet lists exactly what is bound now.
type sheetItem struct {
	SheetRow
	run func()
	// plain: registered as a plain key shortcut (c.Shortcut) that waits while a dialog is open or a text control has the focus; the
	// others are window shortcuts that always work (a dialog keeps them waiting itself).
	plain bool
}

func (it *sheetItem) chord(mods ui.Modifiers, key ui.Key) { it.Chord = &Chord{mods, key} }

// sheetItems are the shortcuts bound now, in the order of the sheet: the window's, the typing of the current destination, the call
// shortcuts (only while a call is live) and the current destination's own. Nothing of a destination that is not current is listed.
func (w *Window) sheetItems(loc i18n.Localizer) []sheetItem {
	mod, name := w.Mod(), w.ModName()
	shift := uistr.T(loc, uistr.KeyCapShift)
	enter, esc := uistr.T(loc, uistr.KeyCapEnter), uistr.T(loc, uistr.KeyCapEscape)
	nav := uistr.T(loc, uistr.ShortcutsGroupNavigation)
	var out []sheetItem
	add := func(group string, keys []string, label string, mods ui.Modifiers, key ui.Key, run func()) {
		it := sheetItem{SheetRow: SheetRow{Group: group, Keys: keys, Label: label}, run: run}
		if key != ui.KeyUnknown {
			it.chord(mods, key)
		}
		out = append(out, it)
	}
	for i, d := range NavDests {
		d := d
		title := w.dests[d].Title(loc)
		if d == DestDial {
			title = uistr.T(loc, uistr.NavPhone) // the phone item: the calls while there is one, else the dialler
		}
		add(nav, []string{name, string(rune('1' + i))}, title, mod, navKeys[i], func() { w.Go(w.navTarget(d)) })
	}
	add(nav, []string{name, ","}, uistr.T(loc, uistr.ShortcutSettings), mod, ui.KeyComma, func() {
		if w.cur != DestSettings {
			w.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings})
		}
	})
	add(nav, []string{name, shift, "S"}, uistr.T(loc, uistr.ShortcutStatus), mod|ui.Shift, ui.KeyS, w.toggleStatus)
	add(nav, []string{name, "/"}, uistr.T(loc, uistr.ShortcutSheet), mod, ui.KeySlash, w.openShortcuts)
	add(nav, []string{"?"}, uistr.T(loc, uistr.ShortcutSheet), ui.Shift, ui.KeySlash, w.openShortcuts)
	out[len(out)-1].plain = true // "?" is a character: it types into a field instead
	out[len(out)-1].Plain = true
	add(nav, []string{esc}, uistr.T(loc, uistr.ShortcutEscape), 0, ui.KeyEscape, func() { w.dests[w.cur].Escape() })
	add(nav, []string{"Tab"}, uistr.T(loc, uistr.ShortcutTab), 0, ui.KeyUnknown, nil)
	add(nav, []string{name, "Q"}, uistr.T(loc, uistr.ShortcutQuit), mod, ui.KeyQ, w.quit)

	dialGroup := loc.T(i18n.TabDial) // the group is named after the dialler (the pad and its field), one of the two screens of the phone item
	add(dialGroup, []string{name, "L"}, uistr.T(loc, uistr.ShortcutFocusDial), mod, ui.KeyL, w.FocusDial)
	tones := w.digitsAreTones()
	if w.cur == DestDial { // typing belongs to the number field only on Dial (letters too); the digit and Enter rows are Dial's
		// only the digit row that is true now: where the digits are sent as tones (a call holds the speaker, Tones mode) the Calls group
		// says so, and the number-field row would say the opposite; in "dial a new call" mode the digits go to the field
		if !tones {
			add(dialGroup, []string{"0-9"}, uistr.T(loc, uistr.ShortcutType), 0, ui.KeyUnknown, nil)
		}
		add(dialGroup, []string{enter}, uistr.T(loc, uistr.ShortcutEnterCall), 0, ui.KeyUnknown, nil)
	}
	if w.hasLiveCalls() {
		calls := uistr.T(loc, uistr.ShortcutsGroupCalls)
		for _, s := range w.callShortcuts(loc) {
			add(calls, s.Caps, s.Label, s.Mods, s.Key, s.Run)
		}
		// a digit typed outside a text field is a tone only in the one case the window decides (digitsAreTones)
		if tones {
			add(calls, []string{"0-9", "*", "#"}, uistr.T(loc, uistr.ShortcutTones), 0, ui.KeyUnknown, nil)
		}
	}
	own := w.dests[w.cur].Shortcuts(w.os, loc)
	has := func(m ui.Modifiers, k ui.Key) bool {
		for _, s := range own {
			if s.Mods == m && s.Key == k {
				return true
			}
		}
		return false
	}
	title := w.dests[w.cur].Title(loc)
	for _, s := range own {
		add(title, s.Caps, s.Label, s.Mods, s.Key, s.Run)
	}
	// Mod+F and Mod+N reach the optional interfaces of the destination (unless it binds them itself)
	if f, ok := w.dests[w.cur].(SearchFocuser); ok && !has(mod, ui.KeyF) {
		add(title, []string{name, "F"}, uistr.T(loc, uistr.ShortcutFind), mod, ui.KeyF, func() { f.FocusSearch() })
	}
	if n, ok := w.dests[w.cur].(Newer); ok && !has(mod, ui.KeyN) {
		add(title, []string{name, "N"}, uistr.T(loc, uistr.ShortcutNew), mod, ui.KeyN, func() { n.New() })
	}
	return out
}

// digitsAreTones: a digit, "*" or "#" typed with no text control focused is sent as a tone here and now: a call holds the speaker, the
// pad is in tones mode, and the current destination does not keep the key for itself (TonesTyper).
func (w *Window) digitsAreTones() bool {
	w.ensureSnap()
	pad := w.PadSendsTones()
	if t, ok := w.dests[w.cur].(TonesTyper); ok {
		return t.TypedAsTones(w.frame(), pad)
	}
	return pad
}

// SheetRows are the rows of the shortcut sheet as it would be drawn now (the current destination, the live calls, the pad mode).
func (w *Window) SheetRows() []SheetRow {
	w.ensureSnap()
	var out []SheetRow
	for _, it := range w.sheetItems(w.loc) {
		out = append(out, it.SheetRow)
	}
	return out
}

// Registered are the chords the last frame registered (window shortcuts and plain keys, not the typed digits and letters).
func (w *Window) Registered() []Chord { return append([]Chord(nil), w.chords...) }

// shortcuts registers the window's keyboard shortcuts for this frame from the table the sheet shows (sheetItems), then the typed-key
// routing. Keys never reach the guarded call controls: Answer, Decline and Hang up have no shortcut (kit/doc.go rule 11).
func (w *Window) shortcuts(c *ui.Context, loc i18n.Localizer) {
	w.chords = w.chords[:0]
	items := w.sheetItems(loc)
	typing := !(w.dialogOpen() || c.FocusTakesText())
	for _, it := range items {
		if it.Chord == nil || it.run == nil {
			continue
		}
		if it.plain {
			if typing && c.Shortcut(it.Chord.Mods, it.Chord.Key) {
				it.run()
			}
			if typing {
				w.chords = append(w.chords, *it.Chord)
			}
			continue
		}
		c.OnWindowShortcut(it.Chord.Mods, it.Chord.Key, it.run)
		w.chords = append(w.chords, *it.Chord)
	}
	if !typing {
		return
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
	// c.FocusTakesText() answers false outside a frame, which is where this callback runs: the value recorded by the frame is used
	w.observeInteraction(ev)
	if ev.Kind != ui.InputText || w.dialogOpen() || w.textFocus {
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
			w.KeyTone(r)
			w.SendTones(t, string(r))
			w.tone, w.toneAt = string(r), time.Time{} // timed by the frame's clock in toneLine
		}
	}
}

// ---- call shortcuts ----

// focusedCall is the call the call shortcuts act on: while the Calls destination is current, the call its card shows; from any
// other destination, the call the docked bar shows (the one on the speaker, else the first connected). A ringing or ended call is
// never one of them.
func (w *Window) focusedCall() (domain.CallInfo, bool) {
	s := w.snap.State
	if cc, ok := w.dests[w.cur].(CallControls); ok {
		if id, ok := cc.FocusedCall(w.Frame()); ok {
			if call, in := s.Calls[id]; in && !call.IsEnded() && call.State != domain.CallIncoming {
				return call, true
			}
		}
	}
	call, _, ok := vm.BarCall(s)
	return call, ok
}

// callShortcuts are Mod+Shift+M (mute), H (hold or resume), K (keypad), T (transfer) and Mod+] and Mod+[ (the next and the previous
// call). They act on the focused call (focusedCall). None of them answers, declines or hangs up: such a key would bypass the guard of
// the kit's call controls (kit/doc.go, rule 11). Keypad, transfer and the cycling belong to the Calls destination's panels, so from
// another destination they bring Calls forward first (asking the destination being left).
func (w *Window) callShortcuts(loc i18n.Localizer) []Shortcut {
	mod, name := w.Mod(), w.ModName()
	sh := uistr.T(loc, uistr.KeyCapShift)
	caps := func(rest ...string) []string { return append([]string{name}, rest...) }
	cc := func() CallControls { c, _ := w.dests[DestCalls].(CallControls); return c }
	onCalls := func(then func(CallControls)) {
		if c := cc(); c != nil {
			w.goThen(DestCalls, func() { then(c) })
		}
	}
	return []Shortcut{
		{Mods: mod | ui.Shift, Key: ui.KeyM, Caps: caps(sh, "M"), Label: uistr.T(loc, uistr.ShortcutMute), New: true, Run: func() {
			if c, ok := w.focusedCall(); ok && c.State == domain.CallActive {
				w.ToggleMute(c.ID)
			}
		}},
		{Mods: mod | ui.Shift, Key: ui.KeyH, Caps: caps(sh, "H"), Label: uistr.T(loc, uistr.ShortcutHold), New: true, Run: func() {
			if c, ok := w.focusedCall(); ok && c.State == domain.CallActive {
				w.ToggleHold(c.ID)
			}
		}},
		{Mods: mod | ui.Shift, Key: ui.KeyK, Caps: caps(sh, "K"), Label: uistr.T(loc, uistr.ShortcutKeypad), New: true, Run: func() {
			if c, ok := w.focusedCall(); ok && present.DTMFTarget(w.snap.State.AudioFocusCall()) == domain.Some(c.ID) {
				onCalls(func(k CallControls) { k.ToggleKeypad(c.ID) })
			}
		}},
		{Mods: mod | ui.Shift, Key: ui.KeyT, Caps: caps(sh, "T"), Label: uistr.T(loc, uistr.ShortcutTransfer), New: true, Run: func() {
			if c, ok := w.focusedCall(); ok && c.State == domain.CallActive && w.snap.Consultation.IsNone() && present.CanStartTransfer(c.Transfer) {
				onCalls(func(k CallControls) { k.OpenTransfer(c.ID) })
			}
		}},
		{Mods: mod, Key: ui.KeyBracketRight, Caps: caps("]"), Label: uistr.T(loc, uistr.ShortcutNextCall), New: true, Run: func() {
			onCalls(func(k CallControls) { k.Cycle(1) })
		}},
		{Mods: mod, Key: ui.KeyBracketLeft, Caps: caps("["), Label: uistr.T(loc, uistr.ShortcutPreviousCall), New: true, Run: func() {
			onCalls(func(k CallControls) { k.Cycle(-1) })
		}},
	}
}

// ---- the shortcut sheet ----

func (w *Window) shortcutDialog(c *ui.Context, loc i18n.Localizer) {
	if !w.shortcutsOpen {
		_ = kit.Dialog(c, kit.DialogProps{Open: &w.shortcutsOpen, Key: "shortcuts"})
		return
	}
	var groups []kit.ShortcutGroup
	for _, it := range w.sheetItems(loc) {
		if n := len(groups); n == 0 || groups[n-1].Title != it.Group {
			groups = append(groups, kit.ShortcutGroup{Title: it.Group})
		}
		g := &groups[len(groups)-1]
		g.Items = append(g.Items, kit.Shortcut{Keys: it.Keys, Label: it.Label})
	}
	kit.Dialog(c, kit.DialogProps{
		Open: &w.shortcutsOpen, Key: "shortcuts", Variant: kit.DialogGeneric, Title: uistr.T(loc, uistr.ShortcutsTitle), CloseLabel: loc.T(i18n.Dismiss),
		Body: func() {
			kit.ShortcutSheet(c, kit.ShortcutSheetProps{Key: "sheet", Groups: groups, AccessLabel: uistr.T(loc, uistr.ShortcutsTitle)})
		},
	})
}

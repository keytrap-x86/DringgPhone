package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/kit/kittest"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// The shortcut sheet lists exactly what is bound now: its rows come from the table the shortcuts are registered from, so for every
// destination and call state the chords of the sheet are the chords the frame registered, no more and no fewer.

var allDests = []shell.DestID{shell.DestDial, shell.DestCalls, shell.DestHistory, shell.DestContacts, shell.DestSettings}

func chordsOf(rows []shell.SheetRow) (out []shell.Chord) {
	for _, r := range rows {
		if r.Chord != nil && !r.Plain {
			out = append(out, *r.Chord)
		}
	}
	return out
}

func sameChords(a, b []shell.Chord) bool {
	key := func(c shell.Chord) string { return fmt.Sprint(c.Mods, "/", c.Key) }
	var x, y []string
	for _, c := range a {
		x = append(x, key(c))
	}
	for _, c := range b {
		y = append(y, key(c))
	}
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func hasRow(rows []shell.SheetRow, label string) bool {
	for _, r := range rows {
		if r.Label == label {
			return true
		}
	}
	return false
}

func TestSheetListsExactlyWhatIsBound(t *testing.T) {
	for _, d := range allDests {
		for _, live := range []bool{false, true} {
			for _, lang := range []string{"en", "fr"} {
				if d == shell.DestCalls && !live {
					continue // Calls with no call is not a screen the user can be on: the window shows the dialler
				}
				t.Run(fmt.Sprintf("dest%d-live=%v-%s", d, live, lang), func(t *testing.T) {
					w := newWin(t, uitest.Options{W: 1040, H: 900, Lang: lang})
					a := w.office()
					if live {
						w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
						w.Settle()
					}
					w.at(d)
					w.Step()
					rows := w.Win.SheetRows()
					// the window shortcuts: exactly the ones registered. A character key ("?") is registered only while no text control
					// has the focus, so it is checked apart (the number field of Dial has it here).
					var registered []shell.Chord
					for _, c := range w.Win.Registered() {
						if c != (shell.Chord{Mods: ui.Shift, Key: ui.KeySlash}) {
							registered = append(registered, c)
						}
					}
					if got := chordsOf(rows); !sameChords(got, registered) {
						t.Errorf("the sheet lists %v but the frame registered %v", got, registered)
					}
					loc := w.loc
					calls := uistr.T(loc, uistr.ShortcutsGroupCalls)
					inCalls := false
					for _, r := range rows {
						inCalls = inCalls || r.Group == calls
					}
					if inCalls != live {
						t.Errorf("the Calls group is listed=%v with a live call=%v", inCalls, live)
					}
					if !hasRow(rows, uistr.T(loc, uistr.ShortcutSheet)) {
						t.Errorf("no row for the sheet's own shortcuts")
					}
					questionMark := false
					for _, r := range rows {
						questionMark = questionMark || (len(r.Keys) == 1 && r.Keys[0] == "?")
					}
					if !questionMark {
						t.Errorf("? is bound and not listed")
					}
					// the digits row: only where a digit does what the row says
					typeRow := hasRow(rows, uistr.T(loc, uistr.ShortcutType))
					if typeRow != (d == shell.DestDial && !live) { // with a call in Tones mode the digits are tones: that row says so instead

						t.Errorf("the 0-9 row of the number field is listed=%v on dest %d", typeRow, d)
					}
					// what a digit really does, with no text control focused (a click on empty space takes the focus off the field)
					w.TT.ClickAt(1030, 890)
					w.Step()
					w.Key(0, ui.Key5)
					sent := len(w.tones()) > 0
					listed := hasRow(rows, uistr.T(loc, uistr.ShortcutTones))
					if listed != sent {
						t.Errorf("tones row listed=%v, a typed 5 sent a tone=%v (asked %v)", listed, sent, w.Fake.Asked())
					}
					if d == shell.DestDial && !live && w.dialText() != "5" {
						t.Errorf("a typed digit did not reach the number field of Dial: %q", w.dialText())
					}
					// no "New" tag anywhere in the sheet, and no row of a destination that is not current
					w.Key(ui.Super, ui.KeySlash)
					w.Settle()
					for _, s := range w.TT.Texts() {
						if s == uistr.T(loc, uistr.ShortcutsNew) {
							t.Errorf("a New marker is drawn: %v", w.TT.Texts())
						}
					}
					if w.Win.Current() != d {
						return
					}
					kittest.Snapshot(t, w.TT, fmt.Sprintf("shortcut-sheet-dest%d-live=%v-%s", d, live, lang))
				})
			}
		}
	}
}

// Digits during a call: the rows follow the rule (a tone only when a call holds the speaker in Tones mode; never on Contacts, never with
// the transfer panel open; in Dial mode the digits go to the field).
func TestSheetTonesRowFollowsTheRule(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 900})
	a := w.office()
	w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	w.Settle()
	tones := uistr.T(w.loc, uistr.ShortcutTones)
	field := uistr.T(w.loc, uistr.ShortcutType)
	for _, d := range allDests {
		w.at(d)
		rows := w.Win.SheetRows()
		want := d != shell.DestContacts
		if hasRow(rows, tones) != want {
			t.Errorf("dest %d with a call in Tones mode: tones row=%v, want %v", d, hasRow(rows, tones), want)
		}
		if hasRow(rows, field) {
			t.Errorf("dest %d: the number-field row is listed=%v", d, hasRow(rows, field))
		}
	}
	// the user chose Dial mode: digits go to the field on Dial, and are no tones anywhere
	w.Win.SetPadMode(intents.PadDial)
	w.at(shell.DestDial)
	rows := w.Win.SheetRows()
	if hasRow(rows, tones) {
		t.Errorf("a tones row in Dial mode")
	}
	if !strings.Contains(fmt.Sprint(rows), uistr.T(w.loc, uistr.ShortcutType)) {
		t.Errorf("no number-field row on Dial in Dial mode: %v", rows)
	}
}

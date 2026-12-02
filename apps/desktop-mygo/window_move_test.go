package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// ---- a move that waits for a save ----

// saving opens the account form of Settings, fills it and presses Save: the save is in flight (no lane has run).
func (w *win) saving() {
	w.T.Helper()
	w.office()
	w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
	w.Settle()
	w.Click(w.loc.T(i18n.AddAccountEllipsis))
	w.Type("carol")
	w.Key(0, ui.KeyTab)
	w.Type("sip.example.net")
	w.Key(0, ui.KeyTab)
	w.Type("a-password")
	w.Click(w.loc.T(i18n.Save))
	if w.Fake.Pending() == 0 {
		w.T.Fatalf("the save is not in flight: %v", w.TT.Texts())
	}
}

// moveLine is the visible line that says a move waits for the save, and its Cancel, as they are on screen (bounds, not the text of the
// accessibility tree, which also holds labels).
func (w *win) moveLine(dest string) (line, cancel bool) {
	text := w.loc.T(i18n.Saving) + " " // "Saving…" then the destination
	_ = text
	for _, s := range savingThen(w.loc, dest) {
		if r, ok := w.TT.Find(s); ok && r.W > 0 && r.H > 0 {
			line = true
		}
	}
	return line, len(w.buttons(cancelMove(w.loc, dest))) == 1
}

func savingThen(loc i18n.Localizer, dest string) []string {
	if loc.T(i18n.Cancel) == "Cancel" {
		return []string{"Saving… then " + dest}
	}
	return []string{"Enregistrement… puis " + dest}
}

func cancelMove(loc i18n.Localizer, dest string) string {
	if loc.T(i18n.Cancel) == "Cancel" {
		return "Cancel the move to " + dest
	}
	return "Annuler le passage à " + dest
}

func TestMoveWaitingForASaveIsShownAndCanBeCancelled(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, size := range [][2]int{{1040, 700}, {360, 640}} {
			t.Run(fmt.Sprintf("%s-%d", lang, size[0]), func(t *testing.T) {
				w := newWin(t, uitest.Options{W: size[0], H: size[1], Lang: lang})
				w.saving()
				hist := w.loc.T(i18n.TabHistory)
				w.Click(hist)
				w.Elapse(300)
				if w.Win.Current() != shell.DestSettings {
					t.Fatalf("left Settings while the save is in flight: %v", w.Win.Current())
				}
				line, cancel := w.moveLine(hist)
				if !line || !cancel {
					t.Fatalf("no visible line (%v) or no Cancel (%v) for the move: %v", line, cancel, w.TT.Texts())
				}
				kittest.Snapshot(t, w.TT, fmt.Sprintf("window-move-waiting-%s-%d", lang, size[0]))
				// Cancel drops the move: the save ends, the window stays
				w.clickAt(cancelMove(w.loc, hist))
				if line, cancel = w.moveLine(hist); line || cancel {
					t.Fatalf("the line is still there after Cancel: %v", w.TT.Texts())
				}
				w.Fake.Settle()
				w.Settle()
				if w.Win.Current() != shell.DestSettings {
					t.Fatalf("a cancelled move happened after the save: at %v", w.Win.Current())
				}
				if len(w.Fake.Rig.Store.State().Profiles) != 2 {
					t.Fatalf("the save did not complete (profiles %d)", len(w.Fake.Rig.Store.State().Profiles))
				}
			})
		}
	}
}

func TestMoveWaitingForASaveHappensWhenNothingElseWasDone(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 700})
	w.saving()
	w.Click(w.loc.T(i18n.TabHistory))
	w.Elapse(300)
	w.Settle()
	if w.Win.Current() != shell.DestHistory {
		t.Fatalf("the move did not follow the save: at %v", w.Win.Current())
	}
}

// The gesture that asked for the move (the release of the click, the key-up of Mod+2, the held Mod key) is not an interaction with
// Settings: the line stays. A press, a key or a click on Settings after it drops the move for good.
func TestMoveWaitingForASaveSurvivesItsOwnGestureAndDiesOnInteraction(t *testing.T) {
	ask := map[string]func(w *win){
		"nav click": func(w *win) { w.Click(w.loc.T(i18n.TabHistory)) },
		"Mod+2":     func(w *win) { w.Key(ui.Super, ui.Key2) },
	}
	touch := map[string]func(w *win){
		"a pane of the list": func(w *win) { w.Click(present.SettingsPaneAudio.Title(w.loc)) },
		"a key":              func(w *win) { w.Key(0, ui.KeyTab) },
		"a click":            func(w *win) { w.TT.ClickAt(700, 300); w.Step() },
	}
	for an, askf := range ask {
		t.Run(an+" stays", func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 1040, H: 700})
			w.saving()
			askf(w)
			w.TT.KeyUp(ui.Key2) // the release of the key of the gesture
			w.Elapse(300)
			if line, cancel := w.moveLine(w.loc.T(i18n.TabHistory)); !line || !cancel {
				t.Fatalf("the gesture that asked cancelled its own move: line %v, cancel %v: %v", line, cancel, w.TT.Texts())
			}
			w.Settle()
			if w.Win.Current() != shell.DestHistory {
				t.Fatalf("the move did not follow the save: at %v", w.Win.Current())
			}
		})
		for tn, touchf := range touch {
			t.Run(an+" then "+tn, func(t *testing.T) {
				w := newWin(t, uitest.Options{W: 1040, H: 700})
				w.saving()
				askf(w)
				w.Elapse(300)
				touchf(w)
				w.Elapse(300)
				w.Settle()
				if w.Win.Current() != shell.DestSettings {
					t.Fatalf("navigated to %v after the user touched Settings", w.Win.Current())
				}
				if line, _ := w.moveLine(w.loc.T(i18n.TabHistory)); line {
					t.Fatalf("the line outlived the interaction: %v", w.TT.Texts())
				}
			})
		}
	}
}

// ---- a move that was held back while a call rings ----

// A destination's discard question never pops up over a ringing call, and it does not wait for the call to end either (it would
// appear out of context): the move is dropped, a short notice says why, and the form is still there.
func TestMoveAskedWhileACallRingsIsDroppedWithANotice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, k := range dirtyKinds {
			for _, size := range [][2]int{{1040, 800}, {360, 640}} {
				t.Run(fmt.Sprintf("%s-%s-%d", lang, k.name, size[0]), func(t *testing.T) {
					w := newWin(t, uitest.Options{W: size[0], H: size[1], Lang: lang})
					a := w.office()
					w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
					w.Settle()
					k.open(w)
					w.Fake.Incoming(21, a, uitest.Bob)
					w.Settle()
					notice := heldNotice(w.loc)
					if w.Has(notice) {
						t.Fatalf("the notice is there before anything was asked")
					}
					w.Click(w.loc.T(i18n.TabHistory))
					w.Elapse(300)
					if w.Win.Current() != k.dest || len(w.buttons(k.discard(w.loc))) != 0 {
						t.Fatalf("at %v with the question shown (%d) over a ringing call", w.Win.Current(), len(w.buttons(k.discard(w.loc))))
					}
					if r, ok := w.TT.Find(notice); !ok || r.W <= 0 {
						t.Fatalf("no notice %q: %v", notice, w.TT.Texts())
					}
					kittest.Snapshot(t, w.TT, fmt.Sprintf("window-move-held-%s-%s-%d", lang, k.name, size[0]))
					// the call ends: nothing pops up, nothing moves, the form is intact
					w.Fake.End(21, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
					w.Settle()
					if len(w.buttons(k.discard(w.loc))) != 0 || len(w.buttons(k.keep(w.loc))) != 0 {
						t.Fatalf("the held question popped up after the call: %v", w.TT.Texts())
					}
					if w.Win.Current() != k.dest || !k.has(w) {
						t.Fatalf("after the call: at %v, text kept %v", w.Win.Current(), k.has(w))
					}
					// and the notice goes away by itself
					w.Elapse(6000)
					if w.Has(notice) {
						t.Fatalf("the notice never goes away")
					}
				})
			}
		}
	}
}

func heldNotice(loc i18n.Localizer) string {
	if loc.T(i18n.Cancel) == "Cancel" {
		return "Finish or decline the call first."
	}
	return "Terminez ou refusez d’abord l’appel."
}

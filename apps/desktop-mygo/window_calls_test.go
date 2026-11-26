package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func (w *win) bob() (answer, decline string) {
	return w.loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand")), w.loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Bob Durand"))
}

func (w *win) history(rows ...domain.HistoryEntry) {
	w.Fake.Rig.Engine.SetHistory(rows)
}

func histRows(w *win) []domain.HistoryEntry {
	at := func(secs int64) domain.Option[domain.Timestamp] {
		return domain.Some(domain.Timestamp(w.Fake.Now().Millis() - secs*1000))
	}
	return []domain.HistoryEntry{
		{ID: 1, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: at(3600), RemoteURI: "sip:602@sip.example.org", RemoteDisplay: "Alice Martin", DurationSecs: 60},
		{ID: 2, Direction: domain.DirectionIncoming, Missed: true, StartedAt: at(7200), RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont"},
	}
}

// question is a destination-owned dialog that can be open when a call starts to ring.
type question struct {
	name string
	// open brings the destination to the dialog; shown says whether it is on screen.
	open  func(w *win)
	shown func(w *win) bool
	// kept says the safe answer was taken: what the dialog would have destroyed is still there (read once the call is over, when the
	// destination is on screen again, or from the model).
	kept func(w *win) bool
}

// contactCount is the size of the address book, read through the core's lane.
func (w *win) contactCount() int {
	n := -1
	w.core.ContactsSearch("", func(l []ccontacts.Contact) { n = len(l) })
	w.Fake.Settle()
	return n
}

func questions() []question {
	return []question{
		{name: "history-clear",
			open: func(w *win) {
				w.history(histRows(w)...)
				w.at(shell.DestHistory)
				w.Click(w.loc.T(i18n.ClearHistoryEllipsis))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return w.Has(w.loc.T(i18n.ClearCallHistoryQuestion)) },
			kept:  func(w *win) bool { n, _ := w.Fake.Rig.Engine.HistoryCount(); return n == 2 },
		},
		{name: "contacts-delete",
			open: func(w *win) {
				w.Fake.SetContacts(ccontacts.ContactDraft{Name: "Alice Martin", Address: "602"}, ccontacts.ContactDraft{Name: "Bob Durand", Address: "710"})
				w.at(shell.DestContacts)
				w.Click("Alice Martin, 602")
				w.Click(w.loc.Tr(i18n.ContactDeleteNamed, i18n.A("name", "Alice Martin")))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return w.Has(w.loc.Tr(i18n.ContactDeleteConfirm, i18n.A("name", "Alice Martin"))) },
			kept:  func(w *win) bool { return w.contactCount() == 2 },
		},
		{name: "contacts-discard",
			open: func(w *win) {
				w.at(shell.DestContacts)
				w.Click(w.loc.T(i18n.ContactAdd))
				w.Type("Zed Zorro")
				w.Click(w.loc.T(i18n.Cancel))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return len(w.buttons("Keep editing")) == 1 },
			kept:  func(w *win) bool { return fieldHolds(w, "Zed Zorro") },
		},
		{name: "settings-delete",
			open: func(w *win) {
				w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
				w.Settle()
				w.Click(w.loc.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return w.Has(w.loc.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) },
			kept:  func(w *win) bool { return len(w.Fake.Rig.Store.State().Profiles) == 1 },
		},
		{name: "settings-discard",
			open: func(w *win) {
				w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
				w.Settle()
				w.Click(w.loc.T(i18n.AddAccountEllipsis))
				w.Type("alice")
				w.Click(w.loc.T(i18n.Cancel))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return len(w.buttons("Keep editing")) == 1 },
			kept:  func(w *win) bool { return fieldHolds(w, "alice") },
		},
	}
}

func containsPrefix(texts []string, p string) bool {
	for _, t := range texts {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// A call that starts to ring while a question of History, Contacts or Settings is open (a deletion, the clearing of the history, the
// discarding of a form) leaves Answer and Decline present exactly once, clickable and reachable by Tab; the question is closed and
// took its safe answer.
func TestIncomingCallIsNeverHiddenByADestinationQuestion(t *testing.T) {
	for _, q := range questions() {
		for _, width := range []int{360, 1040} {
			for _, solo := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s-%d-solo=%v", q.name, width, solo), func(t *testing.T) {
					w := newWin(t, uitest.Options{W: width, H: 800})
					a := w.office()
					if !solo {
						w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
						w.Settle()
					}
					q.open(w)
					if !q.shown(w) {
						t.Fatalf("the question did not open: %v", w.TT.Texts())
					}
					w.Fake.Incoming(21, a, uitest.Bob)
					w.Settle()
					w.Settle()
					answer, decline := w.bob()
					for _, n := range []string{answer, decline} {
						if got := w.buttons(n); len(got) != 1 {
							t.Fatalf("%q: %d buttons (want exactly one): %v", n, len(got), w.TT.Texts())
						}
					}
					if q.shown(w) {
						t.Errorf("the question is still open over the ringing call")
					}
					if !w.tabTo(decline, 60) || !w.tabTo(answer, 60) {
						t.Errorf("Answer and Decline are not both reachable by Tab")
					}
					w.Click(decline)
					if !slices.Contains(w.Fake.Asked(), "hangup 21") {
						t.Fatalf("Decline asked %v", w.Fake.Asked())
					}
					// the call is over: the destination is back, with what the question guarded
					w.Fake.End(21, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
					w.Settle()
					if !q.kept(w) || q.shown(w) {
						t.Errorf("after the call: kept=%v, question shown=%v: %v", q.kept(w), q.shown(w), w.TT.Texts())
					}
				})
			}
		}
	}
}

// With a call ringing no question of these destinations is opened (it would cover the card); the one a navigation asks of a form
// with unsaved changes is dropped with a notice (it used to wait and pop up out of context once the call was over; changed on
// purpose, see window_move_test.go), and asked afresh when the user asks again.
func TestQuestionsAreHeldBackWhileACallRings(t *testing.T) {
	t.Run("clear history", func(t *testing.T) {
		w := newWin(t, uitest.Options{W: 1040, H: 800})
		a := w.office()
		w.history(histRows(w)...)
		w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
		w.at(shell.DestHistory)
		w.Fake.Incoming(21, a, uitest.Bob)
		w.Settle()
		w.Click(w.loc.T(i18n.ClearHistoryEllipsis))
		w.Elapse(300)
		if w.Has(w.loc.T(i18n.ClearCallHistoryQuestion)) {
			t.Fatal("the clear question opened over a ringing call")
		}
		answer, decline := w.bob()
		if len(w.buttons(answer)) != 1 || len(w.buttons(decline)) != 1 {
			t.Fatalf("Answer/Decline: %v", w.TT.Texts())
		}
	})
	for _, q := range questions() {
		if q.name != "contacts-delete" && q.name != "settings-delete" {
			continue
		}
		t.Run("delete while ringing "+q.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 1040, H: 800})
			a := w.office()
			w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			w.Settle()
			w.Fake.Incoming(21, a, uitest.Bob)
			w.Settle()
			q.open(w) // clicks Delete over the ringing call
			if q.shown(w) {
				t.Fatal("the deletion question opened over a ringing call")
			}
			answer, decline := w.bob()
			if len(w.buttons(answer)) != 1 || len(w.buttons(decline)) != 1 {
				t.Fatalf("Answer/Decline: %v", w.TT.Texts())
			}
		})
	}
	for _, k := range dirtyKinds {
		t.Run("leave "+k.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 1040, H: 800})
			a := w.office()
			w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			w.Settle()
			k.open(w)
			w.Fake.Incoming(21, a, uitest.Bob)
			w.Settle()
			w.Click(w.loc.T(i18n.TabHistory))
			w.Settle()
			answer, decline := w.bob()
			if w.Win.Current() != k.dest || len(w.buttons(k.discard(w.loc))) != 0 {
				t.Fatalf("at %v with the question shown (%d) over a ringing call", w.Win.Current(), len(w.buttons(k.discard(w.loc))))
			}
			if len(w.buttons(answer)) != 1 || len(w.buttons(decline)) != 1 {
				t.Fatalf("Answer/Decline: %v", w.TT.Texts())
			}
			// the call is over: the move was dropped when it was asked (a notice said why), so the question does NOT come up out of
			// context now; the form is intact and the user asks again (TestMoveAskedWhileACallRingsIsDroppedWithANotice)
			w.Fake.End(21, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
			w.Settle()
			if len(w.buttons(k.discard(w.loc))) != 0 || w.Win.Current() != k.dest || !k.has(w) {
				t.Fatalf("after the call: question %d, at %v, text kept %v: %v", len(w.buttons(k.discard(w.loc))), w.Win.Current(), k.has(w), w.TT.Texts())
			}
			w.Click(w.loc.T(i18n.TabHistory)) // asked again, the question is now asked at once, and Keep editing keeps the form
			w.Settle()
			if len(w.buttons(k.discard(w.loc))) != 1 {
				t.Fatalf("no question when asked again: %v", w.TT.Texts())
			}
			w.Click(k.keep(w.loc))
			w.Settle()
			if w.Win.Current() != k.dest || !k.has(w) {
				t.Fatalf("Keep editing: at %v, text %v", w.Win.Current(), k.has(w))
			}
		})
	}
}

// ---- typed digits during a live call ----

func (w *win) tones() (out []string) {
	for _, s := range w.Fake.Asked() {
		if strings.HasPrefix(s, "dtmf") {
			out = append(out, s)
		}
	}
	return out
}

// Typed digits on each destination during a live call (the call holds the speaker, keys in Tones mode):
//   - Contacts never sends a tone (UI-080, UI-183), neither with the list focused nor from a field;
//   - History sends the tone when no field has the keyboard (spec 7.1 row 11: "elsewhere"), never from its search field and not
//     while its "Clear history" question is open;
//   - Settings sends none (its Typed swallows every key by design: a digit must not leave for a call while a confirmation is open;
//     spec 7.1 row 11 and 7.3 disagree about it, see the report); none from a field of the account form either.
func TestTypedDigitsDuringALiveCall(t *testing.T) {
	setup := func(t *testing.T) *win {
		w := newWin(t, uitest.Options{W: 1040, H: 800})
		a := w.office()
		w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
		w.Settle()
		return w
	}
	t.Run("contacts list", func(t *testing.T) {
		w := setup(t)
		w.Fake.SetContacts(ccontacts.ContactDraft{Name: "Alice Martin", Address: "602"})
		w.at(shell.DestContacts)
		w.Key(0, ui.Key5)
		w.Key(0, ui.KeyTab)
		w.Type("#")
		w.Type("*")
		if got := w.tones(); len(got) != 0 {
			t.Fatalf("tones on Contacts: %v", got)
		}
	})
	t.Run("contacts fields", func(t *testing.T) {
		w := setup(t)
		w.at(shell.DestContacts)
		w.Click(w.loc.T(i18n.ContactsSearch))
		w.Type("12")
		w.Key(0, ui.Key5)
		w.Click(w.loc.T(i18n.ContactAdd))
		w.Type("5#*")
		w.Key(0, ui.Key7)
		if got := w.tones(); len(got) != 0 {
			t.Fatalf("tones from a field of Contacts: %v", got)
		}
	})
	t.Run("history list sends the tone", func(t *testing.T) {
		w := setup(t)
		w.history(histRows(w)...)
		w.at(shell.DestHistory)
		w.Key(0, ui.Key5)
		if got := w.tones(); !slices.Equal(got, []string{"dtmf 20 5"}) {
			t.Fatalf("tones on History: %v", got)
		}
		w.Key(0, ui.KeyTab) // something that takes no text has the focus: the root's text observer sees "#"
		w.Type("#")
		if got := w.tones(); !slices.Equal(got, []string{"dtmf 20 5", "dtmf 20 #"}) {
			t.Fatalf("tones on History after #: %v", got)
		}
	})
	t.Run("history field", func(t *testing.T) {
		w := setup(t)
		w.history(histRows(w)...)
		w.at(shell.DestHistory)
		w.Click("Search history")
		w.Type("12")
		w.Key(0, ui.Key5)
		w.Type("#")
		w.Type("+")
		if got := w.tones(); len(got) != 0 {
			t.Fatalf("tones from the search field of History: %v", got)
		}
	})
	t.Run("history question", func(t *testing.T) {
		w := setup(t)
		w.history(histRows(w)...)
		w.at(shell.DestHistory)
		w.Click(w.loc.T(i18n.ClearHistoryEllipsis))
		w.Elapse(300)
		w.Key(0, ui.Key5)
		w.Key(0, ui.KeyTab) // a button of the question has the focus: the text observer sees "#"
		w.Type("#")
		if got := w.tones(); len(got) != 0 {
			t.Fatalf("tones while the clear question is open: %v", got)
		}
	})
	t.Run("settings", func(t *testing.T) {
		w := setup(t)
		w.at(shell.DestSettings)
		// no field has the keyboard and no question is open: as on History, a digit is a tone (the one precise case)
		w.Key(0, ui.Key5)
		if got := w.tones(); !slices.Equal(got, []string{"dtmf 20 5"}) {
			t.Fatalf("no tone from Settings with no field focused: %v", got)
		}
		// the line that says it is VISIBLE (by its box: the accessibility tree also holds labels that are not drawn)
		sent := uistr.T(w.loc, uistr.ToneSent, i18n.A("tone", "5"))
		if r, ok := w.TT.Find(sent); !ok || r.W <= 0 || r.H <= 0 || r.Y < 0 || r.Y+r.H > 800 {
			t.Fatalf("the %q line is not on screen after a tone from Settings: %v %v", sent, r, w.TT.Texts())
		}
		w.Elapse(2000) // tokens.CopiedConfirmation later it is gone
		if r, ok := w.TT.Find(sent); ok && r.W > 0 {
			t.Fatalf("the tone line never goes away")
		}
		w.Key(0, ui.KeyTab)
		w.Type("#")
		w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
		w.Settle()
		w.Click(w.loc.T(i18n.AddAccountEllipsis))
		before := len(w.tones())
		w.Type("5#*")
		w.Key(0, ui.Key7)
		if got := w.tones(); len(got) != before {
			t.Fatalf("tones from a field of Settings: %v", got)
		}
	})
}

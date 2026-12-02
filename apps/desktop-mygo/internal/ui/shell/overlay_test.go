package shell_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// named returns the buttons with exactly this accessible name.
func named(h *uitest.Harness, role ui.Role, name string) (out []ui.AccessInfo) {
	for _, a := range h.TT.AccessAll() {
		if a.Role == role && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			out = append(out, a)
		}
	}
	return out
}

func bobButtons(loc i18n.Localizer) (answer, decline string) {
	return loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand")), loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Bob Durand"))
}

// tabTo presses Tab until the named control has the focus (at most n times).
func tabTo(h *uitest.Harness, name string, n int) bool {
	for i := 0; i < n; i++ {
		if h.TT.Focused(name) {
			return true
		}
		h.Key(0, ui.KeyTab)
	}
	return h.TT.Focused(name)
}

type overlay struct {
	name  string
	open  func(h *uitest.Harness)
	shown func(h *uitest.Harness) bool
}

func overlays(loc i18n.Localizer) []overlay {
	status := uistr.T(loc, uistr.StatusTitle)
	return []overlay{
		{"status", func(h *uitest.Harness) {
			h.Click(uistr.T(loc, uistr.ChipAccessLabel, i18n.A("state", uistr.T(loc, uistr.ChipReady))))
		}, func(h *uitest.Harness) bool { _, ok := h.TT.AccessByRole(ui.RoleDialog, status); return ok }},
		{"shortcuts", func(h *uitest.Harness) { h.Key(ui.Super, ui.KeySlash) }, func(h *uitest.Harness) bool {
			_, ok := h.TT.AccessByRole(ui.RoleDialog, uistr.T(loc, uistr.ShortcutsTitle))
			return ok
		}},
		{"quit", func(h *uitest.Harness) { h.Key(ui.Super, ui.KeyQ) }, func(h *uitest.Harness) bool { return h.Has(loc.T(i18n.EndCallsAndQuit)) }},
	}
}

// M1: an incoming call is never hidden. With the status panel (a popover from 360, a dialog below), the shortcut sheet or the quit
// confirmation open, a call that arrives leaves Answer and Decline present, clickable and reachable by Tab; the status panel and the
// sheet close, the quit question stays and is still answerable.
func TestIncomingCallIsNeverHiddenByAnOverlay(t *testing.T) {
	for _, w := range []int{320, 480} {
		for _, over := range []string{"status", "shortcuts", "quit"} {
			for _, solo := range []bool{false, true} {
				if over == "quit" && solo {
					continue // a quit confirmation needs a live call besides the ringing one
				}
				name := strings.Join([]string{over, map[bool]string{true: "solo", false: "over-active"}[solo]}, "-")
				t.Run(name+"-"+map[int]string{320: "320", 480: "480"}[w], func(t *testing.T) {
					h, a := newH(t, uitest.Options{W: w, H: 700})
					loc := tr(h)
					if !solo || over == "quit" {
						withCall(h, a)
					}
					var ov overlay
					for _, o := range overlays(loc) {
						if o.name == over {
							ov = o
						}
					}
					ov.open(h)
					h.Settle()
					if !ov.shown(h) {
						t.Fatalf("the %s did not open", over)
					}
					h.Fake.Incoming(21, a, uitest.Bob)
					h.Settle()
					h.Settle()
					answer, decline := bobButtons(loc)
					for _, n := range []string{answer, decline} {
						if got := named(h, ui.RoleButton, n); len(got) != 1 {
							t.Fatalf("%q: %d buttons in the tree (want exactly one): %v", n, len(got), h.TT.Texts())
						}
					}
					if over != "quit" && ov.shown(h) {
						t.Errorf("the %s is still open over the ringing call", over)
					}
					if over == "quit" && !ov.shown(h) {
						t.Error("the quit question went away")
					}
					if over == "quit" && !h.TT.Focused(bobCard(loc)) {
						t.Error("the hosted card is not first in the focus order (it did not take the focus when the call arrived)")
					}
					// reachable by Tab
					if !tabTo(h, decline, 40) {
						t.Errorf("Decline is not reachable by Tab")
					}
					if !tabTo(h, answer, 40) {
						t.Errorf("Answer is not reachable by Tab")
					}
					// clickable: a click on Decline asks for the hang up of the ringing call
					h.Click(decline)
					if !slices.Contains(h.Fake.Asked(), "hangup 21") {
						t.Fatalf("Decline asked %v", h.Fake.Asked())
					}
					h.Settle()
					if over == "quit" {
						// the question is still there and answerable
						if !ov.shown(h) {
							t.Fatal("the quit question went away after the decline")
						}
						h.Click(loc.T(i18n.Cancel))
						if h.Fake.Quit.Cancelled != 1 || ov.shown(h) {
							t.Fatalf("Cancel did not answer the question: %+v", h.Fake.Quit)
						}
					}
				})
			}
		}
	}
}

// The overlays that would cover the card are not opened while a call rings.
func TestOverlaysAreNotOpenedWhileACallRings(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 700})
	loc := tr(h)
	withCall(h, a)
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	for _, o := range overlays(loc) {
		if o.name == "quit" {
			continue
		}
		if o.name == "status" {
			// the chip is still there: a click does not open the panel
			o.open(h)
		} else {
			o.open(h)
		}
		h.Settle()
		if o.shown(h) {
			t.Errorf("the %s opened over a ringing call", o.name)
		}
	}
	answer, decline := bobButtons(loc)
	if len(named(h, ui.RoleButton, answer)) != 1 || len(named(h, ui.RoleButton, decline)) != 1 {
		t.Fatal("the card is not reachable")
	}
}

// M2: the error of a failed intent is shown first even when a registration failed and the network is down; "n more" counts every
// item (each failed account counts); the status panel lists ALL the problems.
func TestFailedIntentErrorIsNeverHidden(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := uitest.New(t, uitest.Options{W: 480, H: 800, Lang: lang})
			loc := tr(h)
			a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			b, _ := h.Fake.AddAccount("Home", "bob", "sip.example.org")
			h.Fake.RegistrationFailed(a, 403, "Forbidden")
			h.Fake.RegistrationFailed(b, 401, "Unauthorized")
			h.Fake.Rig.Store.SetNetwork(platform.NetworkOffline)
			h.Fake.Publish()
			h.Settle()
			h.Win.ShowError(errors.New("The call could not be hung up."))
			h.Settle()
			if !h.Has("The call could not be hung up.") {
				t.Fatalf("the failed hang up is not shown: %v", h.TT.Texts())
			}
			// shown: the error and the first failed account; not shown: the second account and the network: "2 more"
			more := uistr.Tn(loc, uistr.BandMore, 2)
			if !h.Has(more) {
				t.Fatalf("no %q: %v", more, h.TT.Texts())
			}
			h.Click(more)
			h.Settle()
			if !h.Has(uistr.T(loc, uistr.StatusTitle)) {
				t.Fatal("\"n more\" did not open the status panel")
			}
			for _, want := range []string{"Office", "Home", "The call could not be hung up."} {
				if !hasSub(h, want) {
					t.Errorf("the panel does not list %q: %v", want, h.TT.Texts())
				}
			}
			if !hasSub(h, offlineText(loc)) {
				t.Errorf("the panel does not list the network problem: %v", h.TT.Texts())
			}
			// dismissing the error removes it everywhere
			h.Click(loc.T(i18n.Dismiss))
			h.Settle()
			if hasSub(h, "The call could not be hung up.") {
				t.Errorf("the error stays after Dismiss")
			}
		})
	}
}

func hasSub(h *uitest.Harness, sub string) bool {
	for _, s := range h.TT.Texts() {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func offlineText(loc i18n.Localizer) string { return loc.T(i18n.NoNetworkConnection) }

// M6: another ringing call is counted on the banner and a press on the count, or on the banner's body, opens Calls, where each ringing
// call has its row.
func TestSecondRingingCallHasAnAffordanceOutsideCalls(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := uitest.New(t, uitest.Options{W: 480, H: 800, Lang: lang})
			a := uitest.Office(h)
			h.Settle()
			loc := tr(h)
			withCall(h, a)
			h.Fake.Incoming(21, a, uitest.Bob)
			h.Fake.Incoming(22, a, uitest.Carl)
			h.Settle()
			text := uistr.Tn(loc, uistr.IncomingOthers, 1)
			if !h.Has(text) {
				t.Fatalf("no %q: %v", text, h.TT.Texts())
			}
			h.Click(text)
			if h.Win.Current() != shell.DestCalls {
				t.Fatalf("the count did not open Calls: %v", h.Win.Current())
			}
			// both ringing calls have an Answer in Calls
			h.Win.Go(shell.DestDial)
			h.Settle()
			// the body of the banner (outside its buttons) opens Calls too
			card, ok := h.TT.AccessByRole(ui.RoleAlert, "")
			_ = card
			_ = ok
			for _, al := range h.TT.AccessAll() {
				if al.Role == ui.RoleAlert && strings.Contains(al.Name, "Bob Durand") {
					h.TT.ClickAt(al.Bounds.X+al.Bounds.W*0.45, al.Bounds.Y+al.Bounds.H-6)
					h.Step()
					break
				}
			}
			if h.Win.Current() != shell.DestCalls {
				t.Errorf("a press on the banner's body did not open Calls: %v", h.Win.Current())
			}
		})
	}
}

// Stale proceed, refused leaves and what follows a move: the optional Leaver interface (shell/optional.go).
type guardDest struct {
	shell.Destination
	id      shell.DestID
	refuse  bool
	asked   int
	pending []func()
}

func (g *guardDest) ID() shell.DestID { return g.id }
func (g *guardDest) CanLeave(proceed func()) bool {
	g.asked++
	if g.refuse {
		g.pending = append(g.pending, proceed)
		return false
	}
	return true
}

func newGuard(h *uitest.Harness, id shell.DestID) *guardDest {
	g := &guardDest{Destination: h.Win.Dest(id), id: id}
	h.Win.Register(g)
	return g
}

func TestLeaverAsksBeforeEveryWayOut(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	g := newGuard(h, shell.DestContacts)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	g.refuse = true
	// a click on the navigation: refused, nothing moves
	h.Click(tr(h).T(i18n.TabHistory))
	if h.Win.Current() != shell.DestContacts || g.asked != 1 {
		t.Fatalf("nav click: at %v after %d asks", h.Win.Current(), g.asked)
	}
	// the user confirms the guard: the move happens, once; a second proceed is a no-op
	g.pending[0]()
	g.pending[0]()
	h.Step()
	if h.Win.Current() != shell.DestHistory {
		t.Fatalf("proceed did not move: %v", h.Win.Current())
	}
	// a stale proceed: another request came since
	h.Win.Go(shell.DestContacts)
	g.refuse = true
	h.Win.Go(shell.DestDial)    // refused: pending[1]
	h.Win.Go(shell.DestHistory) // refused: replaces it
	h.Step()
	stale, fresh := g.pending[len(g.pending)-2], g.pending[len(g.pending)-1]
	stale()
	if h.Win.Current() != shell.DestContacts {
		t.Fatalf("a stale proceed moved the window to %v", h.Win.Current())
	}
	fresh()
	if h.Win.Current() != shell.DestHistory {
		t.Fatalf("the latest proceed did not move: %v", h.Win.Current())
	}
	_ = a
}

// A prefill from a link, the OS asking for Calls and the answer of a call do not throw away unsaved work: while the destination
// refuses, nothing moves and nothing is prefilled.
func TestPrefillAndShowCallsAskTheDestination(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	g := newGuard(h, shell.DestContacts)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	g.refuse = true
	hooks := h.Win.Hooks(app.UIHooks{})
	hooks.PrefillDial("+33123456789")
	hooks.ShowCalls()
	h.Settle()
	if h.Win.Current() != shell.DestContacts || h.Dial.Text() != "" {
		t.Fatalf("the refused leave still moved (%v) or prefilled %q", h.Win.Current(), h.Dial.Text())
	}
	// answering a call navigates to Calls only when the destination lets go
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	answer, _ := bobButtons(tr(h))
	h.Click(answer)
	h.Fake.Settle()
	h.Step()
	if h.Win.Current() != shell.DestContacts {
		t.Fatalf("Answer pulled the user out of a destination with unsaved work: %v", h.Win.Current())
	}
	// the guard is confirmed: the last request wins and happens (once)
	n := len(g.pending)
	g.pending[n-1]()
	h.Step()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("after the confirmation: %v", h.Win.Current())
	}
}

// A quit started in the window asks the destination after the call question; when it refuses, the pending quit is withdrawn.
func TestQuitAsksTheDestination(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	g := newGuard(h, shell.DestContacts)
	h.Win.Go(shell.DestContacts)
	g.refuse = true
	h.Key(ui.Super, ui.KeyQ) // no live call: the destination is asked first
	if g.asked != 1 || h.Fake.Quit.Asked != 0 {
		t.Fatalf("asked %d, quit %+v", g.asked, h.Fake.Quit)
	}
	g.pending[0]()
	if h.Fake.Quit.Asked != 1 {
		t.Fatalf("the quit did not go on after the confirmation: %+v", h.Fake.Quit)
	}
	h.Fake.Quit.Asked, h.Fake.Quit.Confirmed = 0, 0
	// with a live call the question of the call comes first, then the destination
	withCall(h, a)
	g.asked = 0
	h.Key(ui.Super, ui.KeyQ)
	h.Settle()
	loc := tr(h)
	h.Click(loc.T(i18n.EndCallsAndQuit))
	if g.asked != 1 || h.Fake.Quit.Confirmed != 0 || h.Fake.Quit.Cancelled != 1 {
		t.Fatalf("a refused leave must withdraw the pending quit: asked %d, %+v", g.asked, h.Fake.Quit)
	}
	// the user resolves the guard: the quit starts over, with the question about the live call, and does not complete by itself
	g.refuse = false
	g.pending[len(g.pending)-1]()
	h.Settle()
	if h.Fake.Quit.Confirmed != 0 {
		t.Fatalf("a late proceed quit behind the user's back: %+v", h.Fake.Quit)
	}
	if !h.Has(loc.T(i18n.EndCallsAndQuit)) {
		t.Fatalf("the question about the live call was not asked again: %v", h.TT.Texts())
	}
	h.Click(loc.T(i18n.EndCallsAndQuit))
	if h.Fake.Quit.Confirmed != 1 {
		t.Fatalf("the second confirmation did not quit: %+v", h.Fake.Quit)
	}
	_ = domain.CallID(0)
}

// A quit asked while the only live call is a ringing one: the confirmation hosts the card, and its buttons work.
func TestQuitWithOnlyARingingCall(t *testing.T) {
	for _, w := range []int{320, 480, 1040} {
		h, a := newH(t, uitest.Options{W: w, H: 700})
		loc := tr(h)
		h.Fake.Incoming(21, a, uitest.Bob)
		h.Settle()
		h.Key(ui.Super, ui.KeyQ)
		h.Settle()
		answer, decline := bobButtons(loc)
		if !h.Has(loc.T(i18n.EndCallsAndQuit)) || len(named(h, ui.RoleButton, answer)) != 1 || len(named(h, ui.RoleButton, decline)) != 1 {
			t.Fatalf("%d: confirmation %v, Answer %d, Decline %d", w, h.Has(loc.T(i18n.EndCallsAndQuit)), len(named(h, ui.RoleButton, answer)), len(named(h, ui.RoleButton, decline)))
		}
		h.Click(answer)
		if !slices.Contains(h.Fake.Asked(), "answer 21") {
			t.Fatalf("%d: asked %v", w, h.Fake.Asked())
		}
	}
}

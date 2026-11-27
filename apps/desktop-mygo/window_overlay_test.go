package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// A popup of the toolkit (a Select's list, a menu, the suggestions) takes the first press that lands outside it to close itself, so a
// call that starts to ring while one is open would need two presses on Answer or Decline. The window closes them when a call starts
// to ring; these tests press the real buttons at their coordinates (what a pointer does: the hit test goes through the popup layer),
// never by name.

// clickAt presses the centre of the one on-screen button of this name, with the pointer.
func (w *win) clickAt(name string) {
	w.T.Helper()
	b := w.buttons(name)
	for _, a := range w.TT.AccessAll() {
		if a.Role == ui.RoleToggleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			b = append(b, a)
		}
	}
	if len(b) != 1 {
		w.T.Fatalf("%q: %d buttons on screen: %v", name, len(b), w.TT.Texts())
	}
	w.TT.ClickAt(b[0].Bounds.X+b[0].Bounds.W/2, b[0].Bounds.Y+b[0].Bounds.H/2)
	w.Step()
}

// selectByRole presses the select (a pop-up button) with this accessible name.
func (w *win) selectByRole(name string) {
	w.T.Helper()
	for _, a := range w.TT.AccessAll() {
		if a.Role == ui.RolePopUpButton && a.Name == name && a.Bounds.W > 0 {
			w.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			w.Step()
			return
		}
	}
	w.T.Fatalf("no select %q among %v", name, w.TT.Texts())
}

// options are the options of an open list.
func (w *win) options() (out []string) {
	for _, x := range w.TT.AccessAll() {
		if x.Role == ui.RoleOption && x.Bounds.W > 0 {
			out = append(out, x.Name)
		}
	}
	return out
}

type popupKind struct {
	name string
	// open opens the popup; the window is in the state the scenario needs (accounts, devices)
	open func(w *win)
	// shown says the popup is open
	shown func(w *win) bool
	// accounts is how many accounts the scenario needs
	accounts int
}

func popupKinds() []popupKind {
	return []popupKind{
		{name: "settings-audio-select", accounts: 1,
			open: func(w *win) {
				w.Fake.Rig.Engine.SetDevices([]domain.AudioDevice{
					{ID: 0, Name: "Built-in Mic", Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true},
					{ID: 1, Name: "USB Mic", Driver: "CoreAudio", InputChannels: 1},
					{ID: 2, Name: "Built-in Speakers", Driver: "CoreAudio", OutputChannels: 2, IsDefaultOutput: true}})
				w.core.Audio.Reload(w.Fake.Rig.Store, false)
				w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
				w.Settle()
				w.selectByRole("Microphone")
				w.Elapse(300)
			},
			shown: func(w *win) bool { return len(w.options()) > 0 }},
		// the Dial account choice is a select from four accounts on (up to three it is a segmented control with no popup)
		{name: "dial-account-select", accounts: 4,
			open: func(w *win) {
				w.Win.FocusDial()
				w.Settle()
				w.selectByRole(w.loc.T(i18n.CallFromAccount))
				w.Elapse(300)
			},
			shown: func(w *win) bool { return len(w.options()) > 0 }},
		{name: "dial-suggestions", accounts: 1,
			open: func(w *win) {
				w.Fake.SetContacts(ccontacts.ContactDraft{Name: "Alice Martin", Address: "602"}, ccontacts.ContactDraft{Name: "Alina Roy", Address: "710"})
				w.Win.FocusDial()
				w.Settle()
				w.Type("Ali")
				w.Elapse(400)
				w.Settle()
			},
			shown: func(w *win) bool { return w.Has("Alice Martin") && w.Has("Alina Roy") }},
	}
}

func (w *win) accountsFor(n int) domain.AccountID {
	w.T.Helper()
	first := w.office()
	for i := 1; i < n; i++ {
		a, _ := w.Fake.AddAccount(fmt.Sprintf("Branch %d", i), fmt.Sprintf("user%d", i), "sip.example.org")
		w.Fake.Register(a)
	}
	w.Settle()
	return first
}

// With another call live (the banner form of the incoming card), a popup that was open when the call started to ring: ONE press on
// Decline declines and ONE press on Answer answers.
func TestPopupOpenWhenACallRingsNeverSwallowsTheFirstPress(t *testing.T) {
	for _, size := range [][2]int{{320, 480}, {360, 640}, {760, 600}} {
		for _, k := range popupKinds() {
			for _, answer := range []bool{false, true} {
				t.Run(fmt.Sprintf("%dx%d-%s-answer=%v", size[0], size[1], k.name, answer), func(t *testing.T) {
					w := newWin(t, uitest.Options{W: size[0], H: size[1]})
					a := w.accountsFor(k.accounts)
					w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
					w.Settle()
					k.open(w)
					if !k.shown(w) {
						t.Fatalf("the popup did not open: %v", w.TT.Texts())
					}
					w.Fake.Incoming(21, a, uitest.Bob)
					w.Step()
					w.Elapse(300)
					ans, dec := w.bob()
					if answer {
						w.clickAt(ans)
						if got := w.count("answer 21"); got != 1 {
							t.Fatalf("one press on Answer sent %d answers (asked %v)", got, w.Fake.Asked())
						}
						return
					}
					w.clickAt(dec)
					if got := w.count("hangup 21"); got != 1 {
						t.Fatalf("one press on Decline sent %d hang ups (asked %v)", got, w.Fake.Asked())
					}
				})
			}
		}
	}
}

// The overflow menu of a call row of the Calls list is such a popup too.
func TestRowMenuOpenWhenACallRingsNeverSwallowsTheFirstPress(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 700})
	a := w.office()
	w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	w.Fake.Connect(22, a, uitest.Carl, domain.DirectionOutgoing)
	w.Settle()
	w.at(shell.DestCalls)
	var more string
	for _, x := range w.TT.AccessAll() {
		if x.Bounds.W > 0 && x.Role == ui.RoleMenuButton && strings.Contains(strings.ToLower(x.Name), "more") {
			more = x.Name
			break
		}
	}
	if more == "" {
		t.Fatalf("no overflow button on the call rows: %v", w.TT.Texts())
	}
	w.Click(more)
	w.Elapse(300)
	menus := 0
	for _, x := range w.TT.AccessAll() {
		if x.Role == ui.RoleMenuItem && x.Bounds.W > 0 {
			menus++
		}
	}
	if menus == 0 {
		t.Fatalf("the menu did not open")
	}
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Step()
	w.Elapse(300)
	_, dec := w.bob()
	w.clickAt(dec)
	if got := w.count("hangup 21"); got != 1 {
		t.Fatalf("one press on Decline sent %d hang ups (asked %v)", got, w.Fake.Asked())
	}
}

// A call that rings first and a popup opened afterwards (the user reaches for the picker while it rings): the press on Decline that
// lands outside the open popup must still decline, or the popup must not open at all.
func TestPopupOpenedWhileACallRingsNeverSwallowsTheFirstPress(t *testing.T) {
	for _, k := range popupKinds() {
		t.Run(k.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 360, H: 640})
			a := w.accountsFor(k.accounts)
			w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			w.Settle()
			w.Fake.Incoming(21, a, uitest.Bob)
			w.Settle()
			func() {
				defer func() { _ = recover() }()
				k.open(w) // may legitimately fail to find its control while a call rings: then nothing is open
			}()
			_, dec := w.bob()
			w.clickAt(dec)
			if got := w.count("hangup 21"); got != 1 {
				t.Fatalf("one press on Decline sent %d hang ups (asked %v, popup shown: %v)", got, w.Fake.Asked(), k.shown(w))
			}
		})
	}
}

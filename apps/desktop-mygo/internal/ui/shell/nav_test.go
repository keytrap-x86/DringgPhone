package shell_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func selectedTabs(h *uitest.Harness) (n int) {
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleTab && a.Selected {
			n++
		}
	}
	return n
}

// While Settings is the current destination no nav item is chosen; on any other destination exactly one is; the arrows of the
// tab list move the destination.
func TestNavHasNoSelectionInSettings(t *testing.T) {
	for _, w := range []int{360, 700, 1040} {
		h, a := newH(t, uitest.Options{Lang: "en", W: w, H: 700})
		if selectedTabs(h) != 1 {
			t.Fatalf("w=%d on Dial: %d chosen items", w, selectedTabs(h))
		}
		h.Win.Go(shell.DestSettings)
		h.Settle()
		if n := selectedTabs(h); n != 0 {
			t.Errorf("w=%d in Settings: %d chosen items", w, n)
		}
		h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
		h.Win.Go(shell.DestCalls)
		h.Settle()
		if n := selectedTabs(h); n != 1 || h.Win.Current() != shell.DestCalls {
			t.Errorf("w=%d on Calls (%v): %d chosen items", w, h.Win.Current(), n)
		}
	}
}

func TestNavArrowsMoveTheDestination(t *testing.T) {
	h, _ := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	// focus the chosen nav item (the first Tab stop in the bar is not necessarily it: walk until a tab has the focus)
	for i := 0; i < 30; i++ {
		focused := false
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleTab && a.Focused {
				focused = true
			}
		}
		if focused {
			break
		}
		h.Key(0, ui.KeyTab)
	}
	h.Key(0, ui.KeyDown)
	h.Settle()
	if h.Win.Current() != shell.DestHistory {
		t.Errorf("Down from the phone item: %v", h.Win.Current())
	}
}

func statusPanel(h *uitest.Harness) (ui.AccessInfo, bool) {
	return h.TT.AccessByRole(ui.RoleDialog, uistr.T(h.Fake.Localizer(), uistr.StatusTitle))
}

// From 360 wide the status panel is a popover anchored under the chip (non-modal: no backdrop, the chip stays reachable); Escape
// closes it and the focus goes back to the chip. Narrower, it is the modal dialog, centred.
func TestStatusPanelIsAPopoverFrom360(t *testing.T) {
	for _, w := range []int{360, 700, 1040} {
		h, _ := newH(t, uitest.Options{Lang: "en", W: w, H: 700})
		chipName := uistr.T(h.Fake.Localizer(), uistr.ChipOpenLabel)
		var chip ui.AccessInfo
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, chipName) {
				chip = a
			}
		}
		if chip.Bounds.W == 0 {
			t.Fatalf("w=%d: no status chip", w)
		}
		h.Key(ui.Super|ui.Shift, ui.KeyS)
		h.Settle()
		p, ok := statusPanel(h)
		if !ok {
			t.Fatalf("w=%d: no status panel", w)
		}
		if p.Bounds.Y < chip.Bounds.Y+chip.Bounds.H-0.5 || p.Bounds.Y > chip.Bounds.Y+chip.Bounds.H+20 {
			t.Errorf("w=%d: panel %+v is not hanging under the chip %+v", w, p.Bounds, chip.Bounds)
		}
		if p.Bounds.W > tokens.PopoverWidth+0.5 || p.Bounds.X < 0 || p.Bounds.X+p.Bounds.W > float32(w) {
			t.Errorf("w=%d: panel %+v", w, p.Bounds)
		}
		if !h.TT.Focused(uistr.T(h.Fake.Localizer(), uistr.StatusTitle)) {
			t.Errorf("w=%d: the focus did not move into the panel", w)
		}
		h.Key(0, ui.KeyEscape)
		h.Settle()
		if _, ok := statusPanel(h); ok {
			t.Errorf("w=%d: Escape left the panel open", w)
		}
		focused := ""
		for _, a := range h.TT.AccessAll() {
			if a.Focused {
				focused = a.Name
			}
		}
		if !strings.HasPrefix(focused, chipName) {
			t.Errorf("w=%d: the focus is on %q after Escape, want the status chip", w, focused)
		}
	}
	// 320: the modal dialog, not hanging under the chip
	h, _ := newH(t, uitest.Options{Lang: "en", W: 320, H: 600})
	h.Key(ui.Super|ui.Shift, ui.KeyS)
	h.Settle()
	p, ok := statusPanel(h)
	if !ok {
		t.Fatal("w=320: no status dialog")
	}
	if p.Bounds.Y < 60 {
		t.Errorf("w=320: the dialog %+v hangs under the title bar like a popover", p.Bounds)
	}
}

// The status popover in both themes at 360 and 1040, with an account that failed to register (the notice and Try again): drawn,
// audited for names, and written as a PNG when DRINGGPHONE_SNAPSHOTS is set.
func TestStatusPopoverSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 1040} {
			h := uitest.New(t, uitest.Options{Lang: "en", W: w, H: 700, Dark: dark})
			a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.RegistrationFailed(a, 403, "Forbidden")
			h.Settle()
			h.Key(ui.Super|ui.Shift, ui.KeyS)
			h.Settle()
			if _, ok := statusPanel(h); !ok {
				t.Fatalf("dark=%v w=%d: no panel", dark, w)
			}
			name := "status-popover-light-"
			if dark {
				name = "status-popover-dark-"
			}
			kittest.Snapshot(t, h.TT, name+strconv.Itoa(w))
			kittest.AssertAllNamed(t, h.TT)
		}
	}
}

// ---- the phone item: the dialler and the calls under one navigation item ----

// navTabs are the items of the navigation, in order.
func navTabs(h *uitest.Harness) (tabs []ui.AccessInfo) {
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleTab {
			tabs = append(tabs, a)
		}
	}
	return tabs
}

// phoneChosen: the phone item is the one chosen item of the navigation.
func phoneChosen(h *uitest.Harness) bool {
	tabs := navTabs(h)
	return len(tabs) == 3 && tabs[0].Selected && selectedTabs(h) == 1
}

func noCallsScreen(h *uitest.Harness) bool {
	_, ok := h.TT.AccessByRole(ui.RoleStatus, tr(h).T(i18n.NoCalls))
	return ok
}

// The navigation has three items in every layout and language: Phone, History, Contacts.
func TestNavHasThreeItems(t *testing.T) {
	for _, tc := range []struct {
		lang  string
		names []string
	}{{"en", []string{"Phone", "History", "Contacts"}}, {"fr", []string{"Téléphone", "Historique", "Contacts"}}} {
		for _, w := range []int{360, 760, 1040} {
			h, _ := newH(t, uitest.Options{Lang: tc.lang, W: w, H: 700})
			tabs := navTabs(h)
			if len(tabs) != len(tc.names) || len(shell.NavDests) != 3 {
				t.Fatalf("%s w=%d: %d items, %d nav destinations", tc.lang, w, len(tabs), len(shell.NavDests))
			}
			for i, n := range tc.names {
				if tabs[i].Name != n {
					t.Errorf("%s w=%d: item %d is %q, want %q", tc.lang, w, i, tabs[i].Name, n)
				}
			}
			if !phoneChosen(h) {
				t.Errorf("%s w=%d: the phone item is not the chosen one at launch", tc.lang, w)
			}
		}
	}
}

// With no call the phone item is the dialler and nothing leads to the "No calls" screen: not the item, not Mod+1, not a request for
// Calls (the window's own, or the OS asking to show the calls).
func TestPhoneItemIsTheDiallerWithNoCall(t *testing.T) {
	h, _ := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	check := func(what string) {
		t.Helper()
		h.Settle()
		if h.Win.Current() != shell.DestDial || noCallsScreen(h) || !phoneChosen(h) {
			t.Fatalf("%s: on %v, no-calls screen %v, phone chosen %v", what, h.Win.Current(), noCallsScreen(h), phoneChosen(h))
		}
	}
	h.Click(h.PhoneItem())
	check("a press on the phone item")
	h.Key(ui.Super, ui.Key1)
	check("Mod+1")
	h.Win.Go(shell.DestCalls)
	check("Go(Calls)")
	h.Win.Go(shell.DestHistory)
	// a request for Calls made from elsewhere (the callback of a call placed from History) waits there for the call
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if h.Win.Current() != shell.DestHistory || noCallsScreen(h) {
		t.Fatalf("Go(Calls) from History with no call: on %v, no-calls screen %v", h.Win.Current(), noCallsScreen(h))
	}
	h.Win.Go(shell.DestHistory)
	h.Win.Hooks(app.UIHooks{}).ShowCalls()
	check("the OS asked for the calls")
}

// While a call is there the phone item shows the calls, a second press shows the dialler, and it stays the chosen item on both;
// Mod+1 does the same, and so do the arrows of the tab list coming from another item.
func TestPhoneItemTogglesBetweenCallsAndDialler(t *testing.T) {
	for _, w := range []int{360, 1040} {
		h, a := newH(t, uitest.Options{Lang: "en", W: w, H: 700})
		withCall(h, a)
		if h.Win.Current() != shell.DestDial || !phoneChosen(h) {
			t.Fatalf("w=%d: a call that connects moved the window: %v", w, h.Win.Current())
		}
		for i, want := range []shell.DestID{shell.DestCalls, shell.DestDial, shell.DestCalls} {
			h.Click(h.PhoneItem())
			h.Settle()
			if h.Win.Current() != want || !phoneChosen(h) {
				t.Fatalf("w=%d: press %d: on %v (want %v), phone chosen %v", w, i+1, h.Win.Current(), want, phoneChosen(h))
			}
		}
		for i, want := range []shell.DestID{shell.DestDial, shell.DestCalls} {
			h.Key(ui.Super, ui.Key1)
			h.Settle()
			if h.Win.Current() != want || !phoneChosen(h) {
				t.Fatalf("w=%d: Mod+1 %d: on %v (want %v)", w, i+1, h.Win.Current(), want)
			}
		}
		// from another item the phone item leads to the calls
		h.Key(ui.Super, ui.Key2)
		h.Key(ui.Super, ui.Key1)
		h.Settle()
		if h.Win.Current() != shell.DestCalls {
			t.Fatalf("w=%d: Mod+1 from History with a call: %v", w, h.Win.Current())
		}
	}
	// the arrows: Down to History, Up back to the phone item, which is the calls while one is live
	h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	withCall(h, a)
	h.Click(h.PhoneItem()) // the item has the focus; the calls are shown
	h.Key(0, ui.KeyDown)
	h.Settle()
	if h.Win.Current() != shell.DestHistory {
		t.Fatalf("Down from the phone item: %v", h.Win.Current())
	}
	h.Key(0, ui.KeyUp)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || !phoneChosen(h) {
		t.Fatalf("Up to the phone item with a call: %v", h.Win.Current())
	}
}

// The phone item carries what the Calls item carried: the count of live calls, the ringing state, and an accessible name that says
// so; with no call its name is its label.
func TestPhoneItemCarriesTheCallBadge(t *testing.T) {
	for _, tc := range []struct{ lang, idle, live, ringing string }{
		{"en", "Phone", "Calls (1), in progress", "Calls (2), incoming call"},
		{"fr", "Téléphone", "Appels (1), en cours", "Appels (2), appel entrant"},
	} {
		h, a := newH(t, uitest.Options{Lang: tc.lang, W: 480, H: 800})
		name := func() string { h.Settle(); return navTabs(h)[0].Name }
		if got := name(); got != tc.idle {
			t.Errorf("%s idle: %q", tc.lang, got)
		}
		withCall(h, a)
		if got := name(); got != tc.live {
			t.Errorf("%s one live call: %q", tc.lang, got)
		}
		h.Fake.Incoming(21, a, uitest.Bob)
		if got := name(); got != tc.ringing {
			t.Errorf("%s ringing: %q", tc.lang, got)
		}
		// the same on the calls screen and on the dialler
		h.Win.Go(shell.DestCalls)
		if got := name(); got != tc.ringing || !phoneChosen(h) {
			t.Errorf("%s ringing, on Calls: %q", tc.lang, got)
		}
		if !h.Has(tc.idle) {
			t.Errorf("%s: the label of the item changed with the calls: %v", tc.lang, h.TT.Texts())
		}
	}
}

// "New call" during a call (Mod+L) shows the dialler under the same item; the call bar and the item both lead back to the calls.
func TestNewCallDuringACallStaysOnThePhoneItem(t *testing.T) {
	h, a := newH(t, uitest.Options{Lang: "en", W: 480, H: 800})
	withCall(h, a)
	loc := tr(h)
	bar := loc.Tr(i18n.CallWithState, i18n.A("name", "Alice Martin"), i18n.A("state", loc.T(i18n.CallConnected)))
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if h.Has(bar) {
		t.Fatal("the call bar is drawn on the calls screen")
	}
	h.Key(ui.Super, ui.KeyL)
	h.Settle()
	if h.Win.Current() != shell.DestDial || !phoneChosen(h) || !h.Has(bar) {
		t.Fatalf("Mod+L during a call: on %v, phone chosen %v, call bar %v", h.Win.Current(), phoneChosen(h), h.Has(bar))
	}
	h.Click(bar)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || !phoneChosen(h) {
		t.Fatalf("the call bar did not come back to the calls: %v", h.Win.Current())
	}
	h.Key(ui.Super, ui.KeyL)
	h.Click(h.PhoneItem())
	h.Settle()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("the phone item did not come back to the calls: %v", h.Win.Current())
	}
}

// When the calls screen has nothing left to show the window shows the dialler: after the ended call collapsed by itself, and after
// the user dismissed a call that ended as a failure, which stays until then. A user on another destination is not moved.
func TestLastCallGoneShowsTheDialler(t *testing.T) {
	// an ordinary end by the other side: the ended call stays for a moment, then the dialler
	h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	withCall(h, a)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
	h.Settle()
	if h.Win.Current() != shell.DestCalls || noCallsScreen(h) {
		t.Fatalf("the ended call is not shown: on %v", h.Win.Current())
	}
	h.Fake.Advance(30)
	h.Settle()
	if len(h.Fake.Snapshot().State.CallList()) != 0 {
		t.Fatalf("the ended call did not collapse: %v", h.Fake.Snapshot().State.CallList())
	}
	if h.Win.Current() != shell.DestDial || noCallsScreen(h) || !phoneChosen(h) {
		t.Fatalf("after the last call: on %v, no-calls screen %v", h.Win.Current(), noCallsScreen(h))
	}
	if !h.TT.Focused(uistr.T(tr(h), uistr.DialPlaceholder)) {
		t.Errorf("the dial field does not have the focus")
	}

	// a failure stays, with the calls screen, until the user dismisses it
	h, a = newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	h.Fake.Outgoing(20, a, uitest.Alice, domain.CallDialing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 503, "Service Unavailable")
	h.Fake.Advance(120)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || noCallsScreen(h) || len(h.Fake.Snapshot().State.CallList()) != 1 {
		t.Fatalf("a failed call did not stay: on %v, calls %v", h.Win.Current(), h.Fake.Snapshot().State.CallList())
	}
	// it is something to show: the phone item still leads to it
	h.Click(h.PhoneItem())
	h.Click(h.PhoneItem())
	h.Settle()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("the phone item does not lead to the failed call: %v", h.Win.Current())
	}
	h.Win.DismissCall(20)
	h.Lanes()
	h.Settle()
	if h.Win.Current() != shell.DestDial || noCallsScreen(h) {
		t.Fatalf("after the dismissal: on %v, no-calls screen %v", h.Win.Current(), noCallsScreen(h))
	}

	// elsewhere, the user is left where they are
	h, a = newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	withCall(h, a)
	h.Win.Go(shell.DestHistory)
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
	h.Fake.Advance(30)
	h.Settle()
	if h.Win.Current() != shell.DestHistory {
		t.Fatalf("the end of a call moved a user who was on History: %v", h.Win.Current())
	}
}

// A request for Calls that found no call (the callback of a placed call comes before the call is in the state) is followed when
// the call arrives, unless the user went somewhere else meanwhile.
func TestCallsRequestWaitsForTheCall(t *testing.T) {
	h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if h.Win.Current() != shell.DestDial {
		t.Fatalf("Calls with no call: %v", h.Win.Current())
	}
	h.Fake.Outgoing(20, a, uitest.Alice, domain.CallDialing)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || noCallsScreen(h) {
		t.Fatalf("the call arrived and Calls did not come forward: %v", h.Win.Current())
	}

	h, a = newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	h.Win.Go(shell.DestCalls)
	h.Win.Go(shell.DestHistory) // the user moved on
	h.Win.Go(shell.DestDial)
	h.Fake.Outgoing(20, a, uitest.Alice, domain.CallDialing)
	h.Settle()
	if h.Win.Current() != shell.DestDial {
		t.Fatalf("a dropped request for Calls pulled the user: %v", h.Win.Current())
	}
}

// Missed calls are acknowledged only when the user opens History, not when viewing Calls.
func TestMissedCallsClearOnlyOnHistory(t *testing.T) {
	h, a := newH(t, uitest.Options{Lang: "en", W: 1040, H: 700})
	// Create a missed call (incoming call ended without being answered).
	h.Fake.Incoming(10, a, uitest.Alice)
	h.Fake.End(10, a, uitest.Alice, domain.DirectionIncoming, 487, "Request Terminated")
	h.Settle()
	if got := len(h.Fake.Snapshot().State.MissedCalls); got == 0 {
		t.Fatalf("expected missed call before navigation, got %d", got)
	}
	// Viewing Calls (with a live call) must NOT clear missed calls.
	withCall(h, a)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if got := len(h.Fake.Snapshot().State.MissedCalls); got == 0 {
		t.Fatalf("opening DestCalls cleared missed calls; expected missed calls to stay until History is opened")
	}
	// Opening History clears missed calls.
	h.Win.Go(shell.DestHistory)
	h.Settle()
	if got := len(h.Fake.Snapshot().State.MissedCalls); got != 0 {
		t.Fatalf("opening DestHistory did not clear missed calls: remaining=%d", got)
	}
}


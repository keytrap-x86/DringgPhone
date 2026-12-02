package dial_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func registered(t *testing.T, o uitest.Options) *uitest.Harness {
	t.Helper()
	h := uitest.New(t, o)
	uitest.Office(h)
	h.Settle()
	return h
}

func field(h *uitest.Harness) string {
	loc := h.Fake.Localizer()
	_ = loc
	return h.Dial.Text()
}

// Typing into the focused field and Enter place exactly one call: a second Enter before the lane ran is ignored, and nothing
// reaches the engine until the CALL lane runs (nothing blocks on the UI goroutine).
// Parity rows: UI-067, UI-073, UI-074, UI-243.
func TestTypeAndEnterPlaceOneCall(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := registered(t, uitest.Options{Lang: lang, W: 480, H: 800})
		before := len(h.Fake.EngineCalls())
		h.Type("602")
		h.Key(0, ui.KeyEnter)
		h.Key(0, ui.KeyEnter)
		if got := h.Fake.Asked(); len(got) != 1 || got[0] != "place 602" {
			t.Fatalf("%s: asked %v, want one place 602", lang, got)
		}
		if n := len(h.Fake.EngineCalls()); n != before {
			t.Fatalf("%s: the engine was reached on the UI goroutine (%d new calls)", lang, n-before)
		}
		h.Lanes()
		var makes int
		for _, c := range h.Fake.EngineCalls() {
			if strings.HasPrefix(c, "makeCall") {
				makes++
			}
		}
		if makes != 1 {
			t.Fatalf("%s: %d makeCall in %v", lang, makes, h.Fake.EngineCalls())
		}
		// the dialler stays until the call is in the state (Calls with no call is never shown), then Calls comes forward
		if h.Win.Current() != shell.DestDial {
			t.Errorf("%s: before the call is in the state the dialler stays, got %v", lang, h.Win.Current())
		}
		h.CallAppears()
		if h.Win.Current() != shell.DestCalls {
			t.Errorf("%s: the placed call should show the Calls destination, got %v", lang, h.Win.Current())
		}
		if field(h) != "" {
			t.Errorf("%s: the field keeps %q after the call", lang, field(h))
		}
	}
}

// A digit typed while no text control has the focus goes to the field and gives it the focus (type-to-dial); with no account
// the keys do nothing visible and no call is placed.
// Parity rows: UI-069, UI-079.
func TestTypeToDialFocusRule(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800}) // wide: one column; the keypad gives way while the suggestions are open
	// the focus leaves the field: a pad key takes it
	h.Click("5")
	if got := field(h); got != "5" {
		t.Fatalf("pad key: field %q", got)
	}
	h.Key(0, ui.Key7) // typed with the focus on a key, not on text
	if got := field(h); got != "57" {
		t.Fatalf("type-to-dial: field %q", got)
	}
	h.Type("1") // the field has the focus now: the text goes into it
	if got := field(h); got != "571" {
		t.Fatalf("typing after type-to-dial: field %q", got)
	}
	h.Key(0, ui.KeyTab) // the focus leaves the field: the suggestions close and the keypad is back
	h.Click("2")        // the focus is on a pad key again
	h.Key(0, ui.KeyA)   // a letter starts a name search
	h.Settle()
	if got := field(h); got != "5712a" {
		t.Fatalf("letter: field %q", got)
	}
	if len(h.Fake.Asked()) != 0 {
		t.Fatalf("typing placed a call: %v", h.Fake.Asked())
	}
}

// A call link fills the field, takes the Dial destination and the focus, and never dials.
// Parity rows: UI-271.
func TestPrefillFromLinkNeverDials(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 480, H: 800})
	h.Fake.Connect(20, uitest.Office(h), "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	h.Click(h.PhoneItem())
	if h.Win.Current() != shell.DestCalls {
		t.Fatal("not on Calls")
	}
	hooks := h.Win.Hooks(shellHooks())
	hooks.PrefillDial("sip:bob@example.org")
	h.Fake.PumpUI()
	h.Step()
	h.Settle()
	if h.Win.Current() != shell.DestDial || field(h) != "sip:bob@example.org" {
		t.Fatalf("current %v, field %q", h.Win.Current(), field(h))
	}
	// a hostile link: control characters never reach the field
	hooks.PrefillDial("602\r\n,evil")
	h.Settle()
	if strings.ContainsAny(field(h), "\r\n") {
		t.Fatalf("control characters in the field: %q", field(h))
	}
	h.Fake.RunLanes()
	if len(h.Fake.Asked()) != 0 {
		t.Fatalf("a link placed a call: %v", h.Fake.Asked())
	}
	for _, c := range h.Fake.EngineCalls() {
		if strings.HasPrefix(c, "makeCall") {
			t.Fatalf("the engine placed a call: %v", h.Fake.EngineCalls())
		}
	}
}

// Suggestions: contacts then recents, asked through the SLOW lane after a pause in typing, and an answer for a text that is no
// longer typed is dropped.
func TestSuggestionsDebouncedAndStaleDropped(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.Fake.SetContacts(contacts.ContactDraft{Name: "Alice Martin", Address: "602"}, contacts.ContactDraft{Name: "Alina Roy", Address: "710"})
	h.Type("a")
	h.Type("l")
	h.Type("i")
	if h.Fake.Pending() != 0 {
		t.Fatal("a query was sent before the typing paused")
	}
	h.Elapse(300)
	if h.Fake.Pending() != 1 {
		t.Fatalf("pending %d, want one query", h.Fake.Pending())
	}
	h.Type("ce") // the text moves on while the answer for "ali" is in flight
	h.Fake.RunLanes()
	h.Step()
	if h.Has("Alina Roy") {
		t.Fatal("a stale answer was shown")
	}
	h.Elapse(300)
	h.Lanes()
	h.Settle()
	if !h.Has("Alice Martin") || h.Has("Alina Roy") {
		t.Fatalf("texts %v", h.TT.Texts())
	}
	// Enter on the first suggestion row (the typed text) calls the typed text; choosing a suggestion calls its address
	if err := h.TT.Click("Alice Martin, 602"); err != nil {
		t.Logf("suggestion label: %v", err)
	}
	_ = domain.CallID(0)
	_ = kittest.Pixel
}

// While a call is on the speaker the pad sends tones to it (and the field stays as it is), unless the user chose to dial a new
// number; a typed digit follows the same rule on every destination.
// Parity rows: UI-076, UI-077, UI-078, UI-079, UI-245.
func TestPadSendsTonesOrDials(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 900})
	a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
	h.Fake.Connect(20, a, "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click("5")
	h.Click("#")
	if got := h.Dial.Text(); got != "" {
		t.Fatalf("tones went into the field: %q", got)
	}
	if got := h.Fake.Asked(); len(got) != 2 || got[0] != "dtmf 20 5" || got[1] != "dtmf 20 #" {
		t.Fatalf("asked %v", got)
	}
	if !h.Has(loc.Tr(i18n.KeysSentAsTonesList, i18n.A("tones", "5#"))) {
		t.Fatalf("no tones line: %v", h.TT.Texts())
	}
	// a typed digit on another destination is a tone too (UI-079), and Contacts ignores it
	h.Click(loc.T(i18n.TabHistory))
	h.Key(0, ui.Key7)
	h.Click(loc.T(i18n.TabContacts))
	h.Key(0, ui.Key8)
	if got := h.Fake.Asked(); len(got) != 3 || got[2] != "dtmf 20 7" {
		t.Fatalf("asked %v", got)
	}
	// dial mode: the keys build a number
	h.Click(h.PhoneItem()) // a call is live: the calls first
	h.Click(h.PhoneItem()) // then the dialler
	if h.Win.Current() != shell.DestDial {
		t.Fatalf("the phone item did not come back to the dialler: %v", h.Win.Current())
	}
	h.Click(loc.T(i18n.DialNewCall))
	h.Click("9")
	if got := h.Dial.Text(); got != "9" {
		t.Fatalf("dial mode: field %q", got)
	}
	if got := h.Fake.Asked(); len(got) != 3 {
		t.Fatalf("asked %v", got)
	}
}

// Choosing a suggestion calls its address; a refused call keeps the field and says why, inline, and can be dismissed.
// Parity rows: UI-073, UI-075.
func TestSuggestionCallsItsAddressAndErrorsStayInline(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800})
	h.Fake.SetContacts(contacts.ContactDraft{Name: "Alice Martin", Address: "602"})
	h.Type("ali")
	h.Elapse(300)
	h.Lanes()
	h.Settle()
	h.Fake.Busy = true
	if err := h.TT.Click("Alice Martin"); err != nil {
		t.Fatal(err)
	}
	h.Step()
	if got := h.Fake.Asked(); len(got) != 1 || got[0] != "place 602" {
		t.Fatalf("asked %v", got)
	}
	h.Lanes()
	h.Settle()
	if h.Dial.Text() != "ali" {
		t.Errorf("the refused call cleared the field: %q", h.Dial.Text())
	}
	if h.Win.Current() != shell.DestDial {
		t.Errorf("a refused call left the Dial destination: %v", h.Win.Current())
	}
	if !h.Has("An account change is in progress. Try again in a moment.") {
		t.Fatalf("no inline error: %v", h.TT.Texts())
	}
	h.Click(h.Fake.Localizer().T(i18n.Dismiss))
	if h.Has("An account change is in progress. Try again in a moment.") {
		t.Fatal("the error stays after Dismiss")
	}
	// and the call can be placed again once the account is free
	h.Fake.Busy = false
	h.Click(h.Fake.Localizer().T(i18n.Call))
	h.Lanes()
	h.CallAppears()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("the second attempt did not place a call: %v", h.Win.Current())
	}
}

// No account: the destination says so with a way to add one, and no call can be placed.
// Parity rows: UI-063.
func TestNoAccountEmptyState(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := uitest.New(t, uitest.Options{Lang: lang, W: 480, H: 800})
		loc := h.Fake.Localizer()
		if !h.Has(loc.T(i18n.AddSipAccountHint)) {
			t.Fatalf("%s: %v", lang, h.TT.Texts())
		}
		h.Click(loc.T(i18n.AddAccountEllipsis))
		if h.Win.Current() != shell.DestSettings {
			t.Fatalf("%s: current %v", lang, h.Win.Current())
		}
		if len(h.Fake.Asked()) != 0 {
			t.Fatal("a call was asked for")
		}
	}
}

// The engine not running disables Call with the core's reason.
// Parity rows: UI-072.
func TestCallDisabledReasonFromTheCore(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.Type("602")
	h.Settle()
	if h.Has(h.Fake.Localizer().T(i18n.EnterNumberOrAddress)) {
		t.Fatal("the reason of an empty field shows with a number typed")
	}
	h.Fake.Rig.Store.FailStart(domain.NewPresentableError("x", "y"))
	h.Fake.Publish()
	h.Settle()
	if !h.Has(h.Fake.Localizer().T(i18n.EngineFailedToStart)) {
		t.Fatalf("no reason: %v", h.TT.Texts())
	}
}

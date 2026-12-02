package calls_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func newH(t *testing.T, lang string, w int) (*uitest.Harness, domain.AccountID) {
	t.Helper()
	h := uitest.New(t, uitest.Options{Lang: lang, W: w, H: 900})
	a := uitest.Office(h)
	h.Settle()
	return h, a
}

func engine(h *uitest.Harness, prefix string) (n int) {
	for _, c := range h.Fake.EngineCalls() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func asked(h *uitest.Harness, prefix string) (n int) {
	for _, c := range h.Fake.Asked() {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func names(loc i18n.Localizer, who string) (answer, decline string) {
	return loc.Tr(i18n.AnswerCallFrom, i18n.A("name", who)), loc.Tr(i18n.DeclineCallFrom, i18n.A("name", who))
}

// A ringing call shows its card; a stray Enter or Space does nothing (focus alone never answers); Answer and Decline send the
// right intent for the right call, exactly once, and a failed attempt re-arms the control.
// Parity rows: UI-088, UI-090, UI-104.
func TestIncomingCard(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, width := range []int{480, 1040} {
			t.Run(fmt.Sprintf("%s-%d", lang, width), func(t *testing.T) {
				h, a := newH(t, lang, width)
				h.Fake.Incoming(20, a, uitest.Bob)
				h.Settle()
				loc := h.Fake.Localizer()
				answer, decline := names(loc, "Bob Durand")
				if !h.Has(loc.T(i18n.IncomingCall)) || !h.Has(answer) || !h.Has(decline) {
					t.Fatalf("no incoming card: %v", h.TT.Texts())
				}
				// stray keys: nothing is asked, whatever has the focus
				for _, k := range []ui.Key{ui.KeyEnter, ui.KeySpace, ui.KeyEnter} {
					h.Key(0, k)
				}
				kittestTab(h)
				h.Key(0, ui.KeyEnter) // a Tab then Enter lands on a guarded button: still nothing within the guard
				if got := h.Fake.Asked(); len(got) != 0 {
					t.Fatalf("a key answered or declined: %v", got)
				}
				// Answer: once, with the call's id, however often it is pressed
				h.Click(answer)
				h.Click(answer)
				if n := asked(h, "answer 20"); n != 1 || len(h.Fake.Asked()) != 1 {
					t.Fatalf("asked %v", h.Fake.Asked())
				}
				if engine(h, "answer") != 0 {
					t.Fatal("the engine was reached on the UI goroutine")
				}
				h.Lanes()
				if engine(h, "answer") != 1 {
					t.Fatalf("engine %v", h.Fake.EngineCalls())
				}
			})
		}
	}
}

func kittestTab(h *uitest.Harness) { h.Key(0, ui.KeyTab) }

// Parity rows: UI-089, UI-104.
func TestDeclineSendsHangUpForTheCall(t *testing.T) {
	h, a := newH(t, "en", 480)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	_, decline := names(h.Fake.Localizer(), "Bob Durand")
	h.Click(decline)
	h.Click(decline)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"hangup 20"}) {
		t.Fatalf("asked %v", got)
	}
	h.Lanes()
	if engine(h, "hangUp") != 1 {
		t.Fatalf("engine %v", h.Fake.EngineCalls())
	}
}

// A refused Answer re-arms the card: the user may try again, and then only once more.
func TestAnswerFailureRearms(t *testing.T) {
	h, a := newH(t, "en", 480)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	answer, _ := names(h.Fake.Localizer(), "Bob Durand")
	h.Fake.Rig.Engine.FailNext("answer", domain.NewEngineError(domain.ErrSip, "refused"), 1)
	h.Click(answer)
	h.Lanes()
	h.Settle()
	if !h.Has(answer) {
		t.Fatal("the card went away after a failed answer")
	}
	h.Click(answer)
	h.Click(answer)
	if n := asked(h, "answer 20"); n != 2 {
		t.Fatalf("asked %v, want two attempts", h.Fake.Asked())
	}
	h.Lanes()
	h.Settle()
	if h.Win.Current() != shell.DestCalls {
		t.Errorf("an answered call should show its controls, on %v", h.Win.Current())
	}
}

// A failed Answer pressed with the keyboard re-arms the latch only: the card does not grab the focus again (it stays on Answer) and
// the 600 ms guard is not restarted, so the next key press answers at once (it used to be guarded again, and the focus jumped).
func TestAnswerFailureKeepsFocusAndGuard(t *testing.T) {
	h, a := newH(t, "en", 480)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	answer, _ := names(h.Fake.Localizer(), "Bob Durand")
	for i := 0; i < 5 && !h.TT.Focused(answer); i++ {
		h.Key(0, ui.KeyTab)
	}
	if !h.TT.Focused(answer) {
		t.Fatal("Tab did not reach Answer")
	}
	h.Elapse(700)
	h.Fake.Rig.Engine.FailNext("answer", domain.NewEngineError(domain.ErrSip, "refused"), 1)
	h.Key(0, ui.KeyEnter)
	h.Lanes()
	h.Settle()
	if n := asked(h, "answer 20"); n != 1 {
		t.Fatalf("asked %v", h.Fake.Asked())
	}
	if !h.TT.Focused(answer) {
		t.Fatalf("the focus jumped after the failure: %v", h.TT.Texts())
	}
	h.Key(0, ui.KeyEnter)
	if n := asked(h, "answer 20"); n != 2 {
		t.Fatalf("the second press was guarded or latched: asked %v", h.Fake.Asked())
	}
}

// Another call is live: the ringing call is the pinned banner above the Calls content, the active call keeps its card, and
// Answer sends only the answer (the core holds the active call: the UI adds nothing).
func TestIncomingOverActiveCallIsABanner(t *testing.T) {
	h, a := newH(t, "en", 480)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	answer, _ := names(h.Fake.Localizer(), "Bob Durand")
	if !h.Has(answer) || !h.Has("Alice Martin") {
		t.Fatalf("texts %v", h.TT.Texts())
	}
	h.Click(answer)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"answer 21"}) {
		t.Fatalf("asked %v", got)
	}
}

// Hold, mute and the keypad send the intent of the focused call, in order.
// Parity rows: UI-102, UI-103, UI-109.
func TestInCallControlsSendTheRightIntents(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click("Mute")
	h.Click(loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")))
	h.Lanes()
	h.Settle()
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Settle()
	h.Click(loc.T(i18n.ResumeCall))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"mute 20", "hold 20", "hold 20"}) {
		t.Fatalf("asked %v", got)
	}
	h.Lanes()
	h.Fake.Media(20, domain.MediaActive) // the engine reports the resume
	h.Settle()
	// the keypad: tones go to the call, one digit at a time
	h.Click(uistr.T(loc, uistr.DTMFHeading, i18n.A("name", "Alice Martin")))
	h.Click("5")
	h.Click("#")
	h.Key(0, ui.Key9) // typed while the keypad is open: a tone as well
	var tones []string
	for _, c := range h.Fake.Asked() {
		if strings.HasPrefix(c, "dtmf") {
			tones = append(tones, c)
		}
	}
	if !slices.Equal(tones, []string{"dtmf 20 5", "dtmf 20 #", "dtmf 20 9"}) {
		t.Fatalf("tones %v in %v", tones, h.Fake.Asked())
	}
	h.Lanes()
	if engine(h, "dtmf") != 3 {
		t.Fatalf("engine %v", h.Fake.EngineCalls())
	}
}

// A blind transfer: the panel's destination goes to the core's Transfer intent, and an accepted request closes the panel.
// Parity rows: UI-111, UI-138, UI-144, UI-145, UI-151.
func TestBlindTransferFlow(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.SetContacts(contacts.ContactDraft{Name: "Carl Dupont", Address: "710"})
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	h.Elapse(300)
	h.Lanes()
	// the confirm button says why it is disabled until a destination is chosen
	if !h.Has(loc.T(i18n.EnterNumberOrAddress)) {
		t.Fatalf("no reason: %v", h.TT.Texts())
	}
	h.Click("Carl Dupont · 710")
	if len(h.Fake.Asked()) != 0 {
		t.Fatalf("choosing a contact transferred: %v", h.Fake.Asked())
	}
	h.Click(loc.T(i18n.Transfer))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"transfer 20 710"}) {
		t.Fatalf("asked %v", got)
	}
	h.Lanes()
	h.Settle()
	if h.Has(loc.T(i18n.TransferDestination)) {
		t.Fatal("the panel is still open after an accepted transfer")
	}
}

// Escape closes the transfer panel and leaving the destination does too.
// Parity rows: UI-148, UI-149, UI-242.
func TestTransferPanelClosesWithEscapeAndWhenLeaving(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	open := loc.T(i18n.TransferDestination)
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	if !h.Has(open) {
		t.Fatal("no panel")
	}
	h.Key(0, ui.KeyEscape)
	if h.Has(open) {
		t.Fatal("Escape did not close the panel")
	}
	h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	h.Click(h.PhoneItem()) // to the dialler
	h.Click(h.PhoneItem()) // and back to the calls
	if h.Has(open) {
		t.Fatal("the panel survived a change of destination")
	}
}

// An attended transfer: the consultation call, then Complete transfer, or Return to the caller.
// Parity rows: UI-127, UI-128, UI-137, UI-147.
func TestAttendedTransferCompleteAndReturn(t *testing.T) {
	for _, path := range []string{"complete", "return"} {
		t.Run(path, func(t *testing.T) {
			h, a := newH(t, "en", 1040)
			h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			h.Win.Go(shell.DestCalls)
			h.Settle()
			loc := h.Fake.Localizer()
			h.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
			h.Click(loc.T(i18n.SupervisedTransfer))
			h.Click(loc.T(i18n.TransferDestination))
			h.Type("710")
			h.Click(loc.T(i18n.CallToConsult))
			h.Lanes()
			h.Fake.Settle()
			// the consultation call is the one the engine placed (id 10): it rings, then is answered
			h.Fake.Send(domain.NewCallStateEvent(10, a, domain.CallActive, domain.DirectionOutgoing, uitest.Carl, 200, "OK"), domain.NewCallMediaEvent(10, domain.MediaActive, true, "PCMU/8000"))
			h.Fake.Media(20, domain.MediaLocalHold)
			h.Settle()
			if !h.Has("Consultation with Carl Dupont") {
				t.Fatalf("no consultation panel: %v", h.TT.Texts())
			}
			switch path {
			case "complete":
				h.Click(loc.T(i18n.CompleteTransfer))
				h.Lanes()
				h.Settle()
				if got := h.Fake.Asked(); got[len(got)-1] != "consult-complete 20" {
					t.Fatalf("asked %v", got)
				}
				if engine(h, "transferAttended") == 0 && engine(h, "transfer") == 0 {
					t.Fatalf("engine %v", h.Fake.EngineCalls())
				}
			default:
				h.Click("Return to Alice Martin")
				h.Lanes()
				h.Settle()
				if got := h.Fake.Asked(); got[len(got)-1] != "consult-cancel 20" {
					t.Fatalf("asked %v", got)
				}
				if engine(h, "hangUp") != 1 {
					t.Fatalf("engine %v", h.Fake.EngineCalls())
				}
			}
		})
	}
}

// The ended call collapses on its own after the core's delay, a failure stays until dismissed.
// Parity rows: UI-107.
func TestEndedCallsAutoDismissAndFailuresStay(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Fake.Outgoing(21, a, uitest.Carl, domain.CallRinging)
	h.Settle()
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 200, "OK")
	h.Fake.End(21, a, uitest.Carl, domain.DirectionOutgoing, 403, "Forbidden")
	h.Settle()
	if !h.Has("Alice Martin") {
		t.Fatalf("the ended call vanished at once: %v", h.TT.Texts())
	}
	h.Fake.Advance(4)
	h.Elapse(4000)
	h.Settle()
	if got := len(h.Fake.Rig.Store.State().CallList()); got != 1 {
		t.Fatalf("%d calls left, want only the failed one", got)
	}
	st := h.Fake.Rig.Store.State()
	if c := st.CallList()[0]; c.SipStatus != 403 {
		t.Fatalf("wrong call kept: %+v", c)
	}
}

// The shortcuts of the Calls destination act on the focused call; none of them answers, declines or hangs up.
func TestCallShortcuts(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	mod := ui.Super | ui.Shift
	h.Key(mod, ui.KeyM)
	h.Key(mod, ui.KeyH)
	h.Key(mod, ui.KeyK)
	if !h.Has(uistr.T(loc, uistr.DTMFHeading, i18n.A("name", "Alice Martin"))) {
		t.Fatalf("no keypad: %v", h.TT.Texts())
	}
	h.Key(mod, ui.KeyK)
	h.Key(mod, ui.KeyT)
	if !h.Has(loc.T(i18n.TransferDestination)) {
		t.Fatalf("no transfer panel: %v", h.TT.Texts())
	}
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"mute 20", "hold 20"}) {
		t.Fatalf("asked %v", got)
	}
	// nothing ends a call from the keyboard
	h.Key(0, ui.KeyEscape)
	for _, m := range []ui.Modifiers{ui.Super, ui.Ctrl, 0} {
		h.Key(m, ui.KeyD)
		h.Key(m, ui.KeyEnter)
	}
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	h.Key(ui.Super, ui.KeyEnter)
	h.Key(ui.Super, ui.KeyD)
	if got := h.Fake.Asked(); len(got) != 2 {
		t.Fatalf("a key answered, declined or hung up: %v", got)
	}
}

// Activation of a row (Enter, a double click) never answers: a ringing call that is a row of the list is answered by its own
// guarded button only. Enter on a row that can be switched to switches to it.
func TestEnterOnARowNeverAnswers(t *testing.T) {
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Incoming(21, a, uitest.Bob) // the banner's call
	h.Fake.Incoming(22, a, uitest.Carl)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := h.Fake.Localizer()
	row := uistr.T(loc, uistr.CallStateAndName, i18n.A("name", "Carl Dupont"), i18n.A("state", loc.T(i18n.IncomingCall)))
	h.Click(row)
	h.Key(0, ui.KeyEnter)
	h.Key(0, ui.KeySpace)
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("activating a ringing row asked %v", got)
	}
	// a double click activates too: still nothing
	r, _ := h.TT.Find(row)
	h.TT.ClickAt(r.X+r.W/3, r.Y+4)
	h.TT.ClickAt(r.X+r.W/3, r.Y+4)
	h.Step()
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("a double click asked %v", got)
	}
	// the call that can be switched to is switched to on Enter
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Settle()
	h.Click(uistr.T(loc, uistr.CallStateAndName, i18n.A("name", "Alice Martin"), i18n.A("state", loc.T(i18n.CallOnHold))))
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"switch 20"}) {
		t.Fatalf("Enter on a held row asked %v", got)
	}
}

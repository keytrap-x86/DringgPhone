package uitest

import (
	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
)

// State is a named situation of the screens, shared by the behaviour tests, the accessible-name audit and the screenshots: Setup
// scripts the core (accounts, calls, network) and Act drives the UI to the situation (a destination, a panel, a typed text).
// Scripted calls use the ids 20 and up; the fake engine hands out 10 and up to the calls the UI places.
type State struct {
	Name  string
	Setup func(h *Harness)
	Act   func(h *Harness)
	// Text heavy: also drawn in English at 480 (the matrix asks for the six most text-heavy states).
	TextHeavy bool
}

// Office is the registered account most states use.
func Office(h *Harness) domain.AccountID {
	a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.Register(a)
	return a
}

// Active makes a call connected, the speaker's, and lets secs seconds go by.
func active(h *Harness, call domain.CallID, a domain.AccountID, uri string, dir domain.CallDirection, secs int64) {
	h.Fake.Connect(call, a, uri, dir)
	h.Fake.Advance(secs)
}

func showCalls(h *Harness) { h.Win.Go(shell.DestCalls); h.Settle() }

// States are the fourteen situations of the screenshot matrix.
var States = []State{
	{Name: "idle-dialer", Setup: func(h *Harness) { Office(h) }},
	{Name: "suggestions", TextHeavy: true,
		Setup: func(h *Harness) {
			Office(h)
			h.Fake.SetContacts(
				contacts.ContactDraft{Name: "Alice Martin", Address: "602"},
				contacts.ContactDraft{Name: "Alice Bernard", Address: "sip:ab@sip.example.org"},
				contacts.ContactDraft{Name: "Alina Roy", Address: "710"})
			h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{{ID: 1, Direction: domain.DirectionIncoming, Missed: true, RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys"}})
		},
		Act: func(h *Harness) {
			h.Type("ali")
			h.Elapse(300)
			h.Fake.RunLanes()
			h.Step()
			h.Elapse(200)
		}},
	{Name: "outgoing-ringing", Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.Outgoing(20, a, Alice, domain.CallRinging)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "incoming-solo", Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.Incoming(20, a, Bob)
	}},
	{Name: "incoming-over-active", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
		h.Fake.Incoming(21, a, Bob)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "one-active", Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "two-calls", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
		h.Fake.Media(20, domain.MediaLocalHold)
		active(h, 21, a, Carl, domain.DirectionIncoming, 40)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "dtmf-keypad", Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		showCalls(h)
		h.Click(uistr.T(h.Fake.Localizer(), uistr.DTMFHeading, i18n.A("name", "Alice Martin")))
		h.Fake.Settle()
		h.Step()
	}},
	{Name: "transfer-blind", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.SetContacts(contacts.ContactDraft{Name: "Carl Dupont", Address: "710"}, contacts.ContactDraft{Name: "Carolina Diaz", Address: "sip:cd@sip.example.org"})
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		showCalls(h)
		h.Click(h.Fake.Localizer().Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
		h.Elapse(300)
		h.Fake.Settle()
		h.Step()
	}},
	{Name: "attended-consulting", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		showCalls(h)
		h.Click(h.Fake.Localizer().Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
		h.Fake.Settle()
		h.Click(h.Fake.Localizer().T(i18n.SupervisedTransfer))
		h.Click(h.Fake.Localizer().T(i18n.TransferDestination))
		h.Type("710")
		h.Click(h.Fake.Localizer().T(i18n.CallToConsult))
		h.Fake.Settle()
		a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
		h.Fake.Media(20, domain.MediaLocalHold) // the engine reports the hold the consultation asked for
		h.Fake.Send(domain.NewCallStateEvent(10, a, domain.CallActive, domain.DirectionOutgoing, Carl, 200, "OK"), domain.NewCallMediaEvent(10, domain.MediaActive, true, "PCMU/8000"))
		h.Fake.Advance(123)
		h.Fake.Settle()
		h.Step()
	}},
	{Name: "no-account", Setup: func(h *Harness) {}},
	{Name: "registration-failed", TextHeavy: true, Setup: func(h *Harness) {
		a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
		h.Fake.RegistrationFailed(a, 403, "Forbidden")
	}},
	{Name: "offline", Setup: func(h *Harness) {
		Office(h)
		h.Fake.Rig.Store.SetNetwork(platform.NetworkOffline)
		h.Fake.Publish()
	}},
	{Name: "quit-confirm", Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		showCalls(h)
		h.Fake.QuitConfirming()
		h.Settle()
	}},
}

// Apply draws a state in a fresh harness: Setup, then Act, then a quiet frame.
func (s State) Apply(h *Harness) {
	h.T.Helper()
	if s.Setup != nil {
		s.Setup(h)
	}
	h.Settle()
	if s.Act != nil {
		s.Act(h)
	}
	h.Settle()
}

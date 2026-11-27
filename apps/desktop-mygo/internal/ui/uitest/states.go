package uitest

import (
	"errors"

	"github.com/egoist/mygo/ui"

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
	// Mounted draws the state in the main window with all five destinations (NewMounted: Setup and Act reach them through h.M), and
	// asks for every theme and language at 360, 760 and 1040 (windowShots) instead of the mandatory subset.
	Mounted bool
	// Extra are further sizes (width, height) the state is drawn at, in French and light, besides the mandatory subset: the
	// minimum window (320 x 480), the short phone sizes, the extremes (760, 1040 and 1600 wide).
	Extra [][2]int
}

// Minimum and the other sizes the layout tests and the extra screenshots use.
var (
	Min      = [2]int{320, 480}
	Phone568 = [2]int{320, 568}
	Phone640 = [2]int{360, 640}
	Wide760  = [2]int{760, 800}
	Wide1040 = [2]int{1040, 800}
	Wide1600 = [2]int{1600, 900}
)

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
	{Name: "idle-dialer", Setup: func(h *Harness) { Office(h) }, Extra: [][2]int{Min, Phone568, Phone640, Wide760, Wide1600}},
	{Name: "suggestions", TextHeavy: true,
		Setup: func(h *Harness) {
			Office(h)
			h.Fake.SetContacts(
				contacts.ContactDraft{Name: "Alice Martin", Address: "602"},
				contacts.ContactDraft{Name: "Alice Bernard", Address: "sip:ab@sip.example.org"},
				contacts.ContactDraft{Name: "Alina Roy", Address: "710"})
			h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{{ID: 1, Direction: domain.DirectionIncoming, Missed: true, StartedAt: ago(h, 25*60), RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys"}})
		},
		Act: func(h *Harness) {
			h.Type("ali")
			h.Elapse(300)
			h.Fake.RunLanes()
			h.Step()
			h.Elapse(200)
		}, Extra: [][2]int{Wide760, Wide1600, Min}},
	{Name: "outgoing-ringing", Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.Outgoing(20, a, Alice, domain.CallRinging)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "incoming-solo", Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.Incoming(20, a, Bob)
	}, Extra: [][2]int{Min, Phone568, Phone640}},
	{Name: "incoming-over-active", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
		h.Fake.Incoming(21, a, Bob)
	}, Act: func(h *Harness) { showCalls(h) }},
	{Name: "one-active", Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) { showCalls(h) }, Extra: [][2]int{Min, Phone568, Phone640, Wide760, Wide1600}},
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
	}, Extra: [][2]int{Min, Phone568}},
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
	}, Extra: [][2]int{Min, Phone568}},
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
	{Name: "no-account", Setup: func(h *Harness) {}, Extra: [][2]int{Min, Wide760, Wide1600}},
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

// ago is the time of a history entry that began secs seconds before the store's clock.
func ago(h *Harness, secs int64) domain.Option[domain.Timestamp] {
	return domain.Some(domain.Timestamp(h.Fake.Now().Millis() - secs*1000))
}

// MoreStates are the situations added by the review of the first screens: an incoming call over each overlay, the error band, the
// recents of the wide dial, four calls at once.
var MoreStates = []State{
	{Name: "quit-incoming", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		showCalls(h)
		h.Fake.QuitConfirming()
		h.Settle()
		h.Fake.Incoming(21, h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap(), Bob)
		h.Settle()
	}, Extra: [][2]int{Min, Phone640}},
	{Name: "status-then-incoming", Setup: func(h *Harness) {
		Office(h)
	}, Act: func(h *Harness) {
		h.Click(uistr.T(h.Fake.Localizer(), uistr.ChipAccessLabel, i18n.A("state", uistr.T(h.Fake.Localizer(), uistr.ChipReady))))
		h.Settle()
		h.Fake.Incoming(21, h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap(), Bob)
		h.Settle()
	}, Extra: [][2]int{Min}},
	{Name: "shortcuts-then-incoming", Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
	}, Act: func(h *Harness) {
		h.Key(h.Win.Mod(), ui.KeySlash)
		h.Settle()
		h.Fake.Incoming(21, h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap(), Bob)
		h.Settle()
	}, Extra: [][2]int{Min}},
	{Name: "error-band", TextHeavy: true, Setup: func(h *Harness) {
		a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
		h.Fake.RegistrationFailed(a, 403, "Forbidden")
		h.Fake.AddAccount("Home", "bob", "sip.example.org")
	}, Act: func(h *Harness) {
		h.Win.ShowError(errors.New("The call could not be ended. Try again."))
		h.Settle()
	}, Extra: [][2]int{Min, Phone640}},
	{Name: "incoming-long-band", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		h.Fake.Incoming(20, a, `"Dr Jean-Baptiste Emmanuel de la Tour d'Auvergne-Lauraguais Saint-Exupéry" <sip:a.very.long.user.name.for.a.test@sip.extremely-long-subdomain.example-corporation.international>`)
	}, Act: func(h *Harness) {
		h.Win.ShowError(errors.New("The call could not be ended. Try again."))
		h.Settle()
	}, Extra: [][2]int{Min, Phone568}},
	{Name: "dial-recents", Setup: func(h *Harness) {
		Office(h)
		h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{
			{ID: 1, Direction: domain.DirectionIncoming, Missed: true, StartedAt: ago(h, 25*60), RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys"},
			{ID: 2, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: ago(h, 3*3600), RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont"},
			{ID: 3, Direction: domain.DirectionIncoming, Answered: true, StartedAt: ago(h, 30*3600), RemoteURI: "sip:602@sip.example.org", RemoteDisplay: "Alice Martin"},
		})
	}, Act: func(h *Harness) {
		h.Win.Go(shell.DestCalls)
		h.Win.Go(shell.DestDial)
		h.Settle()
	}, Extra: [][2]int{Wide760, Wide1600}},
	{Name: "four-calls", TextHeavy: true, Setup: func(h *Harness) {
		a := Office(h)
		active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
		h.Fake.Media(20, domain.MediaLocalHold)
		active(h, 21, a, Carl, domain.DirectionIncoming, 40)
		h.Fake.Media(21, domain.MediaLocalHold)
		active(h, 22, a, Bob, domain.DirectionOutgoing, 12)
		h.Fake.Incoming(23, a, `"Dora Lefèvre" <sip:+33987654321@sip.example.org>`)
	}, Act: func(h *Harness) { showCalls(h) }, Extra: [][2]int{Min}},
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

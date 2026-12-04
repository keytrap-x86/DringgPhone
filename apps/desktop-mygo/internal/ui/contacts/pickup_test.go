package contacts_test

import (
	"fmt"
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
)

// pickupProfile is the account of uitest.Office (the first account of a harness).
var pickupProfile = domain.UUID{0xB0, 1}

// pickupBook: Alice rings (an extension), Alina is on a call, Bob rings at an address with no extension, Carl is available.
func pickupBook() []ccontacts.ContactDraft {
	return []ccontacts.ContactDraft{
		{Name: "Alice Martin", Address: "602"},
		{Name: "Alina Roy", Address: "710"},
		{Name: "Bob Durand", Address: "sip:bob@sip.example.org"},
		{Name: "Carl Dupont", Address: "sip:1003@sip.example.org"},
	}
}

// presenceOf gives the first contacts these states, as the server's notifications would (the presence ids follow the book).
func (e *env) presenceOf(states ...domain.PresenceState) {
	e.h.Fake.Submit(func(en *app.Env) {
		for i, st := range states {
			e.pres.Apply(en.Store, domain.NewPresenceEvent(domain.PresenceID(i+1), e.a, st, "sip:x@sip.example.org", 200, ""))
		}
	})
	e.h.Fake.RunLanes()
	e.h.Fake.BumpPresence()
	e.h.Settle()
}

// pickupEnv is Contacts with the account's pickup code set to "**".
func pickupEnv(t *testing.T, lang string, w, hh int, dark bool, states ...domain.PresenceState) *env {
	t.Helper()
	e := open(t, lang, w, hh, dark, pickupBook()...)
	e.h.Fake.SetPickupCode(pickupProfile, "**", nil)
	e.h.Fake.RunLanes()
	e.h.Fake.Publish()
	e.h.Settle()
	e.presenceOf(states...)
	return e
}

func (e *env) pickupName(name string) string {
	return e.h.Fake.Localizer().P(i18n.PickupActionNamed, i18n.A("name", name))
}

var ringAndCall = []domain.PresenceState{domain.PresenceRinging, domain.PresenceInCall, domain.PresenceRinging, domain.PresenceAvailable}

func TestPickupStatusTexts(t *testing.T) {
	for lang, want := range map[string][2]string{"en": {"Ringing", "On a call"}, "fr": {"Sonne", "En communication"}} {
		t.Run(lang, func(t *testing.T) {
			e := pickupEnv(t, lang, 1040, 800, false, ringAndCall...)
			e.has("Alice Martin, 602, "+want[0], "Alina Roy, 710, "+want[1])
			// an unknown value of a later core shows no status, as before
			e2 := pickupEnv(t, lang, 1040, 800, false, domain.PresenceState(99))
			e2.hasNot(want[0], want[1])
		})
	}
}

// The action is on the ringing contact with an extension and on no other row.
func TestPickupActionOnlyOnTheRingingContact(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			e := pickupEnv(t, lang, 1040, 800, false, ringAndCall...)
			label := e.h.Fake.Localizer().P(i18n.PickupAction)
			e.has(e.pickupName("Alice Martin"), label)
			e.hasNot(e.pickupName("Alina Roy"), e.pickupName("Bob Durand"), e.pickupName("Carl Dupont"))
			if n := count2(e.h.TT.Texts(), label); n != 1 {
				t.Fatalf("%d pick-up buttons, want 1", n)
			}
			kittest.AssertAllNamed(t, e.h.TT)
		})
	}
}

func count2(texts []string, want string) (n int) {
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}

// Each condition false in turn hides the action (it is never shown disabled).
func TestPickupActionHiddenWhenAConditionFails(t *testing.T) {
	ok := func(t *testing.T) *env {
		e := pickupEnv(t, "en", 1040, 800, false, ringAndCall...)
		e.has(e.pickupName("Alice Martin"))
		return e
	}
	t.Run("not ringing", func(t *testing.T) {
		e := ok(t)
		e.presenceOf(domain.PresenceInCall)
		e.hasNot(e.pickupName("Alice Martin"))
	})
	t.Run("no code", func(t *testing.T) {
		e := ok(t)
		e.h.Fake.SetPickupCode(pickupProfile, "", nil)
		e.h.Fake.RunLanes()
		e.h.Fake.Publish()
		e.h.Settle()
		e.hasNot(e.pickupName("Alice Martin"))
	})
	t.Run("account not registered", func(t *testing.T) {
		e := ok(t)
		e.h.Fake.RegistrationFailed(e.a, 503, "Service Unavailable")
		e.h.Settle()
		e.hasNot(e.pickupName("Alice Martin"))
	})
	t.Run("no extension", func(t *testing.T) {
		e := ok(t)
		e.has("Bob Durand, sip:bob@sip.example.org, Ringing")
		e.hasNot(e.pickupName("Bob Durand"))
	})
	t.Run("no free line", func(t *testing.T) {
		e := ok(t)
		for i := domain.CallID(1); i <= 4; i++ {
			e.h.Fake.Connect(i, e.a, fmt.Sprintf("sip:90%d@sip.example.org", i), domain.DirectionOutgoing)
		}
		e.h.Settle()
		e.hasNot(e.pickupName("Alice Martin"))
	})
}

// Pressing it places one ordinary outgoing call to code + extension on the subscription's account, once; the call shows the contact
// and the label, never the dialled string; Calls is shown, as after a call from a contact. The call can be in the state before the
// placing intent answers (the engine reports it first) or after it: neither order shows the dialled string.
func TestPickupPlacesTheCall(t *testing.T) {
	for lang, label := range map[string]string{"en": "Picked up from Alice Martin", "fr": "Intercepté depuis Alice Martin"} {
		for _, callFirst := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s call-first-%v", lang, callFirst), func(t *testing.T) {
				e := pickupEnv(t, lang, 1040, 800, false, ringAndCall...)
				dialing := domain.NewCallStateEvent(10, e.a, domain.CallDialing, domain.DirectionOutgoing, "sip:**602@sip.example.org", 0, "")
				if callFirst {
					e.h.Fake.Rig.Engine.SetEventsBeforeMakeCallReturns([]domain.Event{dialing})
				}
				name := e.pickupName("Alice Martin")
				e.h.Click(name)
				_ = e.h.TT.Click(name) // a second press before the first one answered: ignored (the guard holds)
				if callFirst {
					e.h.Lanes()
				} else {
					e.h.Fake.RunLanes()
					e.h.Fake.Send(dialing)
					e.h.Step()
				}
				if n := count(e.h.Fake.Asked(), "place **602"); n != 1 {
					t.Fatalf("asked %v", e.h.Fake.Asked())
				}
				if want := fmt.Sprintf("makeCall:%d:**602", e.a); count(e.h.Fake.EngineCalls(), want) != 1 {
					t.Fatalf("engine %v, want one %q", e.h.Fake.EngineCalls(), want)
				}
				e.h.Settle()
				if e.h.Win.Current() != shell.DestCalls {
					t.Fatalf("the pickup shows %v, not the calls", e.h.Win.Current())
				}
				e.has(label)
				noDialString := func(when string) {
					t.Helper()
					for _, s := range e.h.TT.Texts() {
						if strings.Contains(s, "**602") {
							t.Fatalf("%s: the dial string is shown: %q", when, s)
						}
					}
				}
				noDialString("ringing")
				// the core reports the answering identity: the label stays; then the call ends
				e.h.Fake.Connect(10, e.a, `"Bob" <sip:1002@sip.example.org>`, domain.DirectionOutgoing)
				e.h.Settle()
				e.has(label)
				e.hasNot("Bob")
				e.h.Fake.End(10, e.a, `"Bob" <sip:1002@sip.example.org>`, domain.DirectionOutgoing, 200, "OK")
				e.h.Settle()
				noDialString("ended")
			})
		}
	}
}

// A refused or failed placement leaves no party behind, and a later call to the same string is not taken for the pickup.
func TestPickupFailureKeepsNothing(t *testing.T) {
	e := pickupEnv(t, "en", 1040, 800, false, ringAndCall...)
	e.h.Fake.Busy = true
	e.h.Click(e.pickupName("Alice Martin"))
	e.h.Lanes()
	e.h.Settle()
	if e.h.Win.Current() != shell.DestContacts {
		t.Fatalf("a failed call stays on Contacts: %v", e.h.Win.Current())
	}
	e.has("An account change is in progress. Try again in a moment.")
	e.h.Fake.Busy = false
	e.h.Click(e.pickupName("Alice Martin"))
	e.h.Lanes()
	e.h.Settle()
	if n := count(e.h.Fake.EngineCalls(), "makeCall"); n != 1 {
		t.Fatalf("engine %v", e.h.Fake.EngineCalls())
	}
}

// TestPickupSnapshots draws the list with a ringing contact (the action) and a contact on a call, light and dark, in both languages,
// narrow and wide (PNG files when DRINGGPHONE_SNAPSHOTS is set; see docs/ui-spec.md 4.8a).
func TestPickupSnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"en", "fr"} {
			for _, w := range []int{360, 1040} {
				th := "light"
				if dark {
					th = "dark"
				}
				name := fmt.Sprintf("pickup-contacts-%s-%s-%d", th, lang, w)
				t.Run(name, func(t *testing.T) {
					e := pickupEnv(t, lang, w, 640, dark, domain.PresenceRinging, domain.PresenceInCall, domain.PresenceAvailable, domain.PresenceOffline)
					e.h.Settle()
					e.has(e.pickupName("Alice Martin"))
					kittest.Snapshot(t, e.h.TT, name)
					kittest.AssertAllNamed(t, e.h.TT)
				})
			}
		}
	}
}

// A code with # and * is dialled as typed (the Go side of the placement refuses nothing of 0-9 * #).
func TestPickupCodeWithHashIsDialledAsTyped(t *testing.T) {
	e := open(t, "en", 1040, 800, false, pickupBook()...)
	e.h.Fake.SetPickupCode(pickupProfile, "*8#", nil)
	e.h.Fake.RunLanes()
	e.h.Fake.Publish()
	e.h.Settle()
	e.presenceOf(domain.PresenceRinging)
	e.h.Click(e.pickupName("Alice Martin"))
	e.h.Lanes()
	if want := fmt.Sprintf("makeCall:%d:*8#602", e.a); count(e.h.Fake.EngineCalls(), want) != 1 {
		t.Fatalf("engine %v, want %q", e.h.Fake.EngineCalls(), want)
	}
}

// With "dial the code alone" on for the account (a group pickup code), "Pick up" dials the code only: the contact's extension is not
// appended, and the call still shows the contact as the party.
func TestPickupDialsTheCodeAloneWhenTheAccountSaysSo(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, pickupBook()...)
	e.h.Fake.SetPickupCode(pickupProfile, "*8", nil)
	e.h.Fake.SetPickupAlone(pickupProfile, true, nil)
	e.h.Fake.RunLanes()
	e.h.Fake.Publish()
	e.h.Settle()
	e.presenceOf(domain.PresenceRinging)
	e.h.Click(e.pickupName("Alice Martin"))
	e.h.Lanes()
	calls := e.h.Fake.EngineCalls()
	if want := fmt.Sprintf("makeCall:%d:*8", e.a); count(calls, want) != 1 {
		t.Fatalf("engine %v, want %q", calls, want)
	}
	if bad := fmt.Sprintf("makeCall:%d:*8602", e.a); count(calls, bad) != 0 {
		t.Fatalf("the extension followed the code: %v", calls)
	}
}

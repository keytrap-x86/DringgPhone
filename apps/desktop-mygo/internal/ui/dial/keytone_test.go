package dial_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// Every way of dialling one key plays that key's tone once: a pad key, a key typed with the focus outside the field (digit and
// symbol), and a key typed into the field. "+", letters, a held 0, a paste and the backspace are silent.
func TestKeyTonesFollowTheDialledKeys(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := registered(t, uitest.Options{Lang: lang, W: 1040, H: 800})
		tones := func(want, what string) {
			t.Helper()
			if got := h.Fake.KeyTonesPlayed(); got != want {
				t.Fatalf("%s: %s: tones %q, want %q (field %q)", lang, what, got, want, field(h))
			}
		}
		h.Click("5") // a pad key; the focus is on it, not on text
		tones("5", "pad key")
		h.TT.Type("*") // a symbol typed outside the field (the window's observer)
		h.Step()
		h.Settle()
		tones("5*", "typed symbol")
		h.Type("#") // the field has the focus now
		tones("5*#", "symbol in the field")
		h.Type("1") // keys typed into the field, one after the other
		h.Type("2")
		tones("5*#12", "digits in the field")
		h.Type("a")
		h.Type("+")
		tones("5*#12", "a letter and + are silent")
		h.Key(0, ui.KeyTab) // the suggestions close, the keypad is back
		h.Click("3")
		h.Key(0, ui.Key7) // a digit typed with the focus on a pad key
		tones("5*#1237", "digit outside the field")
		h.Click(h.Fake.Localizer().T(i18n.DeleteLastCharacter))
		tones("5*#1237", "backspace is silent")
		if got := field(h); got != "5*#12a+3" {
			t.Fatalf("%s: field %q", lang, got)
		}
	}
}

func TestKeyTonesAreSilentForAPasteAndACallLink(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.TT.SetClipboard("602")
	h.TT.Command("paste")
	h.Step()
	h.Dial.Prefill("7")
	h.Settle()
	if got := h.Fake.KeyTonesPlayed(); got != "" {
		t.Fatalf("a paste or a call link played %q", got)
	}
}

// With the preference off nothing plays, at once, and the keys still dial.
func TestKeyTonesOff(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800})
	h.Fake.SetKeyTones(false)
	h.Settle()
	h.Click("5")
	h.Key(0, ui.Key6)
	if got := h.Fake.KeyTonesPlayed(); got != "" || field(h) != "56" {
		t.Fatalf("off: tones %q, field %q", got, field(h))
	}
	h.Fake.SetKeyTones(true)
	h.Settle()
	h.Type("7") // the field took the focus with the first typed key
	if got := h.Fake.KeyTonesPlayed(); got != "7" {
		t.Fatalf("on again: tones %q", got)
	}
}

// During a call, pressing the in-call keypad or the dial pad (sending tones or dialling a second number) plays key tones,
// still respecting the Key Tones preference.
func TestKeyTonesPlayDuringACall(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 900})
	a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
	h.Fake.Connect(20, a, "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	loc := h.Fake.Localizer()
	// Open the in-call keypad on Calls and press a key.
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Click(loc.T(i18n.Keypad))
	h.Click("3")
	// Switch to Dial: pad sends tones by default while a call is on the speaker.
	h.Win.Go(shell.DestDial)
	h.Settle()
	if h.Win.Current() != shell.DestDial {
		t.Fatalf("not on the dialler: %v", h.Win.Current())
	}
	h.Click("5") // a tone to the call from the Dial pad
	h.Click(loc.T(i18n.DialNewCall))
	h.Click("9") // builds a second number while the call is live
	if got := h.Dial.Text(); got != "9" {
		t.Fatalf("dial mode: field %q", got)
	}
	if got := h.Fake.KeyTonesPlayed(); got != "359" {
		t.Fatalf("key tones during a call: %q, want %q", got, "359")
	}
	// Turning the preference off silences in-call tones too.
	h.Fake.SetKeyTones(false)
	h.Settle()
	h.Click("8")
	if got := h.Fake.KeyTonesPlayed(); got != "359" {
		t.Fatalf("key tones with preference off during a call: %q, want %q", got, "359")
	}
}

// A held 0 types "+", which has no tone; a call that rings silences the keys like a live one (the ringtone is not covered).
func TestKeyTonesAreSilentForAHeldZeroAndWhileACallRings(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800})
	var zero ui.Rect
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && len(a.Name) > 0 && a.Name[0] == '0' {
			zero = a.Bounds
		}
	}
	if zero.W == 0 {
		t.Fatalf("no 0 key in %v", h.TT.Texts())
	}
	x, y := zero.X+zero.W/2, zero.Y+zero.H/2
	h.TT.Press(x, y)
	h.Step()
	h.Elapse(700)
	h.TT.Release(x, y)
	h.Step()
	h.Settle()
	if got := h.Fake.KeyTonesPlayed(); got != "" || field(h) != "+" {
		t.Fatalf("a held 0: tones %q, field %q", got, field(h))
	}
	h.Click("4")
	if got := h.Fake.KeyTonesPlayed(); got != "4" {
		t.Fatalf("a key after the held 0: tones %q", got)
	}
	a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
	h.Fake.Incoming(30, a, "sip:603@sip.example.org")
	h.Settle()
	h.Win.Go(shell.DestDial) // the ringing call may have taken the screen
	h.Settle()
	h.Key(0, ui.Key6) // typed: the keys may have given way to the card of the ringing call
	if got := h.Fake.KeyTonesPlayed(); got != "4" || field(h) != "+46" {
		t.Fatalf("while a call rings: tones %q, field %q", got, field(h))
	}
}

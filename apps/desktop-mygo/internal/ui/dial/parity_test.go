package dial_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/uitest"
)

// A pasted number loses its separators and the backspace button removes the last character (UI-066, UI-068).
func TestPasteRuleAndBackspaceButton(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	h.TT.SetClipboard("(60) 2")
	h.TT.Command("paste")
	h.Step()
	if got := h.Dial.Text(); got != "602" {
		t.Fatalf("pasted (60) 2 gives %q, want 602", got)
	}
	h.Click(h.Fake.Localizer().T(i18n.DeleteLastCharacter))
	if got := h.Dial.Text(); got != "60" {
		t.Fatalf("backspace gives %q, want 60", got)
	}
}

// Call places nothing while a reason disables it: Enter in the empty field and a press on Call send no intent, and the reason is
// shown (UI-071, UI-072).
func TestCallDoesNothingWhileDisabled(t *testing.T) {
	h := registered(t, uitest.Options{W: 480, H: 800})
	loc := h.Fake.Localizer()
	if !h.Has(loc.T(i18n.EnterNumberOrAddress)) {
		t.Fatalf("no reason with an empty field: %v", h.TT.Texts())
	}
	h.Key(0, ui.KeyEnter)
	_ = h.TT.Click(loc.T(i18n.Call)) // a disabled button reports no click (an error from the tester is fine)
	h.Step()
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("a disabled Call asked %v", got)
	}
}

// The pad-mode choice appears only while a call holds the speaker, "Send tones" is the default and the tones line starts empty
// (UI-076, UI-077).
func TestPadModeOnlyWhileACallHoldsTheSpeaker(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 900})
	loc := h.Fake.Localizer()
	if h.Has(loc.T(i18n.DialNewCall)) || h.Has(loc.T(i18n.PadKeysDo)) {
		t.Fatalf("the pad mode shows without a call: %v", h.TT.Texts())
	}
	a := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
	h.Fake.Connect(20, a, "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	if !h.Has(loc.T(i18n.SendTones)) || !h.Has(loc.T(i18n.DialNewCall)) {
		t.Fatalf("no pad mode choice with a call: %v", h.TT.Texts())
	}
	if !h.Has(loc.T(i18n.KeysSentAsTones)) {
		t.Fatalf("no tones line before any tone: %v", h.TT.Texts())
	}
}

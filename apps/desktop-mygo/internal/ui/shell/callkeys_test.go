package shell_test

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// M7: the call shortcuts work from every destination while a call is live, on the call the docked bar shows (the one on the
// speaker), or, on Calls, the one its card shows; none of them answers, declines or hangs up.
func TestCallShortcutsWorkFromEveryDestination(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	// call 20 is held and was the one the user picked on Calls; call 21 is on the speaker
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Fake.Connect(21, a, uitest.Carl, domain.DirectionIncoming)
	h.Settle()
	mod := ui.Super
	for _, d := range []shell.DestID{shell.DestDial, shell.DestHistory, shell.DestContacts, shell.DestSettings} {
		h.Win.Go(d)
		h.Settle()
		before := len(h.Fake.Asked())
		h.Key(mod|ui.Shift, ui.KeyM)
		got := h.Fake.Asked()[before:]
		if !slices.Equal(got, []string{"mute 21"}) {
			t.Fatalf("from %v: asked %v (the bar's call, the speaker's, is the one)", d, got)
		}
	}
	h.Win.Go(shell.DestHistory)
	before := len(h.Fake.Asked())
	h.Key(mod|ui.Shift, ui.KeyH)
	if got := h.Fake.Asked()[before:]; !slices.Equal(got, []string{"hold 21"}) {
		t.Fatalf("hold: asked %v", got)
	}
}

// Keypad, transfer and the cycling of the calls bring Calls forward from the other destinations.
func TestCallShortcutsBringCallsForward(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Fake.Connect(21, a, uitest.Carl, domain.DirectionIncoming)
	h.Settle()
	mod := ui.Super
	// keypad and transfer bring Calls forward
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Key(mod|ui.Shift, ui.KeyK)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || !h.Has(uistr.T(tr(h), uistr.DTMFHeading, i18n.A("name", "Carl Dupont"))) {
		t.Fatalf("keypad from Dial: at %v", h.Win.Current())
	}
	h.Win.Go(shell.DestHistory)
	h.Key(mod|ui.Shift, ui.KeyT)
	h.Settle()
	if h.Win.Current() != shell.DestCalls || !h.Has(tr(h).Tr(i18n.TransferCallWith, i18n.A("name", "Carl Dupont"))) {
		t.Fatalf("transfer from History: at %v", h.Win.Current())
	}
	// next and previous call from elsewhere bring Calls forward as well
	h.Win.Go(shell.DestDial)
	h.Key(mod, ui.KeyBracketRight)
	h.Settle()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("next call from Dial: at %v", h.Win.Current())
	}
	// no shortcut answers, declines or hangs up
	for _, got := range h.Fake.Asked() {
		if len(got) >= 6 && (got[:6] == "answer" || got[:6] == "hangup") {
			t.Errorf("a shortcut asked %q", got)
		}
	}
}

// On Calls, the shortcuts act on the call the card shows, not the speaker's.
func TestCallShortcutsOnCallsActOnTheCardsCall(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Fake.Connect(21, a, uitest.Carl, domain.DirectionIncoming)
	h.Settle()
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Key(ui.Super, ui.KeyBracketLeft) // the card moves to the other call
	h.Settle()
	before := len(h.Fake.Asked())
	h.Key(ui.Super|ui.Shift, ui.KeyM)
	got := h.Fake.Asked()[before:]
	if !slices.Equal(got, []string{"mute 20"}) { // the card moved from the speaker's call (21) to the previous one (20)
		t.Fatalf("asked %v", got)
	}
}

// With no live call the shortcuts do nothing.
func TestCallShortcutsAreInertWithoutACall(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	h.Key(ui.Super|ui.Shift, ui.KeyM)
	h.Key(ui.Super|ui.Shift, ui.KeyK)
	if len(h.Fake.Asked()) != 0 || h.Win.Current() != shell.DestDial {
		t.Fatalf("asked %v, at %v", h.Fake.Asked(), h.Win.Current())
	}
}

// M8: the key caps of the hints and the sheet come from the table, per OS and language.
func TestKeyCapsComeFromTheTable(t *testing.T) {
	cases := []struct {
		os   kit.OS
		lang string
		want string
	}{
		{kit.Darwin, "en", "Cmd+Shift+M"}, {kit.Darwin, "fr", "Cmd+Maj+M"},
		{kit.Windows, "en", "Ctrl+Shift+M"}, {kit.Windows, "fr", "Ctrl+Maj+M"},
		{kit.Linux, "fr", "Ctrl+Maj+M"},
	}
	for _, c := range cases {
		h, _ := newH(t, uitest.Options{W: 480, H: 800, OS: c.os, Lang: c.lang})
		mute, _, _, _ := h.Win.Hints()
		if mute != c.want {
			t.Errorf("%s %s: %q, want %q", c.os, c.lang, mute, c.want)
		}
	}
}

// A bare digit typed while the focus is on a control that takes no text sends the tone and says so for a moment.
func TestTypedDigitConfirmsTheToneWithAFocusedControl(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := uitest.New(t, uitest.Options{W: 480, H: 800, Lang: lang})
		a := uitest.Office(h)
		h.Settle()
		withCall(h, a)
		h.Win.Go(shell.DestHistory) // not Dial, not the keypad of Calls: the line is the confirmation
		h.Settle()
		h.Click(tr(h).T(i18n.TabContacts)) // the focus is on a nav item
		h.Win.Go(shell.DestHistory)
		h.Key(0, ui.Key5)
		h.Fake.RunLanes()
		h.Step()
		if !slices.Contains(h.Fake.Asked(), "dtmf 20 5") {
			t.Fatalf("%s: asked %v", lang, h.Fake.Asked())
		}
		want := uistr.T(tr(h), uistr.ToneSent, i18n.A("tone", "5"))
		if !h.Has(want) {
			t.Fatalf("%s: no %q: %v", lang, want, h.TT.Texts())
		}
		h.Elapse(2000)
		if h.Has(want) {
			t.Errorf("%s: the confirmation stays", lang)
		}
	}
}

// After a hang up the focus goes to the dial field when no call is left; with another call live the user stays where they are.
func TestFocusAfterHangUp(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	loc := tr(h)
	withCall(h, a)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Click(loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin")))
	h.Settle()
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "") // the engine reports the end
	h.Settle()
	if h.Win.Current() != shell.DestDial || !h.TT.Focused(uistr.T(loc, uistr.DialPlaceholder)) {
		t.Fatalf("after the hang up: at %v, field focused %v", h.Win.Current(), h.TT.Focused(uistr.T(loc, uistr.DialPlaceholder)))
	}
	// two calls: ending one leaves the user on Calls
	h2, a2 := newH(t, uitest.Options{W: 480, H: 800})
	withCall(h2, a2)
	h2.Fake.Connect(21, a2, uitest.Carl, domain.DirectionIncoming)
	h2.Win.Go(shell.DestCalls)
	h2.Settle()
	h2.Click(tr(h2).Tr(i18n.HangUpCallWith, i18n.A("name", "Carl Dupont")))
	h2.Settle()
	h2.Fake.End(21, a2, uitest.Carl, domain.DirectionIncoming, 0, "")
	h2.Settle()
	if h2.Win.Current() != shell.DestCalls {
		t.Fatalf("with another call live the user was moved to %v", h2.Win.Current())
	}
}

// Escape closes the status popover and the focus goes back to the chip; cancelling the quit confirmation gives the focus back to
// where it was.
func TestFocusReturnsAfterTheOverlays(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	loc := tr(h)
	chip := uistr.T(loc, uistr.ChipAccessLabel, i18n.A("state", uistr.T(loc, uistr.ChipReady)))
	h.Click(chip)
	h.Settle()
	h.Key(0, ui.KeyEscape)
	h.Settle()
	if !h.TT.Focused(chip) {
		t.Error("the focus did not return to the status chip")
	}
	withCall(h, a)
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Click("5") // the focus is on a pad key
	h.Key(ui.Super, ui.KeyQ)
	h.Settle()
	h.Click(loc.T(i18n.Cancel))
	h.Settle()
	if h.Fake.Quit.Cancelled != 1 {
		t.Fatalf("not cancelled: %+v", h.Fake.Quit)
	}
	if !h.TT.Focused(uistr.T(loc, uistr.DialPlaceholder)) {
		t.Error("after Cancel the focus is not on the dial field")
	}
}

// The engine line of the status panel names the engine once and the state in a word: "Phone engine: ready", never "Engine: Engine ready".
func TestStatusPanelEngineLine(t *testing.T) {
	for lang, want := range map[string]string{"en": "Phone engine: ready", "fr": "Moteur t\u00e9l\u00e9phonique\u00a0: pr\u00eat"} {
		h := uitest.New(t, uitest.Options{W: 480, H: 800, Lang: lang})
		uitest.Office(h)
		h.Settle()
		h.Key(ui.Super|ui.Shift, ui.KeyS)
		h.Settle()
		if !h.Has(want) {
			t.Errorf("%s: no %q in the panel: %v", lang, want, h.TT.Texts())
		}
		if lang == "en" && hasSub(h, "Engine: Engine") {
			t.Error("the doubled engine word is back")
		}
	}
}

func dtmfs(h *uitest.Harness) (n int) {
	for _, a := range h.Fake.Asked() {
		if len(a) >= 4 && a[:4] == "dtmf" {
			n++
		}
	}
	return n
}

// During a live call, "*", "#" and "+" typed into a text field (the dial field, the transfer target) are characters of the field and
// send no tone; with no text focus the same keys are tones.
func TestSymbolsTypedInATextFieldAreNotTones(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	withCall(h, a)
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Type("5*#+7") // the dial field has the focus
	h.Fake.RunLanes()
	if got := h.Dial.Text(); got != "5*#+7" || dtmfs(h) != 0 {
		t.Fatalf("dial field %q, tones asked %v", got, h.Fake.Asked())
	}
	// control: the focus on a pad key, a button that takes no text: tones
	h.Click("5")
	h.TT.Type("*")
	h.Step()
	h.TT.Type("#")
	h.Step()
	h.Fake.RunLanes()
	if dtmfs(h) < 3 { // the click on 5 is a tone too
		t.Fatalf("with no text focus the keys are tones: asked %v", h.Fake.Asked())
	}
	// the transfer target of Calls
	h2, a2 := newH(t, uitest.Options{W: 1040, H: 800})
	withCall(h2, a2)
	h2.Win.Go(shell.DestCalls)
	h2.Settle()
	loc := tr(h2)
	h2.Click(loc.Tr(i18n.TransferCallWith, i18n.A("name", "Alice Martin")))
	h2.Click(loc.T(i18n.TransferDestination))
	h2.Type("7*#+1")
	h2.Fake.RunLanes()
	if dtmfs(h2) != 0 {
		t.Fatalf("tones sent while typing the transfer target: %v", h2.Fake.Asked())
	}
}

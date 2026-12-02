package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// Every scenario here presses REAL controls (a click on the button with the accessible name, never Window.Answer or HangUp) while the
// fake core keeps the first intent in flight (a click only steps the UI: the lanes run on Settle, so the call is still ringing or
// active in the snapshot). A second press through another host of the same action (surface card, short form, page card, the card in
// the quit dialog, docked bar, pinned bar) must not send a second intent: the window owns one latch and one in-flight table.

// count is the number of intents of this kind the UI submitted ("answer 21", "hangup 20").
func (w *win) count(prefix string) (n int) {
	for _, s := range w.Fake.Asked() {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// inFlight lets the UI draw a few frames (no lane runs) and checks that the first intent of the call is still waiting on the CALL lane,
// so the call is still ringing or active in the snapshot the second press sees.
func (w *win) inFlight(call domain.CallID) {
	w.T.Helper()
	for i := 0; i < 3; i++ {
		w.Elapse(300)
	}
	if w.Fake.Pending() == 0 {
		w.T.Fatalf("the first intent is not in flight any more (asked %v)", w.Fake.Asked())
	}
	if _, ok := w.Fake.Snapshot().State.Calls[call]; !ok {
		w.T.Fatalf("call %d is gone", call)
	}
}

// hangUps are the on-screen buttons whose name says hang up.
func hangUps(w *win) (out []string) {
	for _, x := range w.TT.AccessAll() {
		if x.Role == ui.RoleButton && strings.Contains(strings.ToLower(x.Name), "hang up") && x.Bounds.W > 0 && x.Bounds.H > 0 {
			out = append(out, x.Name)
		}
	}
	return out
}

func TestDoubleAnswerAcrossSurfaceAndShortForm(t *testing.T) { // S1
	w := newWin(t, uitest.Options{W: 360, H: 800})
	a := w.office()
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Settle()
	answer, _ := w.bob()
	w.Click(answer)
	w.Click(answer) // the same host
	if got := w.count("answer 21"); got != 1 {
		t.Fatalf("same host answered %d times", got)
	}
	w.TT.SetSize(360, 330) // the surface becomes the short form: another host with its own guard
	w.inFlight(21)
	if len(w.buttons(answer)) != 1 {
		t.Fatalf("answer buttons: %d %v", len(w.buttons(answer)), w.TT.Texts())
	}
	w.Click(answer)
	if got := w.count("answer 21"); got != 1 {
		t.Errorf("answers across the surface and the short form: %d (%v)", got, w.Fake.Asked())
	}
}

func TestDoubleAnswerAcrossPageAndQuitDialog(t *testing.T) { // S2
	w := newWin(t, uitest.Options{W: 480, H: 800})
	a := w.office()
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Settle()
	answer, _ := w.bob()
	w.Click(answer)
	w.Key(ui.Super, ui.KeyQ) // the quit dialog hosts the card
	w.inFlight(21)
	if len(w.buttons(answer)) != 1 {
		t.Fatalf("answer buttons: %d", len(w.buttons(answer)))
	}
	w.Click(answer)
	if got := w.count("answer 21"); got != 1 {
		t.Errorf("answers across the page and the quit dialog: %d (%v)", got, w.Fake.Asked())
	}
}

func TestDoubleDeclineAcrossQuitDialogAndPage(t *testing.T) { // S2b
	w := newWin(t, uitest.Options{W: 480, H: 800})
	a := w.office()
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Settle()
	_, decline := w.bob()
	w.Key(ui.Super, ui.KeyQ)
	w.Elapse(300)
	w.Click(decline)
	w.Click(w.loc.T(i18n.Cancel))
	w.inFlight(21)
	w.Click(decline)
	if got := w.count("hangup 21"); got != 1 {
		t.Errorf("declines across the quit dialog and the page: %d (%v)", got, w.Fake.Asked())
	}
}

func TestDoubleHangUpFromDockedBarAndCard(t *testing.T) { // S3
	w := newWin(t, uitest.Options{W: 480, H: 800})
	a := w.office()
	w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	w.Settle()
	if w.Win.Current() != shell.DestDial {
		t.Fatalf("on %v", w.Win.Current())
	}
	bar := hangUps(w)
	if len(bar) == 0 {
		t.Fatal("no Hang up on the docked bar")
	}
	w.Click(bar[0])
	w.Key(ui.Super, ui.Key1) // the phone item: the calls while one is live
	w.inFlight(20)
	if w.Win.Current() != shell.DestCalls {
		t.Fatalf("on %v", w.Win.Current())
	}
	card := hangUps(w)
	if len(card) == 0 {
		t.Fatal("no Hang up on the card")
	}
	w.Click(card[0])
	if got := w.count("hangup 20"); got != 1 {
		t.Errorf("hang ups across the docked bar and the card: %d (%v)", got, w.Fake.Asked())
	}
}

func TestDoubleHangUpFromCardAndPinnedBar(t *testing.T) { // S5
	w := newWin(t, uitest.Options{W: 360, H: 800})
	a := w.office()
	w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	w.Settle()
	w.at(shell.DestCalls)
	tall := hangUps(w)
	if len(tall) == 0 {
		t.Fatal("no Hang up on the card")
	}
	w.Click(tall[0])
	w.TT.SetSize(360, 380) // the pinned bar takes over
	w.inFlight(20)
	short := hangUps(w)
	if len(short) == 0 {
		t.Fatal("no Hang up on the pinned bar")
	}
	w.Click(short[0])
	if got := w.count("hangup 20"); got != 1 {
		t.Errorf("hang ups across the card and the pinned bar: %d (%v)", got, w.Fake.Asked())
	}
}

// A refused Answer arms the controls again once, through real controls: the second press goes out (one more intent, in flight again),
// a third press while that one is in flight does not.
func TestFailedAnswerRearmsExactlyOnce(t *testing.T) {
	w := newWin(t, uitest.Options{W: 480, H: 800})
	a := w.office()
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Settle()
	w.Fake.Rig.Engine.FailNext("answer", domain.NewEngineError(domain.ErrSip, "refused"), 1)
	answer, _ := w.bob()
	w.Click(answer)
	w.Click(answer)
	if got := w.count("answer 21"); got != 1 {
		t.Fatalf("before the failure: %d answers", got)
	}
	w.Fake.Settle() // the lane runs: the engine refuses, the controls are armed again
	w.Step()
	if got := w.count("answer 21"); got != 1 {
		t.Fatalf("the failure sent another answer: %d", got)
	}
	if len(w.buttons(answer)) != 1 {
		t.Fatalf("no Answer button after the failure: %v", w.TT.Texts())
	}
	w.Elapse(700) // the 600 ms guard of the control
	w.Click(answer)
	w.Click(answer)
	if got := w.count("answer 21"); got != 2 {
		t.Errorf("after the failure the controls must send exactly one more answer: %d (%v)", got, w.Fake.Asked())
	}
}

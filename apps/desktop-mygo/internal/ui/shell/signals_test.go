package shell_test

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"dringgphone/desktop/internal/ui/vm"
)

func count(h *uitest.Harness, prefix string) (n int) {
	for _, a := range h.Fake.Asked() {
		if len(a) >= len(prefix) && a[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}

// ---- R1: an intent in flight is sent once, whichever control asks ----

func TestAnswerAndHangUpAreSentOncePerCall(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Fake.Incoming(22, a, uitest.Carl)
	h.Settle()
	// three hosts (card, bar, quit dialog) all end in the window: the second request of the same kind is ignored
	h.Win.Answer(21)
	h.Win.Answer(21)
	if n := count(h, "answer 21"); n != 1 {
		t.Fatalf("answer sent %d times", n)
	}
	// another call is independent
	h.Win.Answer(22)
	if n := count(h, "answer 22"); n != 1 {
		t.Fatalf("the other call: %d", n)
	}
	h.Win.HangUp(21)
	h.Win.HangUp(21)
	if n := count(h, "hangup 21"); n != 1 {
		t.Fatalf("hang up sent %d times", n)
	}
	if n := count(h, "hangup 22"); n != 0 {
		t.Fatalf("a hang up of the other call: %d", n)
	}
}

func TestAnAnswerThatFailedCanBeRetriedOnce(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	h.Fake.Rig.Engine.FailNext("answer", domain.NewEngineError(domain.ErrSip, "refused"), 1)
	h.Win.Answer(21)
	h.Win.Answer(21)
	h.Lanes()
	h.Settle()
	h.Win.Answer(21) // the failure re-armed it
	h.Win.Answer(21)
	h.Lanes()
	if n := count(h, "answer 21"); n != 2 {
		t.Fatalf("answer asked %d times, want the first and one retry", n)
	}
}

// ---- A4: the badges of the navigation say what they mean ----

func TestNavBadgeTonesAndMeanings(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, a := newH(t, uitest.Options{Lang: lang, W: 480, H: 800})
			withCall(h, a)
			l := tr(h)
			title := l.Tr(i18n.TabCallsCount, i18n.A("n", 1))
			var found bool
			for _, x := range h.TT.AccessAll() {
				if x.Name != title && len(x.Name) > len(title) && x.Name[:len(title)] == title {
					found = true
				}
			}
			if !found {
				t.Fatalf("the phone item does not say the call is in progress: %v", h.TT.Texts())
			}
			items := vm.NavItems(l, h.Fake.Rig.Store.State())
			if items[0].BadgeTone != kit.NavBadgeLive || items[1].BadgeTone != kit.NavBadgeAlert {
				t.Fatalf("tones: calls %v, history %v", items[0].BadgeTone, items[1].BadgeTone)
			}
		})
	}
}

// ---- B6: the quit asker ----

func TestTheQuitAskerIsRegisteredOnce(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	n := h.Fake.QuitAskerRegistrations()
	if n != 1 {
		t.Fatalf("registered %d times", n)
	}
	for i := 0; i < 5; i++ {
		h.Step()
		h.Win.Go(shell.DestCalls)
		h.Win.Go(shell.DestDial)
	}
	if h.Fake.QuitAskerRegistrations() != n {
		t.Fatalf("registered again per render: %d", h.Fake.QuitAskerRegistrations())
	}
}

// a stub destination that holds work: it keeps every proceed it is given
type dirty struct {
	shell.Destination
	proceeds []func()
	dirty    bool
}

func (d *dirty) CanLeave(proceed func()) bool {
	if !d.dirty {
		return true
	}
	d.proceeds = append(d.proceeds, proceed)
	return false
}

func newDirty(h *uitest.Harness) *dirty {
	d := &dirty{Destination: h.Win.Dest(shell.DestDial), dirty: true}
	h.Win.Register(d)
	return d
}

func TestNativeQuitWithUnsavedWorkIsRefusedAndOnlyTheNewestProceedQuits(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	d := newDirty(h)
	shown := h.Fake.Window().Shown
	h.Fake.NativeQuit()
	if h.Fake.Quit.Started != 0 || len(d.proceeds) != 1 {
		t.Fatalf("not refused: %+v, %d questions", h.Fake.Quit, len(d.proceeds))
	}
	if h.Fake.Window().Shown != shown+1 {
		t.Fatal("the window was not brought forward")
	}
	h.Fake.NativeQuit() // the user quits again while the question shows
	if len(d.proceeds) != 2 {
		t.Fatalf("%d questions", len(d.proceeds))
	}
	d.proceeds[0]() // the older question: nothing
	if h.Fake.Quit.Started != 0 {
		t.Fatal("an older proceed quit the app")
	}
	d.dirty = false // Discard: the destination is clean and the newest proceed starts the quit over
	d.proceeds[1]()
	if h.Fake.Quit.Started != 1 {
		t.Fatalf("the newest proceed did not quit: %+v", h.Fake.Quit)
	}
}

func TestKeepEditingLeavesTheAppAndALaterQuitAsksAgain(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	d := newDirty(h)
	h.Fake.NativeQuit() // Keep editing: the proceed is never called
	h.Fake.TrayQuit()
	if h.Fake.Quit.Started != 0 || len(d.proceeds) != 2 {
		t.Fatalf("%+v, %d questions", h.Fake.Quit, len(d.proceeds))
	}
}

func TestAQuitWithTheWindowClosedToTheTrayIsNotBlocked(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	newDirty(h)
	h.Win.Unbind() // the window was closed to the tray
	h.Fake.TrayQuit()
	if h.Fake.Quit.Started != 1 {
		t.Fatalf("the tray's Quit was held by a guard nobody can answer: %+v", h.Fake.Quit)
	}
}

func TestAQuitWithNothingDirtyGoesStraightThrough(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	h.Fake.NativeQuit()
	if h.Fake.Quit.Started != 1 {
		t.Fatalf("%+v", h.Fake.Quit)
	}
}

// a live call: the OS quit asks in the window (the asker is not consulted by it) and the destination's guard is asked by the window
// when the user confirms
func TestNativeQuitWithALiveCallAsksTheCallQuestion(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	withCall(h, a)
	d := newDirty(h)
	h.Fake.NativeQuit()
	h.Settle()
	if len(d.proceeds) != 0 {
		t.Fatal("the asker was consulted before the live-call question")
	}
	if !h.Has(tr(h).Tn(i18n.QuitConfirmation, 1)) {
		t.Fatalf("no live-call question: %v", h.TT.Texts())
	}
}

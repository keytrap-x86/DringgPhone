package shell_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// Parity rows UI-061, UI-272: actual popup content, headless only.
func TestIncomingPopupContentAndSharedAnswer(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-dark-%t", lang, dark), func(t *testing.T) {
				h, a := newH(t, uitest.Options{Lang: lang, Dark: dark, W: 480, H: 800, ReduceMotion: true})
				h.Fake.Incoming(20, a, uitest.Bob)
				h.Settle()
				opened := 0
				popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, func() { opened++ }) }, kittest.Options{W: int(380), H: int(148), Dark: dark, Locale: lang, ReduceMotion: true})
				loc := h.Fake.Localizer()
				answer := loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand"))
				decline := loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Bob Durand"))
				for _, name := range []string{answer, decline} {
					info, ok := popup.Access(name)
					if !ok || info.Bounds.X < 0 || info.Bounds.Y < 0 || info.Bounds.X+info.Bounds.W > 380.5 || info.Bounds.Y+info.Bounds.H > 148.5 {
						t.Fatalf("button %q: found=%t bounds=%+v", name, ok, info.Bounds)
					}
				}
				kittest.Snapshot(t, popup, fmt.Sprintf("incoming-panel-%s-dark-%t", lang, dark))
				h.Fake.OnUI("answer in popup", func() {
					if err := popup.Click(answer); err != nil {
						t.Fatal(err)
					}
					popup.Frame()
				})
				if opened != 1 || !slices.Contains(h.Fake.Asked(), "answer 20") {
					t.Fatalf("opened=%d asks=%v", opened, h.Fake.Asked())
				}
				// The main card is still ringing until its event arrives. A click on
				// either main action must not submit another answer OR a decline.
				h.Click(decline)
				asks := h.Fake.Asked()
				if slices.Contains(asks, "hangup 20") {
					t.Fatalf("main declined after popup answered: %v", asks)
				}
				if n := len(slices.DeleteFunc(slices.Clone(asks), func(s string) bool { return s != "answer 20" })); n != 1 {
					t.Fatalf("%d answers: %v", n, asks)
				}
			})
		}
	}
}

func TestIncomingPopupDoesNotAcknowledgeHiddenMainMissedCalls(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Win.Unbind()
	h.Fake.PumpUI()
	h.Fake.Incoming(19, a, uitest.Alice)
	h.Fake.End(19, a, uitest.Alice, domain.DirectionIncoming, 487, "Cancelled")
	before := len(h.Fake.Snapshot().State.MissedCalls)
	if before != 1 {
		t.Fatalf("missed calls before popup: %d", before)
	}
	h.Fake.Incoming(20, a, uitest.Bob)
	popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, nil) }, kittest.Options{W: 380, H: 148})
	popup.Frame()
	h.Fake.Settle()
	if after := len(h.Fake.Snapshot().State.MissedCalls); after != before {
		t.Fatalf("popup acknowledged missed calls: before=%d after=%d", before, after)
	}
}

func TestIncomingPopupDeclineBeforeMainHasEverRendered(t *testing.T) {
	f := uitest.NewFake(t, "en")
	a, _ := f.AddAccount("Office", "alice", "sip.example.org")
	f.Register(a)
	f.Incoming(20, a, uitest.Bob)
	w := shell.New(shell.Deps{Core: f, Themes: theme.NewManager(&prefs.Memory{}, "", nil), OS: kit.Darwin})
	popup := kittest.New(t, func(c *ui.Context) { w.PopupView(c, nil) }, kittest.Options{W: 380, H: 148})
	popup.Advance(time.Second)
	popup.Frame()
	f.OnUI("decline shortcut before main opens", func() { popup.Key(ui.Super, ui.KeyD); popup.Frame() })
	if !slices.Contains(f.Asked(), "hangup 20") {
		t.Fatalf("asks %v", f.Asked())
	}
	f.Settle() // callback must not dereference an absent main-window snapshot
}

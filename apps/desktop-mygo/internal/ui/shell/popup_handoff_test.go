package shell_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

const popHID = "hof_66666666666666666666666666666666"

func popHandoff(phase intents.HandoffTargetPhase) intents.HandoffSnapshot {
	return intents.HandoffSnapshot{Incoming: []intents.IncomingHandoff{{ID: popHID, AccountID: "acc_33333333333333333333333333333333",
		From:       domain.HandoffDevice{InstallationID: "ins_22222222222222222222222222222222", Name: "Pixel 8", Kind: "mobile"},
		CallerName: "Zoé Leroy", CallerNumber: "0612345678", Phase: phase}}}
}

func countAsked(asks []string, prefix string) int {
	return len(slices.DeleteFunc(slices.Clone(asks), func(s string) bool { return !strings.HasPrefix(s, prefix) }))
}

// The incoming panel (the popup of a hidden or unfocused main window) presents an incoming handoff as it presents a ringing
// call: the takeover card in its popup form; Take over is sent once (popup, main card and shortcut share the latch) and brings
// the main window forward; the panel is empty as soon as the handoff leaves Incoming.
func TestIncomingPopupForAHandoff(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-dark-%t", lang, dark), func(t *testing.T) {
				h, _ := newH(t, uitest.Options{Lang: lang, Dark: dark, W: 480, H: 800, ReduceMotion: true})
				h.Fake.SetHandoff(popHandoff(intents.TargetIncoming), intents.HandoffInputs{})
				h.Settle()
				opened := 0
				popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, func() { opened++ }) }, kittest.Options{W: 380, H: 148, Dark: dark, Locale: lang, ReduceMotion: true})
				loc := h.Fake.Localizer()
				take := loc.H(i18n.TakeOverCallFrom, i18n.A("name", "Zoé Leroy"), i18n.A("device", "Pixel 8"))
				decline := loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Zoé Leroy"))
				for _, name := range []string{take, decline} {
					info, ok := popup.Access(name)
					if !ok || info.Bounds.X < 0 || info.Bounds.Y < 0 || info.Bounds.X+info.Bounds.W > 380.5 || info.Bounds.Y+info.Bounds.H > 148.5 {
						t.Fatalf("button %q: found=%t bounds=%+v", name, ok, info.Bounds)
					}
				}
				if !popup.HasText(loc.H(i18n.TakeOverFrom, i18n.A("device", "Pixel 8"))) {
					t.Fatalf("label: %v", popup.Texts())
				}
				kittest.Snapshot(t, popup, fmt.Sprintf("incoming-panel-handoff-%s-dark-%t", lang, dark))
				popup.Advance(1e9)
				popup.Frame()
				h.Fake.OnUI("take over in popup", func() {
					for range 2 {
						_ = popup.Click(take)
						popup.Frame()
					}
					popup.Key(ui.Super, ui.KeyEnter)
					popup.Frame()
				})
				h.Click(decline) // the main window's card: already reported for this handoff
				asks := h.Fake.Asked()
				if countAsked(asks, "handoff-accept") != 1 || countAsked(asks, "handoff-decline") != 0 || opened != 1 {
					t.Fatalf("opened=%d asks=%v", opened, asks)
				}
				h.Fake.SetHandoff(popHandoff(intents.TargetClaiming), intents.HandoffInputs{})
				popup.Frame()
				if _, ok := popup.Access(take); ok {
					t.Fatal("the panel still offers the handoff after it left Incoming")
				}
			})
		}
	}
}

func TestIncomingPopupHandoffDeclineAndCallPriority(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	h.Fake.SetHandoff(popHandoff(intents.TargetIncoming), intents.HandoffInputs{})
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, nil) }, kittest.Options{W: 380, H: 148})
	popup.Advance(1e9)
	popup.Frame()
	loc := h.Fake.Localizer()
	if _, ok := popup.Access(loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand"))); !ok {
		t.Fatalf("a ringing SIP call keeps the panel: %v", popup.Texts())
	}
	h.Fake.End(20, a, uitest.Bob, domain.DirectionIncoming, 487, "Cancelled")
	h.Settle()
	popup.Advance(1e9)
	popup.Frame()
	popup.Advance(1e9)
	popup.Frame()
	h.Fake.OnUI("decline in popup", func() {
		if err := popup.Click(loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Zoé Leroy"))); err != nil {
			t.Fatal(err)
		}
		popup.Frame()
	})
	if countAsked(h.Fake.Asked(), "handoff-decline "+popHID) != 1 {
		t.Fatalf("asks %v", h.Fake.Asked())
	}
}

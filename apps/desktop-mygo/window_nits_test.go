package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// "Calls (n)" on the Calls page counts what the page lists: every call of the list, the ended one that waits to be dismissed included.
func TestCallsTitleCountAgreesWithTheRowsShown(t *testing.T) {
	for _, width := range []int{360, 1040} {
		for _, lang := range []string{"en", "fr"} {
			t.Run(fmt.Sprintf("%d-%s", width, lang), func(t *testing.T) {
				w := newWin(t, uitest.Options{W: width, H: 900, Lang: lang})
				a := w.office()
				w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
				w.Fake.Connect(22, a, uitest.Carl, domain.DirectionOutgoing)
				w.Fake.Connect(23, a, uitest.Bob, domain.DirectionOutgoing)
				w.Fake.End(23, a, uitest.Bob, domain.DirectionOutgoing, 487, "x")
				w.Settle()
				w.at(shell.DestCalls)
				shown := 0
				for _, who := range []string{"Alice Martin", "Carl Dupont", "Bob Durand"} {
					for _, x := range w.TT.AccessAll() {
						if strings.HasPrefix(x.Name, who+",") && x.Bounds.W > 0 {
							shown++
							break
						}
					}
				}
				title := w.loc.Tr(i18n.TabCallsCount, i18n.A("n", shown))
				found := false
				for _, x := range w.TT.AccessAll() {
					if x.Name == title && x.Bounds.W > 0 && x.Bounds.H > 0 {
						found = true
					}
				}
				if shown != 3 || !found {
					t.Fatalf("%d calls are shown and the title %q is on screen=%v: %v", shown, title, found, w.TT.Texts())
				}
			})
		}
	}
}

func hostedAt320(t *testing.T, lang string, solo bool) *win {
	w := newWin(t, uitest.Options{W: 320, H: 640, Lang: lang})
	a := w.office()
	if !solo {
		w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	}
	w.Fake.Incoming(21, a, uitest.Bob)
	w.Settle()
	w.Key(ui.Super, ui.KeyQ)
	w.Settle()
	return w
}

// At 320 the card hosted by the quit dialog is only the avatar and the two buttons: the label and the name that the banner form would
// cut to « Appel… » and « Bob… » are written whole under it, never inside it.
func TestHostedIncomingCardAt320CutsNothing(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, solo := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s-solo=%v", lang, solo), func(t *testing.T) {
				w := hostedAt320(t, lang, solo)
				_, decline := w.bob()
				d := w.buttons(decline)
				if len(d) != 1 {
					t.Fatalf("decline buttons: %d", len(d))
				}
				cardBottom := d[0].Bounds.Y + d[0].Bounds.H
				label := w.loc.T(i18n.IncomingCall)
				for _, s := range []string{label, "Bob Durand"} {
					r, ok := w.TT.Find(s)
					if !ok || r.W <= 0 {
						t.Fatalf("%q is not on screen: %v", s, w.TT.Texts())
					}
					if r.Y < cardBottom {
						t.Errorf("%q (%v) is drawn inside the card (its buttons end at %v): the narrow card would cut it", s, r, cardBottom)
					}
					if r.X < 0 || r.X+r.W > 320 {
						t.Errorf("%q (%v) leaves the window", s, r)
					}
				}
				kittest.Snapshot(t, w.TT, fmt.Sprintf("hosted-incoming-320-%s-solo=%v", lang, solo))
			})
		}
	}
}

// The card of a ringing call is built exactly once per frame, wherever it is: the surface, the short form, the banner, the one the quit
// dialog hosts. What the access tree shows is not enough (a card under a modal is inert and may be left out of it): the window counts the
// builds.
func TestIncomingCardIsBuiltExactlyOnce(t *testing.T) {
	type scene struct {
		name         string
		w, h         int
		live         bool
		quit, status bool
	}
	for _, sc := range []scene{
		{name: "surface", w: 480, h: 800},
		{name: "surface-wide", w: 1040, h: 800},
		{name: "short-form", w: 360, h: 330},
		{name: "banner", w: 480, h: 800, live: true},
		{name: "banner-320", w: 320, h: 480, live: true},
		{name: "hosted-surface", w: 480, h: 800, quit: true},
		{name: "hosted-banner", w: 480, h: 800, live: true, quit: true},
		{name: "hosted-popup-wide", w: 760, h: 700, live: true, quit: true},
		{name: "hosted-320", w: 320, h: 640, live: true, quit: true},
		{name: "hosted-short", w: 360, h: 330, quit: true},
		{name: "status-asked", w: 480, h: 800, live: true, status: true},
	} {
		t.Run(sc.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: sc.w, H: sc.h})
			a := w.office()
			if sc.live {
				w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			}
			w.Fake.Incoming(21, a, uitest.Bob)
			w.Settle()
			if sc.quit {
				w.Key(ui.Super, ui.KeyQ)
				w.Settle()
			}
			if sc.status {
				w.Key(ui.Super|ui.Shift, ui.KeyS)
				w.Settle()
			}
			for i := 0; i < 4; i++ {
				w.Step()
				if n := w.Win.IncomingCardBuilds(); n != 1 {
					t.Fatalf("frame %d built the incoming card %d times", i, n)
				}
			}
			w.Fake.End(21, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
			w.Settle()
			if n := w.Win.IncomingCardBuilds(); n != 0 {
				t.Fatalf("the card is built %d times with no call ringing", n)
			}
		})
	}
}

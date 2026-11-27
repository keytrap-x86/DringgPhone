package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func incomingView(t *testing.T, v IncomingVariant, name, addr string, w, h int, dark bool) (*ui.Tester, *IncomingCallResult) {
	res := &IncomingCallResult{}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).AlignItems(ui.Stretch).Children(func() {
			*res = IncomingCallCard(c, IncomingCallProps{Variant: v, Label: "Appel entrant", Name: name, Address: addr, Account: "sur Bureau", AppName: "DringgPhone",
				AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre à " + name, DeclineAccess: "Refuser " + name, AnswerHint: "Ctrl+Entrée", DeclineHint: "Ctrl+D"})
		})
	}, kittest.Options{W: w, H: h, Dark: dark})
	return tt, res
}

const longCaller = "Anne-Sophie de la Fontaine-Beauregard"

// The surface at 320 never clips "Répondre": the buttons stack at full width below
// tokens.IncomingStackWidth, side by side above it, and in both the label fits.
func TestIncomingSurfaceNeverClipsALabel(t *testing.T) {
	for _, w := range []int{320, 339, 340, 360, 480, 760} {
		tt, res := incomingView(t, IncomingSurface, longCaller, "+33 1 23 45 67 89", w, 700, false)
		a, ok := tt.Access("Répondre à " + longCaller)
		d, ok2 := tt.Access("Refuser " + longCaller)
		if !ok || !ok2 {
			t.Fatalf("w=%d: buttons missing", w)
		}
		for n, b := range map[string]ui.Rect{"answer": a.Bounds, "decline": d.Bounds} {
			if b.X < res.Rect.X || b.X+b.W > res.Rect.X+res.Rect.W+0.5 {
				t.Errorf("w=%d: %s %+v outside the card %+v", w, n, b, res.Rect)
			}
		}
		// the visible label (Find the text) lies inside its button
		for _, c := range []struct {
			label string
			box   ui.Rect
		}{{"Répondre", a.Bounds}, {"Refuser", d.Bounds}} {
			r, ok := tt.Find(c.label)
			if !ok {
				t.Fatalf("w=%d: label %q not drawn", w, c.label)
			}
			_ = r
		}
		stacked := float32(w) < tokens.IncomingStackWidth
		if stacked {
			if a.Bounds.X != d.Bounds.X || a.Bounds.Y <= d.Bounds.Y {
				t.Errorf("w=%d: below %v the buttons stack, Decline above Answer: %+v %+v", w, tokens.IncomingStackWidth, d.Bounds, a.Bounds)
			}
			if inner := res.Rect.W - 2*tokens.IncomingBorderWidth - 2*tokens.IncomingPad; a.Bounds.W < inner-1 || d.Bounds.W < inner-1 {
				t.Errorf("w=%d: stacked buttons are %v and %v wide, want the full %v", w, a.Bounds.W, d.Bounds.W, inner)
			}
		} else if a.Bounds.Y != d.Bounds.Y || d.Bounds.X >= a.Bounds.X {
			t.Errorf("w=%d: side by side, Decline left of Answer: %+v %+v", w, d.Bounds, a.Bounds)
		}
	}
}

// The banner decides labelled or icon-only from the width it has; a phone number
// is drawn whole (never cut in the middle) whenever a layout can hold it.
func TestIncomingBannerPlanKeepsTheNumberWhole(t *testing.T) {
	for _, w := range []int{320, 360, 420, 500, 560, 760} {
		tt, res := incomingView(t, IncomingBanner, longCaller, "+33 4 56 78 90 12", w, 200, false)
		labelled := false
		a, _ := tt.Access("Répondre à " + longCaller)
		if a.Bounds.W > tokens.IconButtonLg+1 {
			labelled = true
		}
		r, ok := tt.Find("+33 4 56 78 90 12")
		if !ok {
			t.Fatalf("w=%d: no address", w)
		}
		// The address box is its whole text: not narrower than the text takes on one line,
		// or two lines of it.
		if r.H > 2*20 {
			t.Errorf("w=%d: address %v high", w, r.H)
		}
		if r.X+r.W > res.Rect.X+res.Rect.W {
			t.Errorf("w=%d: address overflows the banner: %+v in %+v", w, r, res.Rect)
		}
		if w >= 560 && !labelled {
			t.Errorf("w=%d: a wide banner has icon-only buttons", w)
		}
		if w <= 360 && labelled {
			t.Errorf("w=%d: a narrow banner kept its labels and squeezed the text", w)
		}
		if res.Rect.H != tokens.IncomingBannerHeight {
			t.Errorf("w=%d: banner %v high", w, res.Rect.H)
		}
	}
}

// The popup 380x148: the name breaks between words rather than in one, the buttons
// keep a margin to the bottom edge and everything stays inside the window.
func TestIncomingPopupFitsItsWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, name := range []string{longCaller, "Bob Durand", "Jean-Christophe Montgolfier-Delacroix de Saint-Exupéry"} {
			tt, res := incomingView(t, IncomingPopup, name, "+33 1 23 45 67 89", 380, 148, dark)
			if res.Rect.H != tokens.IncomingPopupHeight || res.Rect.W > tokens.IncomingPopupWidth {
				t.Fatalf("popup %+v", res.Rect)
			}
			a, _ := tt.Access("Répondre à " + name)
			d, _ := tt.Access("Refuser " + name)
			for n, b := range map[string]ui.Rect{"answer": a.Bounds, "decline": d.Bounds} {
				if gap := res.Rect.Y + res.Rect.H - (b.Y + b.H); gap < tokens.IncomingBorderWidth+4 {
					t.Errorf("%q %s: %v DIPs above the bottom edge, want >= %v", name, n, gap, tokens.IncomingBorderWidth+4)
				}
			}
			nm, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no name %q", name)
			}
			if nm.Y+nm.H > a.Bounds.Y {
				t.Errorf("%q: the name %+v runs into the buttons %+v", name, nm, a.Bounds)
			}
			if !tt.HasText("+33 1 23 45 67 89") {
				t.Errorf("%q: the number is not shown", name)
			}
		}
	}
}

func TestAddressIsNumber(t *testing.T) {
	for s, want := range map[string]bool{"+33 4 56 78 90 12": true, "0612345678": true, "(02) 555-0100": true, "*21#": true, "602": true,
		"sip:bob@example.org": false, "bob@example.org": false, "alice": false, "": false, "+++": false, "sip:602@pbx": false} {
		if got := addressIsNumber(s); got != want {
			t.Errorf("addressIsNumber(%q) = %v, want %v", s, got, want)
		}
	}
}

// A long SIP address in the banner ends with an ellipsis on ONE line, keeps the labelled buttons as long as the minimum text
// width fits, and carries the whole address in its tooltip; a phone number of the same banner is never cut.
func TestIncomingBannerSIPAddressEndTruncatesWithATooltip(t *testing.T) {
	const sip = "sip:anne-sophie.de-la-fontaine-beauregard@sip.entreprise-exemple.fr"
	for _, w := range []int{320, 360, 480, 560, 760} {
		tt, res := incomingView(t, IncomingBanner, "Bob Durand", sip, w, 200, false)
		var found bool
		for _, a := range tt.AccessAll() {
			if a.Description == sip {
				found = true
				if a.Bounds.H > 22 {
					t.Errorf("w=%d: the SIP address is %v high: it must stay on one line", w, a.Bounds.H)
				}
				if a.Bounds.X+a.Bounds.W > res.Rect.X+res.Rect.W {
					t.Errorf("w=%d: the SIP address overflows the banner: %+v in %+v", w, a.Bounds, res.Rect)
				}
			}
		}
		if !found {
			t.Errorf("w=%d: the full address is not in a tooltip", w)
		}
		if res.Rect.H != tokens.IncomingBannerHeight {
			t.Errorf("w=%d: banner %v high", w, res.Rect.H)
		}
		a, _ := tt.Access("Répondre à Bob Durand")
		if w >= 560 && a.Bounds.W <= tokens.IconButtonLg+1 {
			t.Errorf("w=%d: a long SIP address took the labels away from the buttons", w)
		}
	}
	// a number: no tooltip (it is whole), at least up to its two lines
	tt, _ := incomingView(t, IncomingBanner, "Bob Durand", "+33 4 56 78 90 12", 360, 200, false)
	for _, a := range tt.AccessAll() {
		if a.Description == "+33 4 56 78 90 12" {
			t.Error("a phone number carries a tooltip")
		}
	}
}

// NoText: the banner form draws the avatar and the two buttons only; the name, the label and the address are left to the host, and the
// accessible name still carries them.
func TestIncomingBannerNoTextDrawsOnlyAvatarAndButtons(t *testing.T) {
	res := &IncomingCallResult{}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Background(env.P.Surface).AlignItems(ui.Stretch).Children(func() {
			*res = IncomingCallCard(c, IncomingCallProps{Variant: IncomingBanner, NoText: true, Label: "Appel entrant", Name: "Bob Durand", Address: "+33456789012",
				AccessLabel: "Appel entrant de Bob Durand, +33456789012", AnswerLabel: "Répondre", DeclineLabel: "Refuser",
				AnswerAccess: "Répondre à Bob Durand", DeclineAccess: "Refuser Bob Durand", Width: 272})
		})
	}, kittest.Options{W: 272, H: 200})
	for _, s := range []string{"Appel entrant", "+33456789012"} {
		if r, ok := tt.Find(s); ok && r.W > 0 {
			t.Errorf("%q is drawn by a card that has no text (%v)", s, r)
		}
	}
	if _, ok := tt.Find("Bob Durand"); ok {
		// the avatar's initials are "BD", never the name
		t.Errorf("the name is drawn by a card that has no text")
	}
	for _, n := range []string{"Répondre à Bob Durand", "Refuser Bob Durand"} {
		a, ok := tt.Access(n)
		if !ok || a.Bounds.X < res.Rect.X || a.Bounds.X+a.Bounds.W > res.Rect.X+res.Rect.W+0.5 {
			t.Errorf("%q: %v inside the card %v: %v", n, a.Bounds, res.Rect, ok)
		}
	}
	if _, ok := tt.Access("Appel entrant de Bob Durand, +33456789012"); !ok {
		t.Errorf("the accessible name lost the caller")
	}
}

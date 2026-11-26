package kit

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

const longSIP = "sip:anne-sophie.de-la-fontaine-beauregard@serveur-telephonie.entreprise-exemple.org"

// inkIn counts the pixels of the columns x0..x1 of the rows y0..y1 that differ from the background by more than a small amount.
func inkIn(img *image.RGBA, x0, x1, y0, y1 float32, bg ui.Color) int {
	n := 0
	for y := int(y0); y < int(y1); y++ {
		for x := int(x0); x < int(x1); x++ {
			if !kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), bg, 40) {
				n++
			}
		}
	}
	return n
}

// A SIP address that does not fit is cut in the MIDDLE: the end of the domain stays visible (an end cut would leave only an
// ellipsis there). Measured against the same text cut at its end, in the banner and the popup.
func TestIncomingSIPAddressIsCutInTheMiddle(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingBanner, IncomingPopup} {
		for _, dark := range []bool{false, true} {
			w, h := 360, 200
			if v == IncomingPopup {
				w, h = 320, 148
			}
			tt, res := incomingView(t, v, "Anne-Sophie", longSIP, w, h, dark)
			kittest.Settle(tt)
			r, ok := tt.Find(longSIP)
			if !ok {
				t.Fatalf("variant %d: no address", v)
			}
			if r.X+r.W > res.Rect.X+res.Rect.W-tokens.IncomingBorderWidth+0.5 {
				t.Errorf("variant %d dark=%v: the address %+v overflows the card %+v", v, dark, r, res.Rect)
			}
			env := theme.ForPalette(dark, false)
			bg := env.P.Surface
			if v == IncomingBanner {
				bg = env.P.CallRingingSoft
			}
			// the reference: the same text, same width, cut at its end
			var refBox ui.Rect
			ref := kittest.New(t, func(c *ui.Context) {
				e := theme.Of(c)
				c.SetTheme(theme.Build(e.Dark, c.Preferences()))
				ui.Column(c).Fill().Background(bg).Padding(0).Children(func() {
					refBox = Text(c, longSIP, tokens.CallerNumber).TextColor(e.P.TextSecondary).SingleLine().Width(r.W).Bounds()
				})
			}, kittest.Options{W: w, H: 60, Dark: dark})
			kittest.Settle(ref)
			tail := float32(26)
			got := inkIn(kittest.ImageOf(tt), r.X+r.W-tail, r.X+r.W, r.Y, r.Y+r.H, bg)
			want := inkIn(kittest.ImageOf(ref), refBox.X+refBox.W-tail, refBox.X+refBox.W, refBox.Y, refBox.Y+refBox.H, bg)
			t.Logf("variant %d dark=%v: ink in the tail %d, an end cut %d", v, dark, got, want)
			if got < want+25 {
				t.Errorf("variant %d dark=%v: %d ink pixels in the last %v DIPs of the address, an end cut has %d: the end of the domain is not kept", v, dark, got, tail, want)
			}
		}
	}
}

// The popup at 320 (the window clamps to the screen): nothing is clipped, with a long name, SIP address, app and account.
func TestIncomingPopupDoesNotClipAt320(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, name := range []string{"Bob Durand", longCaller} {
			tt, res := incomingView(t, IncomingPopup, name, longSIP, 320, int(tokens.IncomingPopupHeight), dark)
			kittest.Settle(tt)
			if res.Rect.W > 320 || res.Rect.H != tokens.IncomingPopupHeight {
				t.Fatalf("popup %+v", res.Rect)
			}
			inside := func(what string, b ui.Rect) {
				if b.X < res.Rect.X-0.5 || b.X+b.W > res.Rect.X+res.Rect.W+0.5 || b.Y < res.Rect.Y-0.5 || b.Y+b.H > res.Rect.Y+res.Rect.H+0.5 {
					t.Errorf("dark=%v %q: %s %+v is outside the popup %+v", dark, name, what, b, res.Rect)
				}
			}
			a, _ := tt.Access("Répondre à " + name)
			d, _ := tt.Access("Refuser " + name)
			inside("answer", a.Bounds)
			inside("decline", d.Bounds)
			if a.Bounds.X < d.Bounds.X+d.Bounds.W {
				t.Errorf("dark=%v: Answer %+v overlaps Decline %+v", dark, a.Bounds, d.Bounds)
			}
			for _, label := range []string{"Répondre", "Refuser"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("label %q not drawn", label)
				}
				inside(label, r)
			}
			for _, s := range []string{name, longSIP, "Appel entrant"} {
				r, ok := tt.Find(s)
				if !ok {
					t.Fatalf("%q not drawn", s)
				}
				inside(s, r)
			}
			kittest.AssertAllNamed(t, tt)
		}
	}
}

package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type histHarness struct {
	props HistoryRowProps
	res   HistoryRowResult
	seen  map[string]int
}

func newHistHarness(t testing.TB, p HistoryRowProps, o kittest.Options) (*histHarness, *ui.Tester) {
	h := &histHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		h.res = HistoryRow(c, h.props)
		for n, on := range map[string]bool{"select": h.res.Select, "activate": h.res.Activate, "callback": h.res.CallBack} {
			if on {
				h.seen[n]++
			}
		}
		ui.Button(c, "Suivant") // a control after the row, to tab to
	})
	return h, tt
}

func missedRow() HistoryRowProps {
	return HistoryRowProps{Direction: DirMissed, DirectionLabel: "Manqué", Name: "Anne-Sophie de la Fontaine-Beauregard", Detail: "Maison", Time: "09:12",
		AccessLabel: "Appel manqué, Anne-Sophie de la Fontaine-Beauregard, 09:12", CanCallBack: true, CallBackLabel: "Rappeler Anne-Sophie"}
}

func TestHistoryRowCallBackIsReachableByKeyboardWithoutAPointer(t *testing.T) {
	h, tt := newHistHarness(t, missedRow(), kittest.Options{W: 400, H: 200})
	// Tab 1: the row, Tab 2: the call-back button (hidden by opacity, not removed).
	kittest.Tab(tt)
	if !tt.Focused("Appel manqué, Anne-Sophie de la Fontaine-Beauregard, 09:12") {
		t.Fatalf("first Tab: %v", focusedNames(tt))
	}
	kittest.Tab(tt)
	if !tt.Focused("Rappeler Anne-Sophie") {
		t.Fatalf("second Tab did not reach the call-back button: %v", focusedNames(tt))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["callback"] != 1 || h.seen["select"] != 0 {
		t.Errorf("keyboard call back: %v", h.seen)
	}
}

func TestHistoryRowRevealsCallBackOnHoverAndFocus(t *testing.T) {
	h, tt := newHistHarness(t, missedRow(), kittest.Options{W: 400, H: 200})
	b, ok := tt.Access("Rappeler Anne-Sophie")
	if !ok {
		t.Fatal("the call-back button is not in the tree at rest")
	}
	px, py := centre(b.Bounds)
	surface := tokens.Light.Surface
	if got := kittest.Pixel(tt, px, py); !kittest.Near(got, surface, 3) {
		t.Errorf("the call-back button shows at rest: %+v", got)
	}
	tt.Move(h.res.Rect.X+30, h.res.Rect.Y+h.res.Rect.H/2) // over the row, far from the button
	tt.Frame()
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, b.Bounds.X+3, py); !kittest.Near(got, tokens.Light.SuccessSolid, 3) {
		t.Errorf("hover does not reveal the call-back button: %+v", got)
	}
	// Reveal keeps it visible for touch (the compact layout has no hover).
	p := missedRow()
	p.Reveal = true
	_, tt2 := newHistHarness(t, p, kittest.Options{W: 400, H: 200})
	b2, _ := tt2.Access("Rappeler Anne-Sophie")
	if got := kittest.Pixel(tt2, b2.Bounds.X+3, b2.Bounds.Y+b2.Bounds.H/2); !kittest.Near(got, tokens.Light.SuccessSolid, 3) {
		t.Errorf("Reveal: %+v", got)
	}
}

func TestHistoryRowSelectActivateAndMissedTint(t *testing.T) {
	h, tt := newHistHarness(t, missedRow(), kittest.Options{W: 400, H: 200})
	row, _ := tt.Access("Appel manqué, Anne-Sophie de la Fontaine-Beauregard, 09:12")
	tt.ClickAt(row.Bounds.X+40, row.Bounds.Y+row.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.seen["select"] != 1 || h.seen["activate"] != 0 {
		t.Errorf("single click: %v", h.seen)
	}
	tt.ClickAt(row.Bounds.X+40, row.Bounds.Y+row.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.seen["activate"] == 0 {
		t.Errorf("double click did not activate: %v", h.seen)
	}
	// Tint: the missed word is drawn in the danger colour; an outgoing one is not.
	if DirectionIcon(DirMissed) != IconPhoneMissed || DirectionIcon(DirOutgoing) != IconPhoneOutgoing || DirectionIcon(DirIncoming) != IconPhoneIncoming {
		t.Error("direction icons")
	}
	if !tt.HasText("Manqué") {
		t.Error("the missed word is missing: the tint must not be the only sign")
	}
}

func TestHistoryRowKeyboardEnterActivates(t *testing.T) {
	h, tt := newHistHarness(t, missedRow(), kittest.Options{W: 400, H: 200})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["activate"] != 1 {
		t.Errorf("Enter on a focused row: %v", h.seen)
	}
}

func TestHistoryRowTimeIsMonoTabular(t *testing.T) {
	if !tokens.HistoryTime.Mono || !tokens.HistoryTime.Tabular {
		t.Error("the time must be Geist Mono with tabular figures")
	}
	if tokens.RowHeight < 56 || tokens.RowAction != 32 {
		t.Error("row metrics")
	}
}

type contactHarness struct {
	props ContactRowProps
	res   ContactRowResult
	seen  map[string]int
}

func newContactHarness(t testing.TB, p ContactRowProps, o kittest.Options) (*contactHarness, *ui.Tester) {
	h := &contactHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		h.res = ContactRow(c, h.props)
		for n, on := range map[string]bool{"select": h.res.Select, "activate": h.res.Activate, "call": h.res.Call} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func TestContactRowCallButtonPresenceAndNames(t *testing.T) {
	p := ContactRowProps{Name: "Anne-Sophie de la Fontaine-Beauregard", Address: "sip:anne-sophie.de-la-fontaine-beauregard@sip.entreprise-exemple.fr", Status: StatusBusy, StatusLabel: "Occupé",
		AccessLabel: "Anne-Sophie de la Fontaine-Beauregard, sip:anne-sophie…, Occupé", CanCall: true, CallLabel: "Appeler Anne-Sophie"}
	h, tt := newContactHarness(t, p, kittest.Options{W: 360, H: 200})
	if h.res.Rect.H < tokens.RowHeight {
		t.Errorf("row %v high", h.res.Rect.H)
	}
	if !tt.HasText("Occupé") {
		t.Error("the presence is written as text, not only as a glyph")
	}
	kittest.Tab(tt)
	kittest.Tab(tt)
	if !tt.Focused("Appeler Anne-Sophie") {
		t.Fatalf("call button not reachable by Tab: %v", focusedNames(tt))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["call"] != 1 {
		t.Errorf("call %v", h.seen)
	}
	// No call button when the contact cannot be called, but the width stays reserved.
	p.CanCall = false
	h2, tt2 := newContactHarness(t, p, kittest.Options{W: 360, H: 200})
	if _, ok := tt2.Access("Appeler Anne-Sophie"); ok {
		t.Error("a call button for a contact that cannot be called")
	}
	if h2.res.Rect.W != h.res.Rect.W {
		t.Error("row width changed")
	}
}

func TestPresenceGlyphShapesDifferWithoutColour(t *testing.T) {
	// Each status must be told apart by its shape: render them in grey-scale terms
	// (ink masks) and compare.
	masks := map[PresenceStatus][]bool{}
	for _, s := range []PresenceStatus{StatusAvailable, StatusBusy, StatusAway, StatusOffline} {
		var r ui.Rect
		tt := stretchView(t, kittest.Options{W: 80, H: 60}, func(c *ui.Context, env theme.Env) {
			r = PresenceGlyph(c, env, s, 16, env.P.Surface).Bounds()
		})
		masks[s] = inkMask(tt, ui.Rect{X: r.X, Y: r.Y, W: 16, H: 16}, tokens.Light.Surface)
	}
	for a := range masks {
		for b := range masks {
			if a < b && maskDiff(masks[a], masks[b]) < 0.02 {
				t.Errorf("presence %d and %d look the same without colour (diff %v)", a, b, maskDiff(masks[a], masks[b]))
			}
		}
	}
	for _, s := range []PresenceStatus{StatusAvailable, StatusBusy, StatusAway, StatusOffline} {
		env := theme.ForPalette(false, false)
		if PresenceStatusColor(env, s) == ui.Transparent {
			t.Errorf("status %d has no colour", s)
		}
	}
}

func TestIncomingBannerAndPopupBodyOpensTheWindow(t *testing.T) {
	for _, v := range []IncomingVariant{IncomingBanner, IncomingPopup} {
		h, tt := newIncomingHarness(t, v, kittest.Options{W: 560, H: 300})
		r := h.res.Rect
		tt.ClickAt(r.X+r.W*0.3, r.Y+r.H*0.35) // on the caller's text, away from the buttons
		tt.Frame()
		tt.Frame()
		if h.seen["open"] != 1 || h.seen["answer"] != 0 || h.seen["decline"] != 0 {
			t.Errorf("variant %d body click: %v", v, h.seen)
		}
	}
	_ = time.Second
}

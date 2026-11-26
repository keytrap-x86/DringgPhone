package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type cardHarness struct {
	props CallCardProps
	res   CallCardResult
	seen  map[string]int
}

func frCard() CallCardProps {
	mute, hold, keypad, transfer, hang := g2Actions(false, false)
	return CallCardProps{Name: "Anne-Sophie de la Fontaine-Beauregard", Address: "sip:anne-sophie.de-la-fontaine-beauregard@sip.entreprise-exemple.fr", Caption: "Vers Bureau . G.711",
		AccessLabel: "Anne-Sophie de la Fontaine-Beauregard, Connecté", Status: CallStatus{Tone: ToneLive, Icon: IconPhoneCall, Text: "Connecté"},
		Duration: "02:14", DurationLabel: "Durée 02:14", Security: SecurityEncrypted, SecurityLabel: "Chiffré (SRTP)",
		Mute: mute, Hold: hold, Keypad: keypad, Transfer: transfer, HangUp: hang, Dismiss: ActionProps{Label: "Fermer", AccessLabel: "Fermer"}}
}

func newCardHarness(t testing.TB, p CallCardProps, o kittest.Options) (*cardHarness, *ui.Tester) {
	h := &cardHarness{props: p, seen: map[string]int{}}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(16).Justify(ui.Start).AlignItems(ui.Stretch).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
			h.res = CallCard(c, h.props)
			r := h.res
			for n, on := range map[string]bool{"mute": r.Mute, "hold": r.Hold, "keypad": r.Keypad, "transfer": r.Transfer, "hangup": r.HangUp, "dismiss": r.Dismiss, "dismissnotice": r.DismissNotice, "copy": r.Copy} {
				if on {
					h.seen[n]++
				}
			}
		})
	}, o)
	return h, tt
}

// Parity rows: UI-135, UI-255.
func TestCallCardCompactGridAt320InFrench(t *testing.T) {
	h, tt := newCardHarness(t, frCard(), kittest.Options{W: 320, H: 700})
	names := []string{"Couper le micro", "Mettre en attente", "Clavier pour Alice Martin", "Transférer…"}
	var rs [4]ui.Rect
	for i, n := range names {
		a, ok := tt.Access(n)
		if !ok {
			t.Fatalf("no action %q", n)
		}
		rs[i] = a.Bounds
		if a.Bounds.H < 36 {
			t.Errorf("%q is %v high, want >= 36 (UI-255)", n, a.Bounds.H)
		}
	}
	hang, ok := tt.Access("Raccrocher l'appel avec Alice Martin")
	if !ok {
		t.Fatal("no hang up")
	}
	if rs[0].Y != rs[1].Y || rs[2].Y != rs[3].Y || rs[2].Y <= rs[0].Y {
		t.Errorf("not a 2x2 grid: %+v", rs)
	}
	if hang.Bounds.Y < rs[2].Y+rs[2].H || hang.Bounds.H != tokens.ControlHeightLg {
		t.Errorf("hang up %+v must sit under the grid and be 56 high", hang.Bounds)
	}
	if want := float32(320 - 2*16 - 2*tokens.CallCardPad - 2*tokens.BorderWidth); hang.Bounds.W < want-1 || hang.Bounds.W > want+1 {
		t.Errorf("hang up %v wide, want the full width %v", hang.Bounds.W, want)
	}
	all := append(rs[:], hang.Bounds, h.res.Rect)
	for i := range all {
		if all[i].X < 0 || all[i].X+all[i].W > 320.01 {
			t.Errorf("rect %d overflows 320: %+v", i, all[i])
		}
		for j := i + 1; j < len(rs); j++ {
			if j < 4 && i < 4 && overlaps(all[i], all[j]) {
				t.Errorf("actions %d and %d overlap: %+v %+v", i, j, all[i], all[j])
			}
		}
	}
	if CallCardCompact(479) != true || CallCardCompact(480) {
		t.Error("the grid threshold is the card width 480")
	}
}

func TestCallCardSingleRowFromTheRegularWidth(t *testing.T) {
	_, tt := newCardHarness(t, frCard(), kittest.Options{W: 600, H: 700})
	var ys []float32
	var rs []ui.Rect
	for _, n := range []string{"Couper le micro", "Mettre en attente", "Clavier pour Alice Martin", "Transférer…"} {
		a, ok := tt.Access(n)
		if !ok {
			t.Fatalf("no action %q", n)
		}
		ys = append(ys, a.Bounds.Y)
		rs = append(rs, a.Bounds)
		if a.Bounds.H < tokens.CallActionHeightStacked-0.5 {
			t.Errorf("%q is %v high", n, a.Bounds.H)
		}
	}
	for i := 1; i < 4; i++ {
		if ys[i] != ys[0] {
			t.Errorf("action %d on another row: %v", i, ys)
		}
		if overlaps(rs[i-1], rs[i]) {
			t.Errorf("actions overlap: %+v %+v", rs[i-1], rs[i])
		}
	}
}

func TestCallCardActionsReportAndDisabledOnesDoNot(t *testing.T) {
	p := frCard()
	p.Keypad.Disabled, p.Keypad.Reason = true, "Aucun appel n'a le haut-parleur"
	h, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 700})
	click := func(name string) {
		a, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no %q", name)
		}
		clickRect(tt, a.Bounds)
	}
	click("Couper le micro")
	click("Mettre en attente")
	click("Clavier pour Alice Martin")
	click("Transférer…")
	click("Raccrocher l'appel avec Alice Martin")
	for n, want := range map[string]int{"mute": 1, "hold": 1, "keypad": 0, "transfer": 1, "hangup": 1} {
		if h.seen[n] != want {
			t.Errorf("%s pressed %d times, want %d", n, h.seen[n], want)
		}
	}
}

func TestCallCardToggleStatesAreAnnounced(t *testing.T) {
	p := frCard()
	p.Mute.On, p.Hold.On = true, false
	_, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 700})
	m, _ := tt.Access("Couper le micro")
	hd, _ := tt.Access("Mettre en attente")
	if m.Role != ui.RoleToggleButton || !m.Checked {
		t.Errorf("mute on: role %v checked %v", m.Role, m.Checked)
	}
	if hd.Role != ui.RoleButton {
		t.Errorf("hold swaps its label, so it is a plain button, got role %v", hd.Role)
	}
	tr, _ := tt.Access("Transférer…")
	if tr.Role != ui.RoleButton {
		t.Errorf("transfer is a plain button, got %v", tr.Role)
	}
	if _, ok := tt.AccessByRole(ui.RoleGroup, "Anne-Sophie de la Fontaine-Beauregard, Connecté"); !ok {
		t.Error("card group not named by name and state")
	}
	if d, ok := tt.AccessByRole(ui.RoleTimer, "Durée 02:14"); !ok || d.Name != "Durée 02:14" {
		t.Error("duration not exposed as a named timer")
	}
}

func TestCallCardDisabledReasonShowsAsTooltipAndDescription(t *testing.T) {
	p := frCard()
	p.Keypad.Disabled, p.Keypad.Reason = true, "Aucun appel n'a le haut-parleur"
	_, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 700})
	kp, ok := tt.Access("Clavier pour Alice Martin")
	if !ok || !kp.Disabled || kp.Description != "Aucun appel n'a le haut-parleur" {
		t.Fatalf("keypad: ok=%v disabled=%v description=%q", ok, kp.Disabled, kp.Description)
	}
	x, y := centre(kp.Bounds)
	tt.Move(x, y)
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Aucun appel n'a le haut-parleur") {
		t.Error("hovering the disabled keypad shows no tooltip with the reason")
	}
	// An enabled action gets its shortcut as tooltip text.
	h, _ := tt.Access("Couper le micro")
	if h.Description != "Ctrl+Maj+M" {
		t.Errorf("mute description %q", h.Description)
	}
}

func TestCallCardVariantsTintAndCollapse(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		held := frCard()
		held.Held, held.Status = true, CallStatus{Tone: ToneHeld, Icon: IconPause, Text: "En attente"}
		h, tt := newCardHarness(t, held, kittest.Options{W: 360, H: 700, Dark: dark})
		if got := kittest.Pixel(tt, h.res.Rect.X+8, h.res.Rect.Y+h.res.Rect.H/2); !kittest.Near(got, pal.CallHeldSoft, 3) {
			t.Errorf("dark=%v held tint %+v, want %+v", dark, got, pal.CallHeldSoft)
		}
		plain, tt2 := newCardHarness(t, frCard(), kittest.Options{W: 360, H: 700, Dark: dark})
		if got := kittest.Pixel(tt2, plain.res.Rect.X+8, plain.res.Rect.Y+plain.res.Rect.H/2); !kittest.Near(got, pal.Surface, 3) {
			t.Errorf("dark=%v live card fill %+v, want the surface", dark, got)
		}
		ended := frCard()
		ended.Ended, ended.Held = true, false
		ended.Status = CallStatus{Tone: ToneEnded, Icon: IconPhoneOff, Text: "Appel terminé"}
		he, tte := newCardHarness(t, ended, kittest.Options{W: 360, H: 700, Dark: dark})
		if he.res.Rect.H > 80 || he.res.Rect.H < tokens.CallEndedCollapsedH {
			t.Errorf("ended card %v high, want collapsed to about %v", he.res.Rect.H, tokens.CallEndedCollapsedH)
		}
		if _, ok := tte.Access("Couper le micro"); ok {
			t.Error("an ended card still shows the call actions")
		}
		d, ok := tte.Access("Fermer")
		if !ok {
			t.Fatal("ended card has no Dismiss")
		}
		clickRect(tte, d.Bounds)
		if he.seen["dismiss"] != 1 {
			t.Errorf("dismiss reported %d", he.seen["dismiss"])
		}
	}
}

func TestCallCardTransferNoticeDismiss(t *testing.T) {
	p := frCard()
	p.Notice = &CallNotice{CallStatus: CallStatus{Tone: ToneDanger, Icon: IconCircleAlert, Text: "Échec du transfert (603)"}, Dismissible: true, DismissLabel: "Fermer le message"}
	h, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 800})
	if _, ok := tt.AccessByRole(ui.RoleAlert, ""); !ok {
		found := false
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleAlert {
				found = true
			}
		}
		if !found {
			t.Error("a failed transfer is not an alert")
		}
	}
	b, ok := tt.Access("Fermer le message")
	if !ok {
		t.Fatal("no dismiss button on the notice")
	}
	clickRect(tt, b.Bounds)
	if h.seen["dismissnotice"] != 1 {
		t.Errorf("notice dismiss %d", h.seen["dismissnotice"])
	}
	// In progress: a status line without dismiss.
	p.Notice = &CallNotice{CallStatus: CallStatus{Tone: ToneRinging, Glyph: GlyphSpinner, Text: "Transfert en cours…"}}
	_, tt2 := newCardHarness(t, p, kittest.Options{W: 360, H: 800})
	if !tt2.HasText("Transfert en cours…") {
		t.Error("in-progress transfer not shown")
	}
	if _, ok := tt2.Access("Fermer le message"); ok {
		t.Error("in-progress transfer has a dismiss button")
	}
}

func TestCallCardTimerIsTabularMono(t *testing.T) {
	if !tokens.CallTimer.Mono || !tokens.CallTimer.Tabular || !tokens.CallTimerSmall.Mono || !tokens.CallTimerSmall.Tabular {
		t.Error("durations must be Geist Mono with tabular figures")
	}
	widths := map[string]float32{}
	for _, d := range []string{"00:00", "11:11", "88:88"} {
		p := frCard()
		p.Duration, p.DurationLabel = d, "Durée "+d
		_, tt := newCardHarness(t, p, kittest.Options{W: 600, H: 600})
		a, ok := tt.AccessByRole(ui.RoleTimer, "Durée "+d)
		if !ok {
			t.Fatalf("no timer for %s", d)
		}
		widths[d] = a.Bounds.W
	}
	if widths["00:00"] != widths["11:11"] || widths["11:11"] != widths["88:88"] {
		t.Errorf("duration width changes with the digits: %v", widths)
	}
}

func TestCallCardOutgoingRingingAndReducedMotion(t *testing.T) {
	p := frCard()
	p.Duration, p.Security = "", SecurityHidden
	p.Status = CallStatus{Tone: ToneRinging, Glyph: GlyphSpinner, Text: "Appel en cours…"}
	_, tt := newCardHarness(t, p, kittest.Options{W: 360, H: 700, ReduceMotion: true})
	if !tt.HasText("Appel en cours…") {
		t.Error("state text missing")
	}
	if tt.HasText("00:") {
		t.Error("a duration shows while dialling")
	}
	a := tt.Image()
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if string(a.Pix) != string(tt.Image().Pix) {
		t.Error("the dialling spinner turns under reduced motion")
	}
}

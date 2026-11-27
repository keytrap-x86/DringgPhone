package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type callBarHarness struct {
	props CallBarProps
	res   CallBarResult
	seen  map[string]int
}

func frBar() CallBarProps {
	return CallBarProps{Name: "Anne-Sophie de la Fontaine-Beauregard", AccessLabel: "Appel en cours avec Anne-Sophie de la Fontaine-Beauregard",
		Status: CallStatus{Tone: ToneLive, Icon: IconPhoneCall, Text: "Connecté"}, Duration: "02:14", DurationLabel: "Durée 02:14",
		MuteLabel: "Couper le micro", HangUpLabel: "Raccrocher", MuteHint: "Ctrl+Maj+M", HangUpHint: "Ctrl+D"}
}

func newCallBarHarness(t testing.TB, p CallBarProps, o kittest.Options) (*callBarHarness, *ui.Tester) {
	h := &callBarHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		h.res = CallBar(c, h.props)
		for n, on := range map[string]bool{"open": h.res.Open, "mute": h.res.Mute, "hangup": h.res.HangUp} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func TestCallBarHeightAndPartsAtEveryWidth(t *testing.T) {
	for _, w := range []int{320, 360, 480, 760, 1040} {
		h, tt := newCallBarHarness(t, frBar(), kittest.Options{W: w, H: 200})
		if h.res.Rect.H != tokens.CallBarHeight {
			t.Errorf("w=%d: bar %v high, want %v", w, h.res.Rect.H, tokens.CallBarHeight)
		}
		m, ok := tt.Access("Couper le micro")
		hg, ok2 := tt.Access("Raccrocher")
		if !ok || !ok2 {
			t.Fatalf("w=%d: buttons missing", w)
		}
		if overlaps(m.Bounds, hg.Bounds) || m.Bounds.X+m.Bounds.W > float32(w) || hg.Bounds.X+hg.Bounds.W > float32(w) {
			t.Errorf("w=%d: buttons overlap or overflow: %+v %+v", w, m.Bounds, hg.Bounds)
		}
		if m.Bounds.H < 36 || hg.Bounds.H < 36 {
			t.Errorf("w=%d: buttons %v and %v high, want >= 36", w, m.Bounds.H, hg.Bounds.H)
		}
		if w < int(tokens.CallBarSmallWidth) && tt.HasText("Connecté") {
			t.Errorf("w=%d: the state text should drop at the small width", w)
		}
	}
}

func TestCallBarOpenMuteHangUp(t *testing.T) {
	h, tt := newCallBarHarness(t, frBar(), kittest.Options{W: 480, H: 200})
	bar, _ := tt.Access("Appel en cours avec Anne-Sophie de la Fontaine-Beauregard")
	tt.ClickAt(bar.Bounds.X+bar.Bounds.W/2-20, bar.Bounds.Y+bar.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.seen["open"] != 1 {
		t.Errorf("click on the bar: open=%d", h.seen["open"])
	}
	m, _ := tt.Access("Couper le micro")
	clickRect(tt, m.Bounds)
	hg, _ := tt.Access("Raccrocher")
	clickRect(tt, hg.Bounds)
	if h.seen["mute"] != 1 || h.seen["hangup"] != 1 || h.seen["open"] != 1 {
		t.Errorf("buttons: %v (they must not open the call)", h.seen)
	}
}

func TestCallBarCountPillAndMuteState(t *testing.T) {
	p := frBar()
	_, tt := newCallBarHarness(t, p, kittest.Options{W: 480, H: 200})
	if _, ok := tt.Access("2 appels"); ok {
		t.Error("a count pill shows for one call")
	}
	p.Count, p.CountLabel, p.MuteOn = 2, "2 appels", true
	_, tt = newCallBarHarness(t, p, kittest.Options{W: 480, H: 200})
	if _, ok := tt.Access("2 appels"); !ok {
		t.Error("no count pill for two calls")
	}
	m, _ := tt.Access("Couper le micro")
	if m.Role != ui.RoleToggleButton || !m.Checked {
		t.Errorf("mute: role %v checked %v", m.Role, m.Checked)
	}
	if got := countText(120); got != "99+" {
		t.Errorf("countText(120) = %q", got)
	}
}

func TestCallBarCanOmitMuteForAHeldCall(t *testing.T) {
	p := frBar()
	p.NoMute = true
	h, tt := newCallBarHarness(t, p, kittest.Options{W: 320, H: 200})
	if _, ok := tt.Access(p.MuteLabel); ok {
		t.Fatal("the held call still offers Mute")
	}
	hang, ok := tt.Access(p.HangUpLabel)
	if !ok || hang.Disabled {
		t.Fatal("Hang up disappeared with Mute")
	}
	clickRect(tt, hang.Bounds)
	if h.seen["hangup"] != 1 || h.seen["mute"] != 0 {
		t.Fatalf("control reports %v", h.seen)
	}
	h.props.NoMute = false
	tt.Frame()
	if _, ok := tt.Access(p.MuteLabel); !ok {
		t.Fatal("Mute did not return when media became active")
	}
}

func TestCallBarTintInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		h, tt := newCallBarHarness(t, frBar(), kittest.Options{W: 480, H: 200, Dark: dark})
		if got := kittest.Pixel(tt, h.res.Rect.X+4, h.res.Rect.Y+h.res.Rect.H/2); !kittest.Near(got, pal.CallLiveSoft, 3) {
			t.Errorf("dark=%v bar fill %+v, want %+v", dark, got, pal.CallLiveSoft)
		}
		p := frBar()
		p.Status = CallStatus{Tone: ToneHeld, Icon: IconPause, Text: "En attente"}
		h2, tt2 := newCallBarHarness(t, p, kittest.Options{W: 480, H: 200, Dark: dark})
		if got := kittest.Pixel(tt2, h2.res.Rect.X+4, h2.res.Rect.Y+h2.res.Rect.H/2); !kittest.Near(got, pal.CallHeldSoft, 3) {
			t.Errorf("dark=%v held bar fill %+v, want %+v", dark, got, pal.CallHeldSoft)
		}
	}
}

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type toggleHarness struct {
	props   ToggleProps
	on      bool
	changed int
	bounds  ui.Rect
}

func (h *toggleHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		p := h.props
		p.On = &h.on
		e := Toggle(c, p)
		h.bounds = e.Bounds()
		if e.Changed() {
			h.changed++
		}
	})
}

func newToggleHarness(t *testing.T, p ToggleProps, o kittest.Options) (*toggleHarness, *ui.Tester) {
	h := &toggleHarness{props: p}
	if o.W == 0 {
		o.W = 200
	}
	if o.H == 0 {
		o.H = 120
	}
	return h, kittest.New(t, h.view, o)
}

func TestToggleLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	l := ToggleSwitchLook(light, false, State{})
	if l.Track != ui.Hex("#d6d3d1") || l.Thumb != ui.Hex("#ffffff") || l.ThumbX != 0 || l.Ringed {
		t.Errorf("light off %+v", l)
	}
	l = ToggleSwitchLook(light, true, State{})
	if l.Track != ui.Hex("#013dc4") || l.ThumbX != 16 {
		t.Errorf("light on %+v", l)
	}
	if got := ToggleSwitchLook(dark, false, State{}).Track; got != ui.Hex("#737373") {
		t.Errorf("dark off track %+v", got)
	}
	if got := ToggleSwitchLook(dark, true, State{}).Track; got != ui.Hex("#ffffff") {
		t.Errorf("dark on track %+v", got)
	}
	if !ToggleSwitchLook(light, false, State{Focus: true}).Ringed || ToggleSwitchLook(light, false, State{Focus: true, Disabled: true}).Ringed {
		t.Error("outline on keyboard focus only, never disabled")
	}
}

func TestToggleSizeAndAccess(t *testing.T) {
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "Réseau local"}, kittest.Options{})
	if h.bounds.W != 40 || h.bounds.H != 24 {
		t.Errorf("size %vx%v, want 40x24", h.bounds.W, h.bounds.H)
	}
	a, ok := tt.Access("Réseau local")
	if !ok || a.Role != ui.RoleSwitch || a.Checked {
		t.Errorf("access %+v ok=%v", a, ok)
	}
}

func TestToggleFlipsByClickSpaceAndEnter(t *testing.T) {
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "Réseau local"}, kittest.Options{})
	tt.Click("Réseau local")
	if !h.on || h.changed != 1 {
		t.Fatalf("click: on %v changed %d", h.on, h.changed)
	}
	if a, _ := tt.Access("Réseau local"); !a.Checked {
		t.Errorf("access not checked: %+v", a)
	}
	kittest.Tab(tt)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if h.on {
		t.Error("Space did not flip it back")
	}
}

func TestToggleEnterFlips(t *testing.T) {
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !h.on {
		t.Error("Enter did not flip the switch")
	}
}

func TestToggleDisabledRejectsInput(t *testing.T) {
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "Réseau local", Disabled: true}, kittest.Options{})
	tt.Click("Réseau local")
	kittest.Tab(tt)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if h.on || h.changed != 0 {
		t.Error("a disabled switch flipped")
	}
	// Half opacity: the off track over the surface at 50 %.
	want := tokens.Light.ToggleTrack.Alpha(0.5).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W-2, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, want, 4) {
		t.Errorf("disabled track %+v, want %+v", got, want)
	}
}

func TestTogglePixelsBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{Dark: dark})
		right := func() ui.Color { return kittest.Pixel(tt, h.bounds.X+h.bounds.W-2, h.bounds.Y+h.bounds.H/2) }
		thumbMid := func(x float32) ui.Color { return kittest.Pixel(tt, h.bounds.X+x, h.bounds.Y+h.bounds.H/2) }
		if got := right(); !kittest.Near(got, p.ToggleTrack, 2) {
			t.Errorf("dark=%v off track %+v want %+v", dark, got, p.ToggleTrack)
		}
		if got := thumbMid(12); !kittest.Near(got, p.ToggleThumb, 2) {
			t.Errorf("dark=%v thumb at rest %+v", dark, got)
		}
		tt.Click("x")
		kittest.Settle(tt)
		if got := kittest.Pixel(tt, h.bounds.X+2, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, p.Accent, 2) {
			t.Errorf("dark=%v on track %+v want %+v", dark, got, p.Accent)
		}
		if got := thumbMid(28); !kittest.Near(got, p.ToggleThumb, 2) {
			t.Errorf("dark=%v thumb after sliding %+v", dark, got)
		}
		// The thumb left the start: the track shows 3+3 DIPs from the left edge.
		if got := thumbMid(6); !kittest.Near(got, p.Accent, 6) {
			t.Errorf("dark=%v thumb still at the start: %+v", dark, got)
		}
	}
}

func TestToggleOutlineOnKeyboardFocus(t *testing.T) {
	h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{})
	at := func() ui.Color { return kittest.Pixel(tt, h.bounds.X-4.5, h.bounds.Y+h.bounds.H/2) }
	if got := at(); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Fatalf("outline at rest %+v", got)
	}
	kittest.Tab(tt)
	// 3 DIP outline at offset 3: ink from 3 to 6 DIPs outside the box.
	if got := at(); !kittest.Near(got, tokens.Light.AccentBorder, 10) {
		t.Errorf("outline %+v, want %+v", got, tokens.Light.AccentBorder)
	}
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, tokens.Light.Surface, 4) {
		t.Errorf("gap between box and outline %+v", got)
	}
	h, tt = newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{})
	tt.Click("x")
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, h.bounds.X-4.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Errorf("outline after a pointer click %+v", got)
	}
}

func TestToggleMotion(t *testing.T) {
	// Normal motion: right after the click the thumb has not moved; reduced
	// motion: it is there on the next frame.
	for _, reduce := range []bool{false, true} {
		h, tt := newToggleHarness(t, ToggleProps{AccessLabel: "x"}, kittest.Options{ReduceMotion: reduce})
		tt.Click("x")
		tt.Frame()
		tt.Frame()
		thumbAtEnd := kittest.Near(kittest.Pixel(tt, h.bounds.X+28, h.bounds.Y+12), tokens.Light.ToggleThumb, 2)
		trackAtAccent := kittest.Near(kittest.Pixel(tt, h.bounds.X+2, h.bounds.Y+12), tokens.Light.Accent, 2)
		if reduce && (!thumbAtEnd || !trackAtAccent) {
			t.Errorf("reduced motion: thumb %v track %v, want immediate", thumbAtEnd, trackAtAccent)
		}
		if !reduce && (thumbAtEnd || trackAtAccent) {
			t.Errorf("normal motion: thumb %v track %v moved without the clock", thumbAtEnd, trackAtAccent)
		}
		if !reduce {
			// 150 ms: done after the clock passes it.
			kittest.Settle(tt)
			if !kittest.Near(kittest.Pixel(tt, h.bounds.X+28, h.bounds.Y+12), tokens.Light.ToggleThumb, 2) {
				t.Error("thumb did not arrive")
			}
		}
	}
}

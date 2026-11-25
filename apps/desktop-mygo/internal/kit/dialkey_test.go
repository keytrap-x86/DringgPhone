package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestDialKeyLookTable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		env := theme.ForPalette(dark, false)
		p := env.P
		rest := DialKeyLook(env, State{}, false)
		if rest.Background != p.Surface || rest.Foreground != p.Text || rest.Border != p.Border || rest.Letters != p.TextMuted {
			t.Errorf("dark=%v rest %+v", dark, rest)
		}
		hov := DialKeyLook(env, State{Hovered: true}, false)
		if hov.Background != p.SurfaceMuted || hov.Border != p.BorderStrong {
			t.Errorf("dark=%v hover %+v", dark, hov)
		}
		flash := DialKeyLook(env, State{}, true)
		press := DialKeyLook(env, State{Pressed: true}, false)
		if flash != press {
			t.Errorf("dark=%v: a press and a flash share one look: %+v vs %+v", dark, flash, press)
		}
		if flash.Background != p.Accent.Alpha(0.14) || flash.Border != p.Accent || flash.Foreground != p.Accent {
			t.Errorf("dark=%v flash %+v", dark, flash)
		}
		if DialKeyLook(env, State{Hovered: true, Disabled: true}, false).Background != p.Surface {
			t.Error("a disabled key does not hover")
		}
		// AA text contrast on every fill the key shows: digit 4.5:1, letters too.
		for name, l := range map[string]DialKeyLookOf{"rest": rest, "hover": hov, "flash": flash} {
			bg := l.Background.Over(p.Surface)
			if r := wcag(l.Foreground, bg); r < 4.5 {
				t.Errorf("dark=%v %s digit contrast %.2f", dark, name, r)
			}
			if r := wcag(l.Letters, bg); r < 4.5 {
				t.Errorf("dark=%v %s letters contrast %.2f", dark, name, r)
			}
			if r := wcag(l.Border, p.Surface); name != "rest" && r < 1.5 {
				t.Errorf("dark=%v %s border contrast %.2f", dark, name, r)
			}
		}
	}
}

func TestKeySizes(t *testing.T) {
	for _, tc := range []struct {
		size KeySize
		w, h float32
	}{{KeyCompact, 72, 56}, {KeyRoomy, 88, 60}, {KeyWide, 96, 64}} {
		var b ui.Rect
		phoneView(t, kittest.Options{W: 200, H: 160}, func(c *ui.Context, env theme.Env) {
			b = DialKey(c, DialKeyProps{Digit: "2", Letters: "ABC", Size: tc.size}).Bounds()
		})
		if b.W != tc.w || b.H != tc.h {
			t.Errorf("size %v: %vx%v, want %vx%v", tc.size, b.W, b.H, tc.w, tc.h)
		}
	}
	for w, want := range map[float32]KeySize{320: KeyCompact, 360: KeyCompact, 479: KeyCompact, 480: KeyRoomy, 760: KeyRoomy, 999: KeyRoomy, 1000: KeyWide, 1040: KeyWide} {
		if got := KeySizeFor(w); got != want {
			t.Errorf("KeySizeFor(%v) = %v, want %v", w, got, want)
		}
	}
}

// kpHarness shows a keypad and records the presses.
type kpHarness struct {
	props   KeypadProps
	flash   KeyFlash
	pressed []string
	res     KeypadResult
}

func (h *kpHarness) view(c *ui.Context, env theme.Env) {
	p := h.props
	p.Flash = &h.flash
	h.res = Keypad(c, p)
	if h.res.Pressed {
		h.pressed = append(h.pressed, h.res.Value)
	}
}

func newKeypad(t *testing.T, p KeypadProps, o kittest.Options) (*kpHarness, *ui.Tester) {
	h := &kpHarness{props: p}
	if p.Keys == nil {
		h.props.Keys = StandardKeys()
	}
	if h.props.AccessLabel == "" {
		h.props.AccessLabel = "Clavier"
	}
	if o.W == 0 {
		o.W, o.H = 360, 400
	}
	tt := phoneView(t, o, h.view)
	kittest.Settle(tt)
	return h, tt
}

func TestKeypadGridSizesAndFit(t *testing.T) {
	for _, tc := range []struct {
		size KeySize
		w    float32 // window width
		gap  float32
	}{{KeyCompact, 320, 8}, {KeyCompact, 360, 8}, {KeyRoomy, 480, 8}, {KeyWide, 1040, 12}} {
		h, tt := newKeypad(t, KeypadProps{Size: tc.size}, kittest.Options{W: int(tc.w), H: 400})
		kw, kh := tc.size.Dimensions()
		wantW, wantH := 3*kw+2*tc.gap, 4*kh+3*tc.gap
		g, ok := tt.AccessByRole(ui.RoleGroup, "Clavier")
		if !ok {
			t.Fatal("no keypad group")
		}
		if g.Bounds.W != wantW || g.Bounds.H != wantH {
			t.Errorf("size %v: pad %vx%v, want %vx%v", tc.size, g.Bounds.W, g.Bounds.H, wantW, wantH)
		}
		if g.Bounds.X+g.Bounds.W > tc.w {
			t.Errorf("width %v: the pad overflows: %+v", tc.w, g.Bounds)
		}
		_ = h
		// The 12 keys are there, in the order of the table.
		one, _ := tt.Access("1")
		two, _ := tt.Access("2, A B C")
		star, _ := tt.Access("*")
		hash, _ := tt.Access("#")
		if two.Bounds.X-one.Bounds.X != kw+tc.gap || star.Bounds.Y-one.Bounds.Y != 3*(kh+tc.gap) || hash.Bounds.X-star.Bounds.X != 2*(kw+tc.gap) {
			t.Errorf("size %v: key positions 1=%+v 2=%+v *=%+v #=%+v", tc.size, one.Bounds, two.Bounds, star.Bounds, hash.Bounds)
		}
	}
}

func TestKeypadReportsValuesFromTheCoreTable(t *testing.T) {
	keys := []KeyDef{
		{Value: "1", Digit: "1"}, {Value: "2", Digit: "2", Letters: "ABC", AccessLabel: "deux, A B C"}, {Value: "3", Digit: "3", Letters: "DEF"},
		{Value: "*", Digit: "*"}, {Value: "+", Digit: "0", Letters: "+", AccessLabel: "zéro, plus"}, {Value: "#", Digit: "#"},
	}
	h, tt := newKeypad(t, KeypadProps{Keys: keys}, kittest.Options{})
	if err := tt.Click("deux, A B C"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("zéro, plus"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(h.pressed) != 2 || h.pressed[0] != "2" || h.pressed[1] != "+" {
		t.Errorf("pressed %v, want [2 +] (Value, not Digit)", h.pressed)
	}
	// Two rows only: the table decides.
	g, _ := tt.AccessByRole(ui.RoleGroup, "Clavier")
	if g.Bounds.H != 2*56+8 {
		t.Errorf("two rows are %v high", g.Bounds.H)
	}
}

func TestKeypadKeyboard(t *testing.T) {
	h, tt := newKeypad(t, KeypadProps{}, kittest.Options{})
	kittest.Tab(tt)
	if !tt.Focused("1") {
		t.Fatal("the first Tab focuses key 1")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	kittest.Tab(tt)
	if !tt.Focused("2, A B C") {
		t.Error("each key is its own tab stop: Tab goes to 2")
	}
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if len(h.pressed) != 2 || h.pressed[0] != "1" || h.pressed[1] != "2" {
		t.Errorf("Enter and Space press the focused key: %v", h.pressed)
	}
	// Disabled keys are skipped and report nothing.
	h, tt = newKeypad(t, KeypadProps{Disabled: true}, kittest.Options{})
	kittest.Tab(tt)
	if tt.Focused("1") {
		t.Error("a disabled key takes no focus")
	}
	tt.Click("1")
	if len(h.pressed) != 0 {
		t.Error("a disabled key reports no press")
	}
}

func TestDialKeyPixelsBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		var b ui.Rect
		mk := func(disabled bool) (*ui.Tester, func() ui.Rect) {
			tt := phoneView(t, kittest.Options{Dark: dark, W: 200, H: 160}, func(c *ui.Context, env theme.Env) {
				b = DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL", Disabled: disabled}).Bounds()
			})
			return tt, func() ui.Rect { return b }
		}
		inside := func(r ui.Rect) (float32, float32) { return r.X + 4, r.Y + r.H/2 }
		tt, bounds := mk(false)
		x, y := inside(bounds())
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, pal.Surface, 2) {
			t.Errorf("dark=%v rest %+v, want %+v", dark, got, pal.Surface)
		}
		kittest.Hover(tt, bounds())
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, pal.SurfaceMuted, 3) {
			t.Errorf("dark=%v hover %+v, want %+v", dark, got, pal.SurfaceMuted)
		}
		// Keyboard focus: the ring sits outside the box.
		tt, bounds = mk(false)
		kittest.Tab(tt)
		r := bounds()
		ring := pal.Accent.Alpha(0.5).Over(pal.Surface)
		if got := kittest.Pixel(tt, r.X-1.5, r.Y+r.H/2); !kittest.Near(got, ring, 8) {
			t.Errorf("dark=%v focus ring %+v, want %+v", dark, got, ring)
		}
		// Disabled: half opacity of the surface fill and border, so nearly the surface.
		tt, bounds = mk(true)
		x, y = inside(bounds())
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, pal.Surface, 3) {
			t.Errorf("dark=%v disabled %+v", dark, got)
		}
		dig := ink(tt, bounds(), pal.Surface)
		tt2, bounds2 := mk(false)
		if en := ink(tt2, bounds2(), pal.Surface); dig >= en {
			t.Errorf("dark=%v: a disabled key must be fainter (%d vs %d ink)", dark, dig, en)
		}
	}
}

// A click flashes the key for 180 ms; reduced motion keeps the hold and drops the fade.
func TestDialKeyFlashHoldsFor180msAndHonoursReducedMotion(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		var b ui.Rect
		var presses int
		tt := phoneView(t, kittest.Options{W: 200, H: 160, ReduceMotion: reduce}, func(c *ui.Context, env theme.Env) {
			k := DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL"})
			b = k.Bounds()
			if k.Clicked() {
				presses++
			}
		})
		x, y := b.X+4, b.Y+b.H/2
		flash := tokens.Light.Accent.Alpha(0.14).Over(tokens.Light.Surface)
		rest := tokens.Light.Surface
		if err := tt.Click("5, J K L"); err != nil {
			t.Fatal(err)
		}
		if presses != 1 {
			t.Fatalf("click not counted: %d", presses)
		}
		// Move the pointer away so hover does not mix in, then read the key at several times.
		tt.Move(190, 150)
		at := func(d time.Duration) ui.Color {
			tt.Advance(d)
			tt.Frame()
			return kittest.Pixel(tt, x, y)
		}
		if reduce {
			// Reduced motion: no fade, the flash is there at once and holds the whole 180 ms.
			if got := at(10 * time.Millisecond); !kittest.Near(got, flash, 3) {
				t.Errorf("reduced: flash at 10ms %+v, want %+v", got, flash)
			}
			if got := at(150 * time.Millisecond); !kittest.Near(got, flash, 3) {
				t.Errorf("reduced: flash at 160ms %+v, want %+v (held)", got, flash)
			}
			if got := at(40 * time.Millisecond); !kittest.Near(got, rest, 3) {
				t.Errorf("reduced: after 200ms %+v, want the rest fill %+v", got, rest)
			}
		} else {
			// Normal motion: the flash colour is reached within the fade and gone after the hold.
			if got := at(130 * time.Millisecond); !kittest.Near(got, flash, 6) {
				t.Errorf("flash at 130ms %+v, want near %+v", got, flash)
			}
			if got := at(400 * time.Millisecond); !kittest.Near(got, rest, 3) {
				t.Errorf("after the flash %+v, want the rest fill %+v", got, rest)
			}
		}
	}
}

func TestKeypadTypedDigitFlashRestartsAndSurvivesReducedMotion(t *testing.T) {
	h, tt := newKeypad(t, KeypadProps{}, kittest.Options{ReduceMotion: true})
	five, _ := tt.Access("5, J K L")
	six, _ := tt.Access("6, M N O")
	fill := func(r ui.Rect) ui.Color { return kittest.Pixel(tt, r.X+4, r.Y+r.H/2) }
	flash := tokens.Light.Accent.Alpha(0.14).Over(tokens.Light.Surface)
	rest := tokens.Light.Surface
	step := func(d time.Duration) {
		tt.Advance(d)
		tt.Frame()
	}
	h.flash.Trigger(tt.Now(), "5")
	step(time.Millisecond)
	if got := fill(five.Bounds); !kittest.Near(got, flash, 3) {
		t.Fatalf("typed 5 does not flash the key: %+v", got)
	}
	if got := fill(six.Bounds); !kittest.Near(got, rest, 3) {
		t.Errorf("key 6 must stay at rest: %+v", got)
	}
	step(100 * time.Millisecond)
	// A second digit arrives: the 5 flash is replaced by the 6 one, which starts afresh.
	h.flash.Trigger(tt.Now(), "6")
	step(time.Millisecond)
	if got := fill(five.Bounds); !kittest.Near(got, rest, 3) {
		t.Errorf("the older flash is cancelled: %+v", got)
	}
	step(150 * time.Millisecond) // 151 ms after the 6: still flashing (the old 5 would be over)
	if got := fill(six.Bounds); !kittest.Near(got, flash, 3) {
		t.Errorf("the new flash restarts its 180 ms: %+v", got)
	}
	step(40 * time.Millisecond)
	if got := fill(six.Bounds); !kittest.Near(got, rest, 3) {
		t.Errorf("flash over after 180 ms: %+v", got)
	}
	var f *KeyFlash
	if on, _ := f.active(tt.Now(), "5"); on {
		t.Error("a nil KeyFlash is idle")
	}
}

func TestDialKeyPressScaleAndReducedMotion(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		var b ui.Rect
		tt := phoneView(t, kittest.Options{W: 200, H: 160, ReduceMotion: reduce}, func(c *ui.Context, env theme.Env) {
			b = DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL"}).Bounds()
		})
		rest := b
		tt.Press(rest.X+rest.W/2, rest.Y+rest.H/2)
		tt.Frame()
		kittest.Settle(tt)
		ratio := b.W / rest.W
		if reduce && b.W != rest.W {
			t.Errorf("reduced motion must not scale: %v", ratio)
		}
		if !reduce && (ratio < 0.984 || ratio > 0.986) {
			t.Errorf("pressed ratio %v, want 0.985", ratio)
		}
	}
}

// Digits are Geist Mono 22 with tabular figures; letters are the sans at 10, 0.1em apart.
func TestDialKeyTypography(t *testing.T) {
	if !tokens.KeyDigit.Mono || !tokens.KeyDigit.Tabular || tokens.KeyDigit.Size != 22 || tokens.KeyDigit.Weight != tokens.WeightMedium {
		t.Errorf("KeyDigit %+v", tokens.KeyDigit)
	}
	if tokens.KeyLetters.Size != 10 || tokens.KeyLetters.Spacing != 0.1 || tokens.KeyLetters.Mono {
		t.Errorf("KeyLetters %+v", tokens.KeyLetters)
	}
}

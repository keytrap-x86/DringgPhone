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
		wantRest := p.Surface
		if dark {
			wantRest = p.SurfaceRaised
		}
		rest := DialKeyLook(env, State{}, false)
		if rest.Background != wantRest || rest.Foreground != p.Text || rest.Border != p.Border || rest.Letters != p.TextMuted {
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
		if flash.Background != p.Accent.Alpha(tokens.KeyFlashAlpha(dark)) || flash.Border != p.Accent || flash.Foreground != p.Accent {
			t.Errorf("dark=%v flash %+v", dark, flash)
		}
		if DialKeyLook(env, State{Hovered: true, Disabled: true}, false).Background != wantRest {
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
	}{{KeyShort, 80, 44}, {KeyCompact, 72, 56}, {KeyRoomy, 88, 60}, {KeyWide, 96, 64}} {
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
	for _, tc := range []struct {
		name               string
		winW, availW, avH  float32
		want               KeySize
	}{
		{"wide-roomy-height", 1280, 500, 400, KeyWide},
		{"wide-steps-to-roomy", 1067, 500, 280, KeyRoomy},
		{"wide-steps-to-compact", 1000, 500, 255, KeyCompact},
		{"medium-steps-to-short", 911, 500, 198, KeyShort},
	} {
		if got := KeySizeForSpace(tc.winW, tc.availW, tc.avH); got != tc.want {
			t.Errorf("%s: KeySizeForSpace(%v,%v,%v) = %v, want %v", tc.name, tc.winW, tc.availW, tc.avH, got, tc.want)
		}
	}
}

// kpHarness shows a keypad and records the presses.
type kpHarness struct {
	props   KeypadProps
	flash   KeyFlash
	pressed []string
	longs   []bool // LongPress of each report
	res     KeypadResult
}

func (h *kpHarness) view(c *ui.Context, env theme.Env) {
	p := h.props
	p.Flash = &h.flash
	h.res = Keypad(c, p)
	if h.res.Pressed {
		h.pressed = append(h.pressed, h.res.Value)
		h.longs = append(h.longs, h.res.LongPress)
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
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	kittest.Settle(tt)
	if !tt.Focused("2, A B C") {
		t.Error("Right moves the focus to 2")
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

// The pad is ONE tab stop; the arrows move among the keys of the 4x3 grid.
func TestKeypadIsOneTabStopWithTwoDimensionalArrows(t *testing.T) {
	// A button after the pad: the second Tab goes there, not to key 2.
	var after ui.Rect
	var pressed []string
	tt := phoneView(t, kittest.Options{W: 360, H: 420}, func(c *ui.Context, env theme.Env) {
		res := Keypad(c, KeypadProps{Keys: StandardKeys(), AccessLabel: "Clavier"})
		if res.Pressed {
			pressed = append(pressed, res.Value)
		}
		after = Button(c, ButtonProps{Label: "Après", Key: "after"}).Bounds()
	})
	kittest.Settle(tt)
	_ = after
	kittest.Tab(tt)
	if !tt.Focused("1") {
		t.Fatal("Tab enters the pad at key 1")
	}
	kittest.Tab(tt)
	if !tt.Focused("Après") || tt.Focused("2, A B C") {
		t.Fatal("the second Tab leaves the pad: it is one tab stop")
	}
	// Shift+Tab comes back to the key that held the focus.
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	kittest.Settle(tt)
	if !tt.Focused("1") {
		t.Fatal("Shift+Tab re-enters the pad at the key that had the focus")
	}
	grid := [][]string{{"1", "2, A B C", "3, D E F"}, {"4, G H I", "5, J K L", "6, M N O"}, {"7, P Q R S", "8, T U V", "9, W X Y Z"}, {"*", "0, +", "#"}}
	move := func(mods ui.Modifiers, k ui.Key) {
		tt.Key(mods, k)
		tt.Frame()
		kittest.Settle(tt)
	}
	at := func(r, c int) {
		t.Helper()
		if !tt.Focused(grid[r][c]) {
			t.Fatalf("expected the focus on %q", grid[r][c])
		}
	}
	move(0, ui.KeyDown)
	at(1, 0)
	// An arrow move shows keyboard focus on the new key: the accent border and the ring.
	if !focusShown(t, tt, grid[1][0]) {
		t.Error("after Down the key that holds the focus shows no focus mark")
	}
	if focusShown(t, tt, "1") {
		t.Error("the key left behind keeps no focus mark")
	}
	move(0, ui.KeyRight)
	at(1, 1)
	move(0, ui.KeyDown)
	move(0, ui.KeyDown)
	at(3, 1) // 0
	move(0, ui.KeyDown)
	at(3, 1) // the grid does not wrap
	move(0, ui.KeyRight)
	move(0, ui.KeyRight)
	at(3, 2) // the grid does not wrap sideways either
	move(0, ui.KeyUp)
	at(2, 2)
	move(0, ui.KeyHome)
	at(2, 0) // start of the row
	move(0, ui.KeyEnd)
	at(2, 2)
	move(ui.Ctrl, ui.KeyHome)
	at(0, 0)
	move(ui.Ctrl, ui.KeyEnd)
	at(3, 2)
	// The focus ring is the keyboard one: Enter presses the key that holds it.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(pressed) != 1 || pressed[0] != "#" {
		t.Errorf("Enter on # pressed %v", pressed)
	}
	// Leaving and coming back lands on #, the key that had the focus.
	kittest.Tab(tt)
	if !tt.Focused("Après") {
		t.Fatal("Tab leaves the pad")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	kittest.Settle(tt)
	if !tt.Focused("#") {
		t.Error("the pad returns to the key that had the focus")
	}
}

// focusShown reports whether the key named name draws its keyboard focus mark: the accent border on its edge.
func focusShown(t *testing.T, tt *ui.Tester, name string) bool {
	t.Helper()
	a, ok := tt.Access(name)
	if !ok {
		t.Fatalf("no key %q", name)
	}
	edge := kittest.Pixel(tt, a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+0.5)
	return kittest.Near(edge, tokens.Light.Accent, 40)
}

func TestKeypadMoveIsPure(t *testing.T) {
	cases := []struct {
		cur, n int
		key    ui.Key
		ctrl   bool
		want   int
	}{
		{0, 12, ui.KeyLeft, false, 0}, {0, 12, ui.KeyUp, false, 0}, {0, 12, ui.KeyRight, false, 1}, {0, 12, ui.KeyDown, false, 3},
		{2, 12, ui.KeyRight, false, 2}, {10, 12, ui.KeyDown, false, 10}, {7, 12, ui.KeyDown, false, 10}, {4, 12, ui.KeyHome, false, 3}, {4, 12, ui.KeyEnd, false, 5},
		{4, 12, ui.KeyHome, true, 0}, {4, 12, ui.KeyEnd, true, 11},
		// A short last row (5 keys): Down from the 3rd column of row 0 lands on the last key.
		{2, 5, ui.KeyDown, false, 4}, {4, 5, ui.KeyEnd, false, 4}, {3, 5, ui.KeyEnd, false, 4},
	}
	for _, c := range cases {
		if got := keypadMove(c.cur, c.n, c.key, c.ctrl); got != c.want {
			t.Errorf("keypadMove(%d, %d, %v, ctrl=%v) = %d, want %d", c.cur, c.n, c.key, c.ctrl, got, c.want)
		}
	}
}

// A click gives the keypad its roving stop: Tab from outside re-enters on the clicked key.
func TestKeypadClickMovesTheRovingStop(t *testing.T) {
	h, tt := newKeypad(t, KeypadProps{}, kittest.Options{})
	if err := tt.Click("5, J K L"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	kittest.Settle(tt)
	if len(h.pressed) != 1 || h.pressed[0] != "5" {
		t.Fatalf("pressed %v", h.pressed)
	}
	if !tt.Focused("5, J K L") {
		t.Fatal("a click focuses the key")
	}
	if focusShown(t, tt, "5, J K L") {
		t.Error("a pointer focus shows no keyboard mark")
	}
	// The arrow keys then move from the clicked key, with the keyboard mark.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	kittest.Settle(tt)
	if !tt.Focused("6, M N O") || !focusShown(t, tt, "6, M N O") {
		t.Errorf("Right after a click moves to 6 with a visible focus (focused=%v)", tt.Focused("6, M N O"))
	}
	if focusShown(t, tt, "5, J K L") {
		t.Error("the clicked key lost its focus")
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
		wantRest := pal.Surface
		if dark {
			wantRest = pal.SurfaceRaised
		}
		tt, bounds := mk(false)
		x, y := inside(bounds())
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, wantRest, 2) {
			t.Errorf("dark=%v rest %+v, want %+v", dark, got, wantRest)
		}
		kittest.Hover(tt, bounds())
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, pal.SurfaceMuted, 3) {
			t.Errorf("dark=%v hover %+v, want %+v", dark, got, pal.SurfaceMuted)
		}
		// Keyboard focus: the ring sits outside the box.
		tt, bounds = mk(false)
		kittest.Tab(tt)
		r := bounds()
		ring := pal.Focus.Alpha(tokens.RingAlpha).Over(pal.Surface)
		if got := kittest.Pixel(tt, r.X-1.5, r.Y+r.H/2); !kittest.Near(got, ring, 8) {
			t.Errorf("dark=%v focus ring %+v, want %+v", dark, got, ring)
		}
		// Disabled: half opacity of the resting fill over the surface.
		tt, bounds = mk(true)
		x, y = inside(bounds())
		wantDis := wantRest.Alpha(tokens.DisabledOpacity).Over(pal.Surface)
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, wantDis, 3) {
			t.Errorf("dark=%v disabled %+v, want %+v", dark, got, wantDis)
		}
		dig := ink(tt, bounds(), pal.Surface)
		tt2, bounds2 := mk(false)
		if en := ink(tt2, bounds2(), pal.Surface); dig >= en {
			t.Errorf("dark=%v: a disabled key must be fainter (%d vs %d ink)", dark, dig, en)
		}
	}
}

// A click flashes the key for 180 ms; reduced motion keeps the hold and drops the fade.
// Parity rows: UI-070.
func TestDialKeyFlashHoldsFor180msAndHonoursReducedMotion(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, reduce := range []bool{false, true} {
			testDialKeyFlash(t, dark, reduce, pal)
		}
	}
}

func testDialKeyFlash(t *testing.T, dark, reduce bool, pal *tokens.Palette) {
	{
		var b ui.Rect
		var presses int
		tt := phoneView(t, kittest.Options{Dark: dark, W: 200, H: 160, ReduceMotion: reduce}, func(c *ui.Context, env theme.Env) {
			k := DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL"})
			b = k.Bounds()
			if k.Clicked() {
				presses++
			}
		})
		x, y := b.X+4, b.Y+b.H/2
		flash := pal.Accent.Alpha(tokens.KeyFlashAlpha(dark)).Over(pal.Surface)
		rest := pal.Surface
		if dark {
			rest = pal.SurfaceRaised
		}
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

// Parity rows: UI-070.
func TestKeypadTypedDigitFlashRestartsAndSurvivesReducedMotion(t *testing.T) {
	h, tt := newKeypad(t, KeypadProps{}, kittest.Options{ReduceMotion: true})
	five, _ := tt.Access("5, J K L")
	six, _ := tt.Access("6, M N O")
	fill := func(r ui.Rect) ui.Color { return kittest.Pixel(tt, r.X+4, r.Y+r.H/2) }
	flash := tokens.Light.Accent.Alpha(tokens.KeyFlashAlpha(false)).Over(tokens.Light.Surface)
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

// The pressed/flash fill must be clearly neither the rest nor the hover fill, in both themes
// (in dark the accent is white: 14 % gave #333333 beside the #242424 hover).
func TestDialKeyFlashFillIsDistinctInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		var b ui.Rect
		mk := func() *ui.Tester {
			return phoneView(t, kittest.Options{Dark: dark, W: 200, H: 160, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
				b = DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL", Flash: true}).Bounds()
			})
		}
		tt := mk()
		flash := kittest.Pixel(tt, b.X+4, b.Y+b.H/2)
		rest, hover := pal.Surface, pal.SurfaceMuted
		if dark {
			rest = pal.SurfaceRaised
		}
		want := pal.Accent.Alpha(tokens.KeyFlashAlpha(dark)).Over(pal.Surface)
		if !kittest.Near(flash, want, 3) {
			t.Errorf("dark=%v flash fill %+v, want %+v", dark, flash, want)
		}
		lum := func(c ui.Color) int { return int(c.R) + int(c.G) + int(c.B) }
		dFlashRest, dFlashHover := abs(lum(flash)-lum(rest)), abs(lum(flash)-lum(hover))
		// 3 channels: >= 24 per channel (72) from both neighbours.
		if dFlashRest < 70 || dFlashHover < 60 {
			t.Errorf("dark=%v: the flash fill %+v is too near the rest %+v (%d) or the hover %+v (%d)", dark, flash, rest, dFlashRest, hover, dFlashHover)
		}
		// Border and digit are the accent (the look is not the fill alone).
		if got := kittest.Pixel(tt, b.X+0.5, b.Y+b.H/2); !kittest.Near(got, pal.Accent, 40) {
			t.Errorf("dark=%v flash border %+v", dark, got)
		}
		// Its digit reads on that fill (accent over the flash fill, 4.5:1).
		if r := wcag(pal.Accent, flash); r < 4.5 {
			t.Errorf("dark=%v digit on the flash fill %.2f:1", dark, r)
		}
		// Hover and rest are what the look table says (so the three are three).
		tt = phoneView(t, kittest.Options{Dark: dark, W: 200, H: 160, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
			b = DialKey(c, DialKeyProps{Digit: "5", Letters: "JKL"}).Bounds()
		})
		kittest.Hover(tt, b)
		if got := kittest.Pixel(tt, b.X+4, b.Y+b.H/2); !kittest.Near(got, hover, 3) {
			t.Errorf("dark=%v hover %+v", dark, got)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Long press on 0 reports "+" once, at the moment tokens.KeyLongPress is up (the key is still down), and the release reports
// nothing; a short press reports "0". Both with and without reduced motion, with the Tester clock.
func TestKeypadLongPressZeroGivesPlus(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		h, tt := newKeypad(t, KeypadProps{}, kittest.Options{ReduceMotion: reduce})
		zero, ok := tt.Access("0, +")
		if !ok {
			t.Fatal("no zero key")
		}
		x, y := zero.Bounds.X+zero.Bounds.W/2, zero.Bounds.Y+zero.Bounds.H/2
		// a short press: "0"
		tt.Press(x, y)
		tt.Frame()
		tt.Advance(tokens.KeyLongPress - 100*time.Millisecond)
		tt.Frame()
		if len(h.pressed) != 0 {
			t.Fatalf("reduce=%v: reported before the release or the time: %v", reduce, h.pressed)
		}
		tt.Release(x, y)
		tt.Frame()
		tt.Frame()
		if len(h.pressed) != 1 || h.pressed[0] != "0" {
			t.Fatalf("reduce=%v: a short press: %v, want [0]", reduce, h.pressed)
		}
		// a long press: "+" at the time, nothing on release
		h.pressed, h.longs = nil, nil
		tt.Press(x, y)
		tt.Frame()
		tt.Advance(tokens.KeyLongPress - 50*time.Millisecond)
		tt.Frame()
		if len(h.pressed) != 0 {
			t.Fatalf("reduce=%v: reported 50 ms early: %v", reduce, h.pressed)
		}
		tt.Advance(60 * time.Millisecond)
		tt.Frame()
		if len(h.pressed) != 1 || h.pressed[0] != "+" || len(h.longs) == 0 || !h.longs[len(h.longs)-1] {
			t.Fatalf("reduce=%v: after the time: %v long=%v", reduce, h.pressed, h.longs)
		}
		// held on: still once
		tt.Advance(2 * time.Second)
		tt.Frame()
		tt.Release(x, y)
		tt.Frame()
		tt.Frame()
		if len(h.pressed) != 1 {
			t.Errorf("reduce=%v: the release or the hold reported again: %v", reduce, h.pressed)
		}
		// a key without a long value does not long-press
		h.pressed = nil
		five, _ := tt.Access("5, J K L")
		fx, fy := five.Bounds.X+five.Bounds.W/2, five.Bounds.Y+five.Bounds.H/2
		tt.Press(fx, fy)
		tt.Frame()
		tt.Advance(2 * time.Second)
		tt.Frame()
		tt.Release(fx, fy)
		tt.Frame()
		tt.Frame()
		if len(h.pressed) != 1 || h.pressed[0] != "5" || h.longs[len(h.longs)-1] {
			t.Errorf("reduce=%v: a held 5: %v", reduce, h.pressed)
		}
	}
}

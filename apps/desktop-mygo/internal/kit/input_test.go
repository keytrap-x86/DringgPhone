package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// fieldHarness shows one Input (or TextArea) on the theme background.
type fieldHarness struct {
	props   InputProps
	area    bool
	areaP   TextAreaProps
	value   string
	changed int
	bounds  ui.Rect
}

func (h *fieldHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		var e ui.Element
		if h.area {
			p := h.areaP
			p.Value = &h.value
			e = TextArea(c, p)
		} else {
			p := h.props
			p.Value = &h.value
			e = Input(c, p)
		}
		h.bounds = e.Bounds()
		if e.Changed() {
			h.changed++
		}
	})
}

func newFieldHarness(t *testing.T, p InputProps, o kittest.Options) (*fieldHarness, *ui.Tester) {
	h := &fieldHarness{props: p}
	if o.W == 0 {
		o.W = 360
	}
	tt := kittest.New(t, h.view, o)
	return h, tt
}

// innerPoint is a point inside the field's box left of the text, where only
// the fill shows.
func innerPoint(r ui.Rect) (x, y float32) { return r.X + 4, r.Y + r.H/2 }

func TestInputLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	rest, focus := State{}, State{Focus: true}
	check := func(name string, got, want ui.Color) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	l := InputLook(light, InputDefault, rest, false)
	check("default light bg", l.Background, ui.Hex("#ffffff"))
	check("default light border", l.Border, ui.Hex("#a6a09b"))
	check("default light fg", l.Foreground, ui.Hex("#0c0a09"))
	check("default light placeholder", l.Placeholder, ui.Hex("#6b645e"))
	if !l.Shadow || l.RingWidth != 0 {
		t.Errorf("rest shadow/ring %+v", l)
	}
	d := InputLook(dark, InputDefault, rest, false)
	check("default dark bg (input 30%)", d.Background, ui.Hex("#737373").Alpha(0.3).Over(ui.Hex("#121212")))
	check("default dark border", d.Border, ui.Hex("#737373"))
	f := InputLook(light, InputDefault, focus, false)
	check("focus border", f.Border, ui.Hex("#013dc4"))
	check("focus ring", f.Ring, ui.Hex("#013dc4").Alpha(0.5))
	if f.RingWidth != 3 {
		t.Errorf("ring width %v", f.RingWidth)
	}
	check("focus ring dark", InputLook(dark, InputDefault, focus, false).Ring, ui.Hex("#ffffff").Alpha(0.5))
	// Invalid: destructive border, ring at 20 % (light) and 40 % (dark).
	iv := InputLook(light, InputDefault, focus, true)
	check("invalid border", iv.Border, ui.Hex("#c52c43"))
	check("invalid ring light", iv.Ring, ui.Hex("#c52c43").Alpha(0.2))
	check("invalid ring dark", InputLook(dark, InputDefault, focus, true).Ring, ui.Hex("#c52c43").Alpha(0.4))
	check("invalid rest", InputLook(light, InputDefault, rest, true).Border, ui.Hex("#c52c43"))
	// A disabled field shows no focus.
	if InputLook(light, InputDefault, State{Disabled: true, Focus: true}, false).RingWidth != 0 {
		t.Error("disabled field shows a ring")
	}
	// Variants.
	form := InputLook(light, InputForm, rest, false)
	check("form bg", form.Background, ui.Hex("#ffffff"))
	check("form dark bg (raised)", InputLook(dark, InputForm, rest, false).Background, ui.Hex("#1a1a1a"))
	if form.Shadow {
		t.Error("form field has no shadow")
	}
	// support.css:7: a support field draws an invalid border in --ui-danger
	// (#b22c40 light, #ffa1ad dark), the shadcn default in --ui-danger-solid.
	check("form invalid light", InputLook(light, InputForm, rest, true).Border, ui.Hex("#b22c40"))
	check("form invalid dark", InputLook(dark, InputForm, rest, true).Border, ui.Hex("#ffa1ad"))
	check("default invalid dark", InputLook(dark, InputDefault, rest, true).Border, ui.Hex("#c52c43"))
	check("text area invalid light", TextAreaLook(light, rest, true).Border, ui.Hex("#b22c40"))
	check("text area invalid dark", TextAreaLook(dark, rest, true).Border, ui.Hex("#ffa1ad"))
	fb := InputLook(light, InputForm, focus, false)
	if fb.RingWidth != 3 || fb.Border != ui.Hex("#013dc4") || fb.Ring != ui.Hex("#013dc4").Alpha(0.5) {
		t.Errorf("form focus %+v", fb)
	}
	check("app bg", InputLook(light, InputApp, rest, false).Background, ui.Hex("#f5f5f4"))
	check("app dark bg", InputLook(dark, InputApp, rest, false).Background, ui.Hex("#242424"))
	check("search bg", InputLook(light, InputSearch, rest, false).Background, ui.Hex("#f5f5f4"))
	cn := InputLook(light, InputConnect, focus, false)
	check("connect bg", cn.Background, ui.Hex("#ffffff"))
	check("connect focus border", cn.Border, ui.Hex("#013dc4"))
	check("connect halo", cn.Ring, ui.Hex("#a6a09b"))
	if cn.RingWidth != 2 || cn.Shadow {
		t.Errorf("connect %+v", cn)
	}
	lg := InputLook(light, InputLog, rest, false)
	check("log border", lg.Border, ui.Hex("#e7e5e4"))
	check("log dark border", InputLook(dark, InputLog, rest, false).Border, ui.Hex("#393939"))
	if !InputLook(light, InputLog, focus, false).Outline || lg.Shadow {
		t.Error("log field: outline on focus, no shadow")
	}
	ta := TextAreaLook(light, focus, false)
	check("textarea bg", ta.Background, ui.Hex("#ffffff"))
	check("textarea focus border", ta.Border, ui.Hex("#013dc4"))
	check("textarea outline", ta.Ring, ui.Hex("#a6a09b"))
	if ta.RingWidth != 3 {
		t.Errorf("textarea outline width %v", ta.RingWidth)
	}
}

func TestInputSizes(t *testing.T) {
	cases := []struct {
		name string
		p    InputProps
		h    float32
	}{
		{"default", InputProps{}, 36},
		{"form", InputProps{Variant: InputForm}, 39},
		{"form 40", InputProps{Variant: InputForm, Height: 40}, 40},
		{"app", InputProps{Variant: InputApp}, 38},
		{"connect", InputProps{Variant: InputConnect}, 44},
		{"search", InputProps{Variant: InputSearch, Leading: IconSearch}, 38},
		{"log", InputProps{Variant: InputLog}, 32},
	}
	for _, c := range cases {
		h, _ := newFieldHarness(t, c.p, kittest.Options{})
		if h.bounds.H != c.h {
			t.Errorf("%s: height %v, want %v", c.name, h.bounds.H, c.h)
		}
		if h.bounds.W < 200 {
			t.Errorf("%s: width %v, a field fills its parent", c.name, h.bounds.W)
		}
	}
	h := &fieldHarness{area: true}
	kittest.New(t, h.view, kittest.Options{W: 360})
	if h.bounds.H < 100 {
		t.Errorf("text area height %v, want at least 100", h.bounds.H)
	}
	h2 := &fieldHarness{area: true, areaP: TextAreaProps{MinHeight: 140}}
	kittest.New(t, h2.view, kittest.Options{W: 360})
	if h2.bounds.H < 140 {
		t.Errorf("text area override %v", h2.bounds.H)
	}
}

func TestViewerPasswordTextBreakpoint(t *testing.T) {
	if got := ViewerPasswordText(760); got.Size != 16 {
		t.Errorf("760 wide: %v, want 16", got.Size)
	}
	if got := ViewerPasswordText(768); got.Size != 14 {
		t.Errorf("768 wide: %v, want 14", got.Size)
	}
	if got := ViewerPasswordText(1040); got.Size != 14 {
		t.Errorf("1040 wide: %v, want 14", got.Size)
	}
}

func TestInputTypingChangedAndSubmitted(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{})
	kittest.Tab(tt)
	tt.Type("abc")
	tt.Frame()
	if h.value != "abc" || h.changed == 0 {
		t.Errorf("value %q, changed %d", h.value, h.changed)
	}
	a, ok := tt.Access("Nom")
	if !ok || a.Role != ui.RoleTextField || a.Value != "abc" {
		t.Errorf("access %+v ok=%v", a, ok)
	}
}

func TestInputPlaceholderAndAccess(t *testing.T) {
	_, tt := newFieldHarness(t, InputProps{AccessLabel: "Code", Placeholder: "123 456 789"}, kittest.Options{})
	a, ok := tt.Access("Code")
	if !ok || a.Placeholder != "123 456 789" || a.Disabled || a.Invalid {
		t.Errorf("access %+v ok=%v", a, ok)
	}
	_, tt = newFieldHarness(t, InputProps{AccessLabel: "Code", Invalid: true, Disabled: true}, kittest.Options{})
	a, _ = tt.Access("Code")
	if !a.Invalid || !a.Disabled {
		t.Errorf("access states %+v", a)
	}
	// B-24: a password field is exposed as one and never shows its text.
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Mot de passe", Password: true}, kittest.Options{})
	kittest.Tab(tt)
	tt.Type("secret")
	tt.Frame()
	a, _ = tt.Access("Mot de passe")
	if !a.Password || h.value != "secret" {
		t.Errorf("password field %+v, value %q", a, h.value)
	}
	if tt.HasText("secret") {
		t.Error("a password field exposes its text")
	}
	// It keeps the text off the clipboard.
	tt.SetClipboard("")
	tt.Command("selectAll")
	tt.Command("copy")
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Errorf("a password field copied %q", got)
	}
	// Paste works as in the source's type=password field (only copy is blocked).
	tt.SetClipboard("collé")
	tt.Command("selectAll")
	tt.Command("paste")
	tt.Frame()
	if h.value != "collé" {
		t.Errorf("paste into a password field gave %q, want the pasted text", h.value)
	}
	// A plain field copies as usual.
	h, tt = newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{})
	kittest.Tab(tt)
	tt.Type("visible")
	tt.Command("selectAll")
	tt.Command("copy")
	tt.Frame()
	if got := tt.Clipboard(); got != "visible" {
		t.Errorf("a plain field copied %q, want visible", got)
	}
}

func TestInputDisabledRejectsInput(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom", Disabled: true}, kittest.Options{})
	kittest.Tab(tt)
	tt.Type("abc")
	tt.Click("Nom")
	tt.Type("def")
	tt.Frame()
	if h.value != "" || h.changed != 0 {
		t.Errorf("a disabled field took input: %q (%d changes)", h.value, h.changed)
	}
	if tt.Focused("Nom") {
		t.Error("a disabled field took the focus")
	}
	// Half opacity: the fill over the surface is the surface (white on
	// white), so check the border pixel instead: strong border at 50 %.
	x, y := h.bounds.X+h.bounds.W/2, h.bounds.Y
	want := tokens.Light.BorderStrong.Alpha(0.5).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 10) {
		t.Errorf("disabled border %+v, want about %+v", got, want)
	}
}

func TestInputFillsInBothThemes(t *testing.T) {
	cases := []struct {
		v    InputVariant
		dark bool
		want ui.Color
	}{
		{InputDefault, false, tokens.Light.Surface},
		{InputDefault, true, tokens.Dark.BorderStrong.Alpha(0.3).Over(tokens.Dark.Surface)},
		{InputForm, false, tokens.Light.SurfaceRaised},
		{InputForm, true, tokens.Dark.SurfaceRaised},
		{InputApp, false, tokens.Light.SurfaceMuted},
		{InputApp, true, tokens.Dark.SurfaceMuted},
		{InputConnect, true, tokens.Dark.Surface},
		{InputLog, true, tokens.Dark.Surface},
	}
	for _, c := range cases {
		h, tt := newFieldHarness(t, InputProps{Variant: c.v}, kittest.Options{Dark: c.dark})
		x, y := innerPoint(h.bounds)
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, c.want, 3) {
			t.Errorf("variant %d dark=%v: fill %+v, want %+v", c.v, c.dark, got, c.want)
		}
	}
	// The border is drawn: the top edge pixel is the strong border color.
	h, tt := newFieldHarness(t, InputProps{}, kittest.Options{})
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, tokens.Light.BorderStrong, 8) {
		t.Errorf("top border %+v, want near %+v", got, tokens.Light.BorderStrong)
	}
}

func TestInputFocusBorderAndRing(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{Dark: dark})
		ringAt := func() ui.Color { return kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2) }
		if got := ringAt(); !kittest.Near(got, p.Surface, 2) {
			t.Fatalf("dark=%v: ring visible at rest %+v", dark, got)
		}
		kittest.Tab(tt)
		want := p.Accent.Alpha(0.5).Over(p.Surface)
		if got := ringAt(); !kittest.Near(got, want, 8) {
			t.Errorf("dark=%v: ring %+v, want %+v", dark, got, want)
		}
		if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, p.Accent, 8) {
			t.Errorf("dark=%v: focus border %+v, want accent %+v", dark, got, p.Accent)
		}
	}
	// A text field shows its focus for a pointer click too.
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{})
	tt.Click("Nom")
	kittest.Settle(tt)
	want := tokens.Light.Accent.Alpha(0.5).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, want, 8) {
		t.Errorf("ring after click %+v, want %+v", got, want)
	}
}

func TestInputInvalidRing(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom", Invalid: true}, kittest.Options{})
	kittest.Tab(tt)
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, ui.Hex("#c52c43"), 8) {
		t.Errorf("invalid border %+v", got)
	}
	want := ui.Hex("#c52c43").Alpha(0.2).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, want, 8) {
		t.Errorf("invalid ring %+v, want %+v", got, want)
	}
}

func TestConnectInputHalo(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Code", Variant: InputConnect}, kittest.Options{})
	kittest.Tab(tt)
	want := tokens.Light.AccentBorder
	if got := kittest.Pixel(tt, h.bounds.X-1, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, want, 8) {
		t.Errorf("halo %+v, want %+v", got, want)
	}
	// The 2 DIP halo ends there: 3 DIPs out it is the surface again.
	if got := kittest.Pixel(tt, h.bounds.X-3, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, tokens.Light.Surface, 4) {
		t.Errorf("outside the halo %+v", got)
	}
}

func TestInputReducedMotionBorderIsImmediate(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{ReduceMotion: reduce})
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Frame()
		got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y)
		atAccent := kittest.Near(got, tokens.Light.Accent, 8)
		if reduce && !atAccent {
			t.Errorf("reduced motion: border %+v, want accent at once", got)
		}
		if !reduce && atAccent {
			t.Errorf("normal motion: border already accent without the clock moving")
		}
	}
}

func TestSearchInputLeavesRoomForIcon(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Rechercher", Variant: InputSearch, Leading: IconSearch}, kittest.Options{})
	if h.bounds.H != 38 {
		t.Fatalf("height %v", h.bounds.H)
	}
	// The icon ink sits in the first 34 DIPs.
	img := tt.Image()
	ink := func(x0, x1 int) (n int) {
		for y := int(h.bounds.Y) + 2; y < int(h.bounds.Y+h.bounds.H)-2; y++ {
			for x := x0; x < x1; x++ {
				if img.RGBAAt(x, y).R < 200 {
					n++
				}
			}
		}
		return
	}
	left := int(h.bounds.X)
	if ink(left+11, left+27) == 0 {
		t.Error("no search icon ink at left 11")
	}
}

func TestTextAreaFocusOutlineAndDisabled(t *testing.T) {
	h := &fieldHarness{area: true, areaP: TextAreaProps{AccessLabel: "Adresses"}}
	tt := kittest.New(t, h.view, kittest.Options{W: 360})
	kittest.Tab(tt)
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+20); !kittest.Near(got, tokens.Light.AccentBorder, 8) {
		t.Errorf("outline %+v, want %+v", got, tokens.Light.AccentBorder)
	}
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, tokens.Light.Accent, 8) {
		t.Errorf("focus border %+v", got)
	}
	tt.Type("a\nb")
	tt.Frame()
	if h.value != "a\nb" {
		t.Errorf("value %q", h.value)
	}
	h = &fieldHarness{area: true, areaP: TextAreaProps{AccessLabel: "Adresses", Disabled: true}}
	tt = kittest.New(t, h.view, kittest.Options{W: 360})
	kittest.Tab(tt)
	tt.Type("zzz")
	tt.Frame()
	if h.value != "" {
		t.Errorf("disabled text area took %q", h.value)
	}
}

func TestInputSelectionIsAccent(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom"}, kittest.Options{})
	kittest.Tab(tt)
	tt.Type("WWWW")
	tt.Command("selectAll")
	tt.Frame()
	img := tt.Image()
	found := false
	for y := int(h.bounds.Y) + 4; y < int(h.bounds.Y+h.bounds.H)-4; y++ {
		for x := int(h.bounds.X) + 12; x < int(h.bounds.X)+60; x++ {
			c := img.RGBAAt(x, y)
			if kittest.Near(ui.Color{R: c.R, G: c.G, B: c.B, A: 255}, tokens.Light.Accent, 12) {
				found = true
			}
		}
	}
	if !found {
		t.Error("selected text is not highlighted with the accent")
	}
}

func TestInputFormShowsFocus(t *testing.T) {
	h, tt := newFieldHarness(t, InputProps{AccessLabel: "Nom", Variant: InputForm}, kittest.Options{})
	kittest.Tab(tt)
	want := tokens.Light.Accent.Alpha(0.5).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, want, 8) {
		t.Errorf("form field ring %+v, want %+v", got, want)
	}
}

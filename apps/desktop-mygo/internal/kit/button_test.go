package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// harness shows one button on the theme background and records what the
// last frame saw.
type harness struct {
	props   ButtonProps
	clicked int
	bounds  ui.Rect
	reduce  bool
}

func (h *harness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		b := Button(c, h.props)
		h.bounds = b.Bounds()
		if b.Clicked() {
			h.clicked++
		}
	})
}

func newHarness(t *testing.T, p ButtonProps, o kittest.Options) (*harness, *ui.Tester) {
	h := &harness{props: p}
	tt := kittest.New(t, h.view, o)
	return h, tt
}

// pad returns a point inside the button, left of its text, where only the
// background shows.
func pad(r ui.Rect) (x, y float32) { return r.X + 3, r.Y + r.H/2 }

func TestSizes(t *testing.T) {
	cases := []struct {
		name  string
		props ButtonProps
		h, w  float32 // w 0: only check it is wider than h
	}{
		{"default", ButtonProps{Label: "Connexion"}, 36, 0},
		{"sm", ButtonProps{Label: "Connexion", Size: SizeSm}, 32, 0},
		{"lg", ButtonProps{Label: "Connexion", Size: SizeLg}, 40, 0},
		{"icon", ButtonProps{Icon: IconCopy, AccessLabel: "Copier", Size: SizeIcon}, 36, 36},
		{"icon-sm", ButtonProps{Icon: IconCopy, AccessLabel: "Copier", Size: SizeIconSm}, 32, 32},
		{"icon-lg", ButtonProps{Icon: IconCopy, AccessLabel: "Copier", Size: SizeIconLg}, 40, 40},
		{"override", ButtonProps{Label: "Connexion", Height: 30, MinWidth: 138}, 30, 138},
	}
	for _, c := range cases {
		h, _ := newHarness(t, c.props, kittest.Options{})
		if h.bounds.H != c.h {
			t.Errorf("%s: height %v, want %v", c.name, h.bounds.H, c.h)
		}
		if c.w > 0 && h.bounds.W != c.w {
			t.Errorf("%s: width %v, want %v", c.name, h.bounds.W, c.w)
		}
	}
	// Padding 16 each side around the text at the default size, 12 with an icon.
	plain, _ := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	withIcon, _ := newHarness(t, ButtonProps{Label: "Connexion", Icon: IconCopy}, kittest.Options{})
	// padding 12+12 plus icon 16 and gap 8, against padding 16+16.
	if got := withIcon.bounds.W - plain.bounds.W; got != 16 {
		t.Errorf("icon button is %v wider than the plain one, want 16", got)
	}
}

func TestLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	rest, hover, focus := State{}, State{Hovered: true}, State{Focus: true}
	check := func(name string, got, want ui.Color) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	l := ButtonLook(light, VariantDefault, rest)
	check("default light bg", l.Background, ui.Hex("#013dc4"))
	check("default light fg", l.Foreground, ui.Hex("#ffffff"))
	check("default light hover", ButtonLook(light, VariantDefault, hover).Background, ui.Hex("#013dc4").Alpha(0.9))
	d := ButtonLook(dark, VariantDefault, rest)
	check("default dark bg", d.Background, ui.Hex("#75aeff"))
	check("default dark fg", d.Foreground, ui.Hex("#07152e"))
	check("destructive light", ButtonLook(light, VariantDestructive, rest).Background, ui.Hex("#c52c43"))
	check("destructive dark (full strength >= 3:1)", ButtonLook(dark, VariantDestructive, rest).Background, ui.Hex("#c52c43"))
	check("destructive hover 90%", ButtonLook(dark, VariantDestructive, hover).Background, ui.Hex("#c52c43").Alpha(0.9))
	check("destructive ring light", ButtonLook(light, VariantDestructive, rest).Ring, light.P.Focus)
	check("destructive ring dark", ButtonLook(dark, VariantDestructive, rest).Ring, dark.P.Focus)
	o := ButtonLook(light, VariantOutline, rest)
	check("outline bg", o.Background, ui.Hex("#ffffff"))
	check("outline border", o.Border, ui.Hex("#e7e5e4"))
	if o.BorderWidth != 1 {
		t.Errorf("outline border width %v", o.BorderWidth)
	}
	oh := ButtonLook(light, VariantOutline, hover)
	check("outline hover bg", oh.Background, ui.Hex("#f5f5f4"))
	check("outline hover fg", oh.Foreground, ui.Hex("#013dc4"))
	check("outline dark border", ButtonLook(dark, VariantOutline, rest).Border, ui.Hex("#768399"))
	check("outline dark bg (raised)", ButtonLook(dark, VariantOutline, rest).Background, ui.Hex("#151a23"))
	check("secondary", ButtonLook(light, VariantSecondary, rest).Background, ui.Hex("#f5f5f4"))
	check("secondary fg", ButtonLook(light, VariantSecondary, rest).Foreground, ui.Hex("#57534e"))
	check("secondary hover 80%", ButtonLook(light, VariantSecondary, hover).Background, ui.Hex("#f5f5f4").Alpha(0.8))
	g := ButtonLook(light, VariantGhost, rest)
	check("ghost transparent", g.Background, ui.Transparent)
	if g.Shadow {
		t.Error("ghost has no shadow")
	}
	check("ghost hover bg", ButtonLook(light, VariantGhost, hover).Background, ui.Hex("#f5f5f4"))
	check("ghost dark hover (accent/50)", ButtonLook(dark, VariantGhost, hover).Background, ui.Hex("#1a2c4a").Alpha(0.5))
	lk := ButtonLook(light, VariantLink, hover)
	if !lk.Underline || lk.Foreground != ui.Hex("#013dc4") || ButtonLook(light, VariantLink, rest).Underline {
		t.Errorf("link %+v", lk)
	}
	check("focus border", ButtonLook(light, VariantOutline, focus).Border, ui.Hex("#013dc4"))
	check("ring light", ButtonLook(light, VariantDefault, rest).Ring, ui.Hex("#013dc4").Alpha(tokens.RingAlpha))
	check("ring dark", ButtonLook(dark, VariantDefault, rest).Ring, dark.P.Focus.Alpha(tokens.RingAlpha))
	// A disabled button never shows hover.
	if ButtonLook(light, VariantDefault, State{Disabled: true, Hovered: true}).Background != ui.Hex("#013dc4") {
		t.Error("disabled button must not hover")
	}
}

func TestRestColorsInBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{Dark: dark})
		x, y := pad(h.bounds)
		want := tokens.Light.Accent
		if dark {
			want = tokens.Dark.Accent
		}
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 2) {
			t.Errorf("dark=%v: button fill %+v, want %+v", dark, got, want)
		}
	}
	// Outline: the fill is the surface and the border is drawn.
	h, tt := newHarness(t, ButtonProps{Label: "Aide", Variant: VariantOutline}, kittest.Options{})
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, tokens.Light.Border, 6) {
		t.Errorf("outline top border pixel %+v, want near %+v", got, tokens.Light.Border)
	}
}

func TestHoverFadesAndReducedMotion(t *testing.T) {
	want := ui.Hex("#013dc4").Alpha(0.9).Over(tokens.Light.Surface)

	// Normal motion: right after the pointer arrives the clock has not moved,
	// so the fill is still the rest color; once settled it is the hover color.
	h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	x, y := pad(h.bounds)
	tt.Move(h.bounds.X+h.bounds.W/2, h.bounds.Y+h.bounds.H/2)
	tt.Frame()
	if got := kittest.Pixel(tt, x, y); kittest.Near(got, want, 2) && !kittest.Near(got, tokens.Light.Accent, 2) {
		t.Errorf("hover jumped without transition: %+v", got)
	}
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 3) {
		t.Errorf("settled hover fill %+v, want %+v", got, want)
	}
	tt.Move(400, 200) // leave
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, tokens.Light.Accent, 2) {
		t.Errorf("fill after leaving %+v", got)
	}

	// Reduced motion: the hover color is there on the very next frame.
	h, tt = newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{ReduceMotion: true})
	x, y = pad(h.bounds)
	tt.Move(h.bounds.X+h.bounds.W/2, h.bounds.Y+h.bounds.H/2)
	tt.Frame()
	tt.Frame()
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 3) {
		t.Errorf("reduced motion hover %+v, want immediate %+v", got, want)
	}
}

func TestPressScale(t *testing.T) {
	h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	rest := h.bounds
	tt.Press(rest.X+rest.W/2, rest.Y+rest.H/2)
	tt.Frame()
	kittest.Settle(tt)
	got := h.bounds.W / rest.W
	if got < 0.984 || got > 0.986 {
		t.Errorf("pressed width ratio %v, want 0.985", got)
	}

	h, tt = newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{ReduceMotion: true})
	rest = h.bounds
	tt.Press(rest.X+rest.W/2, rest.Y+rest.H/2)
	tt.Frame()
	kittest.Settle(tt)
	if h.bounds.W != rest.W {
		t.Errorf("reduced motion must not scale: %v vs %v", h.bounds.W, rest.W)
	}
}

func TestClickDisabledAndAccessibleName(t *testing.T) {
	h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	if err := tt.Click("Connexion"); err != nil || h.clicked != 1 {
		t.Fatalf("click: %v, clicked %d", err, h.clicked)
	}
	h, tt = newHarness(t, ButtonProps{Label: "Connexion", Disabled: true}, kittest.Options{})
	tt.Click("Connexion")
	if h.clicked != 0 {
		t.Error("a disabled button must not report clicks")
	}
	// Icon-only: the accessible name is the access label.
	_, tt = newHarness(t, ButtonProps{Icon: IconCopy, AccessLabel: "Copier", Size: SizeIconSm, Variant: VariantGhost}, kittest.Options{})
	if _, ok := tt.Access("Copier"); !ok {
		t.Error("icon button has no accessible name")
	}
}

func TestFocusRingOnKeyboardFocusOnly(t *testing.T) {
	h, tt := newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	// 1.5 DIPs outside the left edge: inside the 3 DIP ring, outside the box.
	ring := func() ui.Color { return kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2) }
	if got := ring(); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Fatalf("ring visible at rest: %+v", got)
	}
	kittest.Tab(tt)
	want := tokens.Light.Accent.Alpha(tokens.RingAlpha).Over(tokens.Light.Surface)
	if got := ring(); !kittest.Near(got, want, 6) {
		t.Errorf("keyboard focus ring %+v, want %+v (focus at 70%%)", got, want)
	}
	// Destructive uses the full-strength Focus offset outline (3 DIP gap + 2 DIP stroke).
	for _, dark := range []bool{false, true} {
		pal := tokens.PaletteFor(dark, false)
		dh, dtt := newHarness(t, ButtonProps{Label: "Supprimer", Variant: VariantDestructive}, kittest.Options{Dark: dark, ReduceMotion: true})
		kittest.Tab(dtt)
		// Gap of 3 DIPs is surface, outline sits at 3..5 DIPs outside the box.
		if got := kittest.Pixel(dtt, dh.bounds.X-1.5, dh.bounds.Y+dh.bounds.H/2); !kittest.Near(got, pal.Surface, 4) {
			t.Errorf("dark=%v destructive outline gap %+v, want surface %+v", dark, got, pal.Surface)
		}
		if got := kittest.Pixel(dtt, dh.bounds.X-4, dh.bounds.Y+dh.bounds.H/2); !kittest.Near(got, pal.Focus, 12) {
			t.Errorf("dark=%v destructive focus outline %+v, want focus %+v", dark, got, pal.Focus)
		}
	}
	// Mouse click focuses but must not show the ring.
	h, tt = newHarness(t, ButtonProps{Label: "Connexion"}, kittest.Options{})
	tt.Click("Connexion")
	kittest.Settle(tt)
	if got := kittest.Pixel(tt, h.bounds.X-1.5, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, tokens.Light.Surface, 2) {
		t.Errorf("ring after a pointer click: %+v", got)
	}
}

func TestDisabledSolidUsesNeutralMutedFill(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, tt := newHarness(t, ButtonProps{Label: "Connexion", Disabled: true}, kittest.Options{Dark: dark})
		x, y := pad(h.bounds)
		want, _, ok := DisabledSolidLook(theme.ForPalette(dark, false), VariantDefault)
		if !ok {
			t.Fatalf("dark=%v: no disabled solid look", dark)
		}
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 4) {
			t.Errorf("dark=%v: disabled fill %+v, want neutral muted %+v", dark, got, want)
		}
	}
}

func TestBarButtonLook(t *testing.T) {
	light := theme.ForPalette(false, false)
	bg, fg := BarButtonLook(light, false, State{})
	if bg != ui.Transparent || fg != ui.Hex("#57534e") {
		t.Errorf("rest %+v %+v", bg, fg)
	}
	bg, fg = BarButtonLook(light, false, State{Hovered: true})
	if bg != ui.Hex("#f5f5f4") || fg != ui.Hex("#0c0a09") {
		t.Errorf("hover %+v %+v", bg, fg)
	}
	bg, fg = BarButtonLook(light, true, State{Hovered: true})
	if bg != ui.Hex("#c52c43") || fg != ui.Hex("#ffffff") {
		t.Errorf("close hover %+v %+v", bg, fg)
	}
	if bg, _ = BarButtonLook(theme.ForPalette(true, false), false, State{Hovered: true}); bg != ui.Hex("#252d3d") {
		t.Errorf("dark hover %+v", bg)
	}
	if bg, _ = BarButtonLook(light, false, State{Hovered: true, Disabled: true}); bg != ui.Transparent {
		t.Error("disabled bar button must not hover")
	}
}

func TestBarButtonHoverAndDisabledOpacity(t *testing.T) {
	var bounds ui.Rect
	var clicks int
	disabled := false
	view := func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			b := BarButton(c, BarButtonProps{Icon: IconMinus, AccessLabel: "Réduire", Width: 46, Height: 31, Disabled: disabled, DefaultCursor: true})
			bounds = b.Bounds()
			if b.Clicked() {
				clicks++
			}
		})
	}
	tt := kittest.New(t, view, kittest.Options{W: 200, H: 100})
	kittest.Hover(tt, bounds)
	if got := kittest.Pixel(tt, bounds.X+2, bounds.Y+2); !kittest.Near(got, tokens.Light.Hover, 2) {
		t.Errorf("hover fill %+v, want %+v", got, tokens.Light.Hover)
	}
	// The bar button does not scale on press (ui-color-motion).
	rest := bounds
	tt.Press(rest.X+rest.W/2, rest.Y+rest.H/2)
	kittest.Settle(tt)
	if bounds.W != rest.W {
		t.Errorf("bar button scaled to %v on press", bounds.W)
	}
	tt.Release(rest.X+rest.W/2, rest.Y+rest.H/2)
	if clicks != 1 {
		t.Errorf("clicks %d", clicks)
	}
	disabled = true
	tt.Move(190, 90)
	kittest.Settle(tt)
	// Disabled: 45 % opacity of the icon; the click is ignored.
	tt.Click("Réduire")
	if clicks != 1 {
		t.Error("disabled bar button reported a click")
	}
}

// B-09: a disabled bar button shows at 45 % (not MyGo's 50 %).
func TestBarButtonDisabledIsFortyFivePercent(t *testing.T) {
	disabled := false
	var bounds ui.Rect
	view := func(c *ui.Context) {
		env := theme.Of(c)
		ui.Column(c).Fill().Padding(20).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			bounds = BarButton(c, BarButtonProps{Icon: IconSettings, IconSize: 15, AccessLabel: "x", Width: 46, Height: 31, Disabled: disabled}).Bounds()
		})
	}
	ink := func(tt *ui.Tester) (n int) {
		img := tt.Image()
		for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
			for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
				n += 255 - int(img.RGBAAt(x, y).R)
			}
		}
		return
	}
	tt := kittest.New(t, view, kittest.Options{W: 120, H: 80})
	on := ink(tt)
	disabled = true
	tt = kittest.New(t, view, kittest.Options{W: 120, H: 80})
	off := ink(tt)
	if on == 0 {
		t.Fatal("no icon ink")
	}
	if r := float64(off) / float64(on); r < 0.42 || r > 0.48 {
		t.Errorf("disabled/enabled ink ratio %.3f, want about 0.45", r)
	}
}

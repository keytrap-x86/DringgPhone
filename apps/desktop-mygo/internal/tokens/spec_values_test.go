package tokens

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Literal values of ui-spec 1.1 to 1.8, typed from the spec and not read from
// theme.css, so a wrong generated value or a wrong spec transcription fails.

type pair struct {
	name        string
	light, dark ui.Color
	gotL, gotD  ui.Color
}

func checkPairs(t *testing.T, rows []pair) {
	t.Helper()
	for _, r := range rows {
		if r.gotL != r.light {
			t.Errorf("%s light: got %+v, want %+v", r.name, r.gotL, r.light)
		}
		if r.gotD != r.dark {
			t.Errorf("%s dark: got %+v, want %+v", r.name, r.gotD, r.dark)
		}
	}
}

func hx(l, d string, gl, gd ui.Color, name string) pair {
	return pair{name: name, light: ui.Hex(l), dark: ui.Hex(d), gotL: gl, gotD: gd}
}

// A-05
func TestAccentTokens(t *testing.T) {
	checkPairs(t, []pair{
		hx("#013dc4", "#ffffff", Light.Accent, Dark.Accent, "accent"),
		hx("#0032a5", "#e5e5e5", Light.AccentHover, Dark.AccentHover, "accent hover"),
		hx("#f5f5f4", "#242424", Light.AccentSoft, Dark.AccentSoft, "accent soft"),
		hx("#ffffff", "#013dc4", Light.OnAccent, Dark.OnAccent, "text on accent"),
	})
}

// A-06
func TestInfoTokens(t *testing.T) {
	checkPairs(t, []pair{hx("#013dc4", "#8db4ff", Light.Info, Dark.Info, "info")})
}

// A-07
func TestSuccessTokens(t *testing.T) {
	checkPairs(t, []pair{
		hx("#236e4e", "#8dd7ae", Light.Success, Dark.Success, "success text"),
		hx("#eff8f2", "#2c4035", Light.SuccessSoft, Dark.SuccessSoft, "success background"),
		hx("#c9e3d3", "#61836c", Light.SuccessBorder, Dark.SuccessBorder, "success border"),
	})
}

// A-12 and A-13
func TestOverlayAndShadowTokens(t *testing.T) {
	checkPairs(t, []pair{
		hx("#0c0a0960", "#00000080", Light.Overlay, Dark.Overlay, "dialog overlay"),
		hx("#0c0a0910", "#00000033", Light.ShadowColor, Dark.ShadowColor, "small shadow"),
		hx("#0c0a0924", "#00000052", Light.DialogShadow, Dark.DialogShadow, "dialog shadow"),
	})
	// The rgb(0 0 0 / 18%) fallback of the source is not carried: no token holds it.
	for _, c := range []ui.Color{Light.ShadowColor, Dark.ShadowColor, Light.DialogShadow, Dark.DialogShadow} {
		if c.A == 0x2e {
			t.Errorf("shadow colour %+v looks like the 18%% fallback", c)
		}
	}
	// The spec shadows resolve to those tokens in each palette.
	for _, s := range []struct {
		sh      Shadow
		l, d    ui.Color
		x, y, b float32
	}{
		{ShadowDialogLarge, Light.DialogShadow, Dark.DialogShadow, 0, 20, 70},
		{ShadowDialogSmall, Light.DialogShadow, Dark.DialogShadow, 0, 20, 60},
		{ShadowSelect, Light.DialogShadow, Dark.DialogShadow, 0, 4, 12},
		{ShadowMenu, Light.ShadowColor, Dark.ShadowColor, 0, 8, 28},
		{ShadowTooltip, Light.ShadowColor, Dark.ShadowColor, 0, 2, 8},
	} {
		if s.sh.Resolve(&Light) != s.l || s.sh.Resolve(&Dark) != s.d || s.sh.X != s.x || s.sh.Y != s.y || s.sh.Blur != s.b {
			t.Errorf("shadow %+v", s.sh)
		}
	}
}

// A-14
func TestTextureDotTokens(t *testing.T) {
	checkPairs(t, []pair{hx("#79716b26", "#a3a3a326", Light.TextureDot, Dark.TextureDot, "texture dot")})
	if Light.TextureDot.A != 0x26 || Dark.TextureDot.A != 0x26 {
		t.Error("texture dot alpha must be 15 %")
	}
}

// A-17
func TestMacWindowColours(t *testing.T) {
	for name, p := range map[string][2]ui.Color{
		"close": {WindowClose, ui.Hex("#ff5f57")}, "minimise": {WindowMinimise, ui.Hex("#febc2e")},
		"fullscreen": {WindowFullscreen, ui.Hex("#28c840")}, "symbol": {WindowSymbol, ui.Hex("#000000a6")},
		"ring": {WindowBorder, ui.Hex("#0000001a")},
	} {
		if p[0] != p[1] {
			t.Errorf("%s: got %+v, want %+v", name, p[0], p[1])
		}
	}
}

// The first-paint window color follows the theme: it equals Surface of each palette.
func TestWindowBackground(t *testing.T) {
	want := "light-dark(" + hexOf(Light.Surface) + ", " + hexOf(Dark.Surface) + ")"
	if WindowBackgroundCSS != want {
		t.Errorf("WindowBackgroundCSS = %q, want %q", WindowBackgroundCSS, want)
	}
}

func hexOf(c ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// A-24
func TestFontFallbackStacks(t *testing.T) {
	if want := []string{"Geist", "Segoe UI", "system-ui", "sans-serif"}; !reflect.DeepEqual(FontSansStack, want) {
		t.Errorf("sans stack %v", FontSansStack)
	}
	if want := []string{"Geist Mono", "Consolas", "monospace"}; !reflect.DeepEqual(FontMonoStack, want) {
		t.Errorf("mono stack %v", FontMonoStack)
	}
	if FontSans != "Geist, Segoe UI, system-ui, sans-serif" || FontMono != "Geist Mono, Consolas, monospace" {
		t.Errorf("handed families %q / %q", FontSans, FontMono)
	}
}

// A-26, A-27, A-28 and A-32: one row of the typography table per assertion.
func TestTypographyTable(t *testing.T) {
	type want struct {
		name   string
		got    TextStyle
		size   float32
		weight int
		mono   bool
		em     float32 // letter spacing in em
		px     float32 // letter spacing in DIPs when SpacingPx
	}
	rows := []want{
		{"body", Body, 14, 400, false, 0, 0},
		{"log", LogText, 11, 400, true, 0, 0},
		{"list row name", ListRowName, 14, 500, false, 0, 0},
		{"list row meta", ListRowMeta, 11, 400, true, 0, 0},
		{"titlebar version", TitlebarVersion, 10, 400, true, 0, 0},
		{"page title", PageTitle, 18, 550, false, -0.025, 0},
		{"dialog title", DialogTitle, 21, 650, false, 0, -0.4},
		{"large dialog title", DialogTitleLarge, 24, 550, false, 0, 0},
		{"menu item", MenuItemText, 13, 400, false, 0, 0},
		{"menu heading", MenuHeading, 12, 600, false, 0, 0},
		{"menu help", MenuHelp, 11, 400, false, 0, 0},
		{"menu shortcut", MenuShortcut, 12, 400, true, 0, 0},
	}
	for _, r := range rows {
		if r.got.Size != r.size || r.got.Weight != r.weight || r.got.Mono != r.mono {
			t.Errorf("%s: %+v", r.name, r.got)
		}
		if r.px != 0 {
			if !r.got.SpacingPx || r.got.LetterSpacingDIP() != r.px {
				t.Errorf("%s: spacing %v px, want %v", r.name, r.got.LetterSpacingDIP(), r.px)
			}
		} else if r.got.SpacingPx || r.got.Spacing != r.em {
			t.Errorf("%s: spacing %v em, want %v", r.name, r.got.Spacing, r.em)
		}
	}
	if Body.LineHeight != 1.5 {
		t.Errorf("body line height %v, want 1.5", Body.LineHeight)
	}
}

// A-34
func TestSingleRadius(t *testing.T) {
	if Radius != 4 || BadgeCornerRadius != Radius {
		t.Errorf("radius %v / badge %v", Radius, BadgeCornerRadius)
	}
}

// A-36
func TestBorderWidths(t *testing.T) {
	if BorderWidth != 1 || BorderWidthActive != 2 || ToggleOutline != 3 {
		t.Errorf("borders %v %v %v", BorderWidth, BorderWidthActive, ToggleOutline)
	}
}

// A-40
func TestSpacingSteps(t *testing.T) {
	want := []float32{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 30, 32, 34, 36, 38, 40}
	if !reflect.DeepEqual(SpacingSteps, want) {
		t.Errorf("spacing steps %v", SpacingSteps)
	}
}

// A-41
func TestZLayers(t *testing.T) {
	for name, p := range map[string][2]int{
		"resize handles": {ZResizeHandles, 2147483647}, "dialog": {ZDialog, 101}, "overlay": {ZOverlay, 100},
		"menu": {ZMenu, 100}, "select": {ZSelect, 50}, "titlebar": {ZTitlebar, 20},
	} {
		if p[0] != p[1] {
			t.Errorf("z %s = %d, want %d", name, p[0], p[1])
		}
	}
}

// A-42
func TestMotionTokens(t *testing.T) {
	if MotionFast != 100*time.Millisecond || MotionExit != 100*time.Millisecond ||
		MotionDuration != 140*time.Millisecond || MotionSlideDuration != 240*time.Millisecond {
		t.Errorf("durations %v %v %v %v", MotionFast, MotionExit, MotionDuration, MotionSlideDuration)
	}
	if MotionEase != [4]float32{0.2, 0.7, 0.2, 1} || MotionSlideEase != [4]float32{0.4, 0, 0.2, 1} {
		t.Errorf("easings %v %v", MotionEase, MotionSlideEase)
	}
	if MotionPressScale != 0.985 || MotionDialogScale != 0.985 {
		t.Errorf("scales %v %v", MotionPressScale, MotionDialogScale)
	}
}

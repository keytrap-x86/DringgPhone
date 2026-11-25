package theme

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/tokens"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]Preference{"light": Light, "dark": Dark, "system": System, "": System, "blue": System, "LIGHT": System} {
		if got := Parse(in); got != want {
			t.Errorf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildMapsTokens(t *testing.T) {
	light, dark := Build(false, ui.Preferences{}), Build(true, ui.Preferences{})
	if light.Accent != ui.Hex("#013dc4") || light.AccentText != ui.Hex("#ffffff") {
		t.Errorf("light accent pair %+v / %+v", light.Accent, light.AccentText)
	}
	if dark.Accent != ui.Hex("#ffffff") || dark.AccentText != ui.Hex("#013dc4") {
		t.Errorf("dark accent pair %+v / %+v", dark.Accent, dark.AccentText)
	}
	if light.Radius != 4 || dark.Radius != 4 {
		t.Errorf("radius %v %v", light.Radius, dark.Radius)
	}
	if light.Background != ui.Hex("#ffffff") || dark.Background != ui.Hex("#121212") {
		t.Errorf("backgrounds %+v %+v", light.Background, dark.Background)
	}
	if !dark.Dark || light.Dark {
		t.Error("Dark flag")
	}
	if light.Font != tokens.FontSans || light.FontSize != 14 {
		t.Errorf("font %q %v", light.Font, light.FontSize)
	}
	if got := dark.ScrollbarStyle; got.Thumb != ui.Hex("#737373") || got.Hover != ui.Hex("#8a8a8a") || got.Active != ui.Hex("#a3a3a3") || got.Track != ui.Hex("#121212") {
		t.Errorf("dark scrollbar %+v", got)
	}
	if got := Build(false, ui.Preferences{TextScale: 1.25}).FontSize; got != 17.5 {
		t.Errorf("text scale font size %v", got)
	}
}

func TestManagerPersistsAndFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	var sources []string
	m := NewManager(prefs.NewStore(path), func(s string) { sources = append(sources, s) })
	if m.Preference() != System {
		t.Fatal("default must be system")
	}
	var seen []Preference
	off := m.Subscribe(func(p Preference) { seen = append(seen, p) })
	if err := m.Set(Dark); err != nil {
		t.Fatal(err)
	}
	if m.Preference() != Dark || len(seen) != 1 || seen[0] != Dark || sources[len(sources)-1] != "dark" {
		t.Errorf("after Set: %q %v %v", m.Preference(), seen, sources)
	}
	off()
	off()
	m.Set(Light)
	if len(seen) != 1 {
		t.Error("unsubscribed callback still called")
	}
	// A new process reads the file.
	again := NewManager(prefs.NewStore(path), nil)
	if again.Preference() != Light {
		t.Errorf("reloaded %q", again.Preference())
	}
	// Garbage in the file falls back to system.
	bad := &prefs.Memory{}
	bad.Set(StorageKey, "purple")
	if NewManager(bad, nil).Preference() != System {
		t.Error("invalid value must read as system")
	}
	m.Start()
	if sources[len(sources)-1] != "light" {
		t.Errorf("Start pushed %v", sources)
	}
}

func TestApplyFollowsSystemAndOverride(t *testing.T) {
	m := NewManager(&prefs.Memory{}, nil)
	var env Env
	var dark bool
	view := func(c *ui.Context) {
		env = m.Apply(c)
		dark = c.Theme().Dark
		ui.Text(c, "x")
	}
	tt := ui.NewTester(view, 100, 40)
	tt.Frame()
	if env.Dark || env.P != &tokens.Light {
		t.Fatal("system light expected")
	}
	tt.SetDark(true)
	tt.Frame()
	if !env.Dark || env.P != &tokens.Dark || !dark {
		t.Fatal("system dark expected after the system changed, although SetTheme ran last frame")
	}
	m.Set(Light)
	tt.Frame()
	if env.Dark || dark {
		t.Fatal("explicit light must win over a dark system")
	}
	tt.SetDark(false)
	m.Set(Dark)
	tt.Frame()
	if !env.Dark {
		t.Fatal("explicit dark must win over a light system")
	}
	m.Set(System)
	tt.Frame()
	if env.Dark {
		t.Fatal("back to system: light")
	}
}

func TestReduceMotion(t *testing.T) {
	var env Env
	tt := ui.NewTesterWith(func(c *ui.Context) { env = Of(c); ui.Text(c, "x") }, 80, 30, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Frame()
	if !env.ReduceMotion || env.PressScale() != 1 || env.DialogScale() != 1 || env.Motion(tokens.MotionFast) != 0 {
		t.Errorf("reduced env %+v", env)
	}
	still := ForPalette(false, false)
	if still.PressScale() != 0.985 || still.Motion(tokens.MotionFast) != tokens.MotionFast {
		t.Errorf("normal env %+v", still)
	}
}

// Dialogs and popovers draw above the window, outside the root's subtree. They
// must still carry the tokens, in both themes (ui-spec 2, "portal content").
func TestPortalContentUsesTokens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		m := NewManager(&prefs.Memory{}, nil)
		open := true
		var panel ui.Rect
		view := func(c *ui.Context) {
			m.Apply(c)
			ui.Column(c).Fill()
			ui.Modal(c, &open, func() {
				b := ui.Column(c).Padding(40).Children(func() { ui.Text(c, "Contenu") })
				panel = b.Bounds()
			})
		}
		tt := ui.NewTesterWith(view, 400, 300, ui.TesterOptions{Dark: dark})
		tt.Frame()
		tt.Frame()
		if !tt.HasText("Contenu") {
			t.Fatal("the modal is not shown")
		}
		img := tt.Image()
		at := img.RGBAAt(int(panel.X)+20, int(panel.Y)+20)
		want := tokens.Light.Surface
		if dark {
			want = tokens.Dark.Surface
		}
		if int(at.R) != int(want.R) || int(at.G) != int(want.G) || int(at.B) != int(want.B) {
			t.Errorf("dark=%v: modal panel pixel %v, want surface %+v", dark, at, want)
		}
	}
}

// A-51: the system high-contrast setting selects the derived palette, in Build
// (MyGo widgets) and in Of (kit components), and leaves accent and surfaces.
func TestHighContrastPalette(t *testing.T) {
	for _, dark := range []bool{false, true} {
		base := tokens.PaletteFor(dark, false)
		hc := tokens.PaletteFor(dark, true)
		if hc.Border != base.Text || hc.BorderStrong != base.Text || hc.TextMuted != base.Text ||
			hc.TextSecondary != base.Text || hc.ScrollbarThumb != base.Text {
			t.Errorf("dark=%v: contrast palette keeps weak colors: %+v", dark, hc)
		}
		if hc.Surface != base.Surface || hc.Accent != base.Accent || hc.Danger != base.Danger {
			t.Errorf("dark=%v: contrast palette changed surfaces or accents", dark)
		}
		th := Build(dark, ui.Preferences{HighContrast: true})
		if th.Border != base.Text || th.TextMuted != base.Text {
			t.Errorf("dark=%v: Build ignores HighContrast", dark)
		}
		if plain := Build(dark, ui.Preferences{}); plain.Border != base.BorderStrong {
			t.Errorf("dark=%v: Build changed without HighContrast", dark)
		}
	}
	var got Env
	tt := kittest.New(t, func(c *ui.Context) { got = Of(c) }, kittest.Options{HighContrast: true})
	_ = tt
	if !got.HighContrast || got.P != tokens.PaletteFor(false, true) {
		t.Errorf("Of ignores HighContrast: %+v", got)
	}
}

// A-48 and A-50: system, light and dark, stored under the original key and
// values in the preferences file (not localStorage).
func TestPreferenceKeyAndValues(t *testing.T) {
	if StorageKey != "dringg.theme.v1" {
		t.Fatalf("storage key %q", StorageKey)
	}
	if string(System) != "system" || string(Light) != "light" || string(Dark) != "dark" {
		t.Errorf("values %q %q %q", System, Light, Dark)
	}
	path := filepath.Join(t.TempDir(), "preferences.json")
	m := NewManager(prefs.NewStore(path), nil)
	for _, p := range []Preference{Dark, Light, System} {
		if err := m.Set(p); err != nil {
			t.Fatal(err)
		}
		if v, ok := prefs.NewStore(path).Get("dringg.theme.v1"); !ok || v != string(p) {
			t.Errorf("file holds %q (%v) after Set(%q)", v, ok, p)
		}
	}
	if NewManager(prefs.NewStore(filepath.Join(t.TempDir(), "none.json")), nil).Preference() != System {
		t.Error("no file must fall back to system")
	}
}

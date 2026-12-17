package theme

import (
	"os"
	"path/filepath"
	"strings"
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
	if dark.Accent != ui.Hex("#75aeff") || dark.AccentText != ui.Hex("#07152e") {
		t.Errorf("dark accent pair %+v / %+v", dark.Accent, dark.AccentText)
	}
	if light.Radius != 4 || dark.Radius != 4 {
		t.Errorf("radius %v %v", light.Radius, dark.Radius)
	}
	if light.Background != ui.Hex("#ffffff") || dark.Background != ui.Hex("#0e1116") {
		t.Errorf("backgrounds %+v %+v", light.Background, dark.Background)
	}
	if !dark.Dark || light.Dark {
		t.Error("Dark flag")
	}
	if light.Font != tokens.FontSans || light.FontSize != 14 {
		t.Errorf("font %q %v", light.Font, light.FontSize)
	}
	if got := dark.ScrollbarStyle; got.Thumb != ui.Hex("#475266") || got.Hover != ui.Hex("#62708a") || got.Active != ui.Hex("#7e8da8") || got.Track != ui.Hex("#0e1116") {
		t.Errorf("dark scrollbar %+v", got)
	}
	if got := Build(false, ui.Preferences{TextScale: 1.25}).FontSize; got != 17.5 {
		t.Errorf("text scale font size %v", got)
	}
}

// testKey is the key of the tests; the app builds its own from platform.AppIdentity.
const testKey = "test.pref.appearance"

func TestManagerPersistsAndFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	var sources []string
	m := NewManager(prefs.NewStore(path), testKey, func(s string) { sources = append(sources, s) })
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
	again := NewManager(prefs.NewStore(path), testKey, nil)
	if again.Preference() != Light {
		t.Errorf("reloaded %q", again.Preference())
	}
	// Garbage in the file falls back to system.
	bad := &prefs.Memory{}
	bad.Set(testKey, "purple")
	if NewManager(bad, testKey, nil).Preference() != System {
		t.Error("invalid value must read as system")
	}
	m.Start()
	if sources[len(sources)-1] != "light" {
		t.Errorf("Start pushed %v", sources)
	}
}

// Parity rows: UI-228.
func TestApplyFollowsSystemAndOverride(t *testing.T) {
	m := NewManager(&prefs.Memory{}, testKey, nil)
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
		m := NewManager(&prefs.Memory{}, testKey, nil)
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

// The preference is stored under the key the caller gives, as one of the three
// values system, light, dark: the format of the existing preferences file
// (<app id>.pref.appearance). Nothing is written under another key.
func TestPreferenceKeyAndValues(t *testing.T) {
	if string(System) != "system" || string(Light) != "light" || string(Dark) != "dark" {
		t.Errorf("values %q %q %q", System, Light, Dark)
	}
	path := filepath.Join(t.TempDir(), "preferences.json")
	m := NewManager(prefs.NewStore(path), testKey, nil)
	for _, p := range []Preference{Dark, Light, System} {
		if err := m.Set(p); err != nil {
			t.Fatal(err)
		}
		if v, ok := prefs.NewStore(path).Get(testKey); !ok || v != string(p) {
			t.Errorf("file holds %q (%v) after Set(%q)", v, ok, p)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), ":") != 1 {
		t.Errorf("exactly one key expected in the file:\n%s", raw)
	}
	if NewManager(prefs.NewStore(filepath.Join(t.TempDir(), "none.json")), testKey, nil).Preference() != System {
		t.Error("no file must fall back to system")
	}
	for _, v := range []string{"", "Dark", "auto", "dark "} {
		bad := &prefs.Memory{}
		bad.Set(testKey, v)
		if NewManager(bad, testKey, nil).Preference() != System {
			t.Errorf("stored %q must read as system", v)
		}
	}
}

// The key is a parameter: another key never sees the value, and an empty key
// persists nothing.
func TestManagerKeyIsAParameter(t *testing.T) {
	store := &prefs.Memory{}
	NewManager(store, "a.pref.appearance", nil).Set(Dark)
	if v, ok := store.Get("a.pref.appearance"); !ok || v != "dark" {
		t.Fatalf("stored %q %v", v, ok)
	}
	if NewManager(store, "b.pref.appearance", nil).Preference() != System {
		t.Error("another key must not see the value")
	}
	if NewManager(store, "a.pref.appearance", nil).Preference() != Dark {
		t.Error("same key must reload")
	}
	mem := &prefs.Memory{}
	m := NewManager(mem, "", nil)
	m.Set(Light)
	if m.Preference() != Light {
		t.Error("an empty key keeps the choice in memory")
	}
	if _, ok := mem.Get(""); ok {
		t.Error("an empty key must not be written")
	}
	if off := m.Subscribe(nil); off == nil {
		t.Error("Subscribe(nil) returns a usable off function")
	} else {
		off()
	}
	m.Set(Dark) // must not panic
}

// The toolkit's default focus ring (what a control that keeps MyGo's own ring draws) is the Focus token in every palette, never
// the plain accent, which is white in dark.
// Parity rows: UI-253.
func TestBuildSetsTheToolkitFocusToTheFocusToken(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, hc := range []bool{false, true} {
			p := tokens.PaletteFor(dark, hc)
			th := Build(dark, ui.Preferences{HighContrast: hc})
			if th.Focus != p.Focus {
				t.Errorf("dark=%v hc=%v: theme focus %+v, want the Focus token %+v", dark, hc, th.Focus, p.Focus)
			}
		}
	}
}

func TestCompactModeThemeSpacing(t *testing.T) {
	normal := BuildWith(false, ui.Preferences{}, false)
	compact := BuildWith(false, ui.Preferences{}, true)
	if normal.Spacing != tokens.ThemeSpacingDefault {
		t.Errorf("default Spacing = %v, want %v", normal.Spacing, tokens.ThemeSpacingDefault)
	}
	if compact.Spacing != tokens.ThemeSpacingCompact {
		t.Errorf("compact Spacing = %v, want %v", compact.Spacing, tokens.ThemeSpacingCompact)
	}
	m := NewManager(&prefs.Memory{}, testKey, nil)
	wantCompact := false
	var env Env
	tt := ui.NewTester(func(c *ui.Context) {
		env = m.ApplyWith(c, wantCompact)
		ui.Text(c, "x")
	}, 100, 40)
	tt.Frame()
	if env.Compact {
		t.Fatal("default ApplyWith(false) returned Compact=true")
	}
	wantCompact = true
	tt.Frame()
	if !env.Compact {
		t.Fatal("ApplyWith(true) returned Compact=false")
	}
	wantCompact = false
	tt.Frame()
	if env.Compact {
		t.Fatal("ApplyWith(false) did not restore Compact=false")
	}
}

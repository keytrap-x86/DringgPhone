package kit

import (
	"errors"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// fakeChrome records the native calls.
type fakeChrome struct {
	calls       []string
	err         error
	max, full   bool
	reentrantFn func()
}

func (f *fakeChrome) do(n string) error {
	f.calls = append(f.calls, n)
	if f.reentrantFn != nil {
		f.reentrantFn()
	}
	return f.err
}
func (f *fakeChrome) Minimize() error         { return f.do("min") }
func (f *fakeChrome) ToggleMaximize() error   { return f.do("max") }
func (f *fakeChrome) ToggleFullScreen() error { return f.do("full") }
func (f *fakeChrome) Close() error            { return f.do("close") }
func (f *fakeChrome) IsMaximized() bool       { return f.max }
func (f *fakeChrome) IsFullScreen() bool      { return f.full }

var testControls = WindowControlLabels{Minimize: "Réduire la fenêtre", Maximize: "Agrandir la fenêtre", Restore: "Restaurer la fenêtre", Close: "Fermer la fenêtre"}

type barHarness struct {
	props   TitleBarProps
	bar     ui.Rect
	status  ui.Rect
	clicks  map[string]int
	errs    []WindowAction
	leading ui.Rect
}

func (h *barHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	if h.clicks == nil {
		h.clicks = map[string]int{}
	}
	ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		p := h.props
		p.Controls = testControls
		p.OnError = func(a WindowAction, _ error) { h.errs = append(h.errs, a) }
		p.Leading = func() {
			h.leading = ui.Box(c.Key("mark")).Size(16, 16).Background(env.P.BrandInk).Radius(tokens.Radius).Bounds()
			Text(c, "DringgPhone", tokens.CardTitle).SingleLine()
		}
		p.Status = func() {
			chip := StatusChip(c, StatusChipProps{State: ChipOK, Text: "Prêt", Chevron: true})
			h.status = chip.Bounds()
			if chip.Clicked() {
				h.clicks["status"]++
			}
		}
		p.Trailing = func() {
			for _, a := range []struct {
				k    string
				icon *ui.SVG
			}{{"Aide", IconCircleHelp}, {"Réglages", IconSettings}} {
				if BarButton(c, BarButtonProps{Key: a.k, AccessLabel: a.k, Tooltip: a.k, Icon: a.icon, IconSize: tokens.TitleBarActionIcon,
					Width: tokens.TitleBarActionSize, Height: tokens.TitleBarActionSize}).Clicked() {
					h.clicks[a.k]++
				}
			}
		}
		h.bar = TitleBar(c, p).Bounds()
		ui.Box(c).Grow(1)
	})
}

func newBar(t *testing.T, p TitleBarProps, o kittest.Options) (*barHarness, *ui.Tester) {
	h := &barHarness{props: p}
	if p.Label == "" {
		h.props.Label = "Barre de titre"
	}
	if o.W == 0 {
		o.W, o.H = 1040, 120
	}
	tt := kittest.New(t, h.view, o)
	kittest.Settle(tt)
	return h, tt
}

func TestTitleBarLeftPad(t *testing.T) {
	lights := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
	cases := []struct {
		os    OS
		in    ui.TitleBar
		full  bool
		want  float32
		label string
	}{
		{Darwin, lights, false, 70 + 12, "macOS: after the lights and a 12 gap"},
		{Darwin, ui.TitleBar{}, false, tokens.TitleBarMacLightsWidth + 12, "macOS with no report: the reserved width"},
		{Darwin, lights, true, 12, "macOS full screen: the lights are hidden"},
		{Windows, ui.TitleBar{}, false, 12, "Windows"},
		{Linux, lights, false, 12, "Linux ignores insets (HideWindowButtons makes them zero)"},
	}
	for _, c := range cases {
		if got := TitleBarLeftPad(c.os, c.in, c.full); got != c.want {
			t.Errorf("%s: %v, want %v", c.label, got, c.want)
		}
	}
}

func TestTitleBarMacLayout(t *testing.T) {
	ins := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
	h, tt := newBar(t, TitleBarProps{OS: Darwin, Insets: &ins}, kittest.Options{})
	if h.bar.H != 32 || h.bar.W != 1040 {
		t.Errorf("bar %+v", h.bar)
	}
	if !approx(h.leading.X, 82) {
		t.Errorf("the brand starts at %v, want 70 + 12 = 82", h.leading.X)
	}
	for _, n := range []string{"Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
		if _, ok := tt.Access(n); ok {
			t.Errorf("macOS keeps the native lights: no %q control drawn", n)
		}
	}
	// The right edge: the last action ends 8 DIPs before the edge.
	last, _ := tt.AccessByRole(ui.RoleButton, "Réglages")
	if !approx(last.Bounds.X+last.Bounds.W, 1040-8) {
		t.Errorf("last action ends at %v, want 1032", last.Bounds.X+last.Bounds.W)
	}
	// Insets also arrive from the context (what MyGo reports): same result.
	h2 := &barHarness{props: TitleBarProps{OS: Darwin, Label: "Barre"}}
	tt2 := kittest.New(t, h2.view, kittest.Options{W: 1040, H: 120})
	tt2.SetTitleBar(ins)
	tt2.Frame()
	tt2.Frame()
	if !approx(h2.leading.X, 82) {
		t.Errorf("insets from the context: brand at %v", h2.leading.X)
	}
	// Full screen: no lights, the plain 12.
	h3, _ := newBar(t, TitleBarProps{OS: Darwin, Insets: &ins, FullScreen: true}, kittest.Options{})
	if !approx(h3.leading.X, 12) {
		t.Errorf("full screen: brand at %v, want 12", h3.leading.X)
	}
}

func TestTitleBarWindowsLayout(t *testing.T) {
	h, tt := newBar(t, TitleBarProps{OS: Windows}, kittest.Options{})
	if h.bar.H != 32 {
		t.Errorf("bar height %v", h.bar.H)
	}
	if !approx(h.leading.X, 12) {
		t.Errorf("brand at %v, want 12", h.leading.X)
	}
	min, ok1 := tt.AccessByRole(ui.RoleButton, "Réduire la fenêtre")
	max, ok2 := tt.AccessByRole(ui.RoleButton, "Agrandir la fenêtre")
	cl, ok3 := tt.AccessByRole(ui.RoleButton, "Fermer la fenêtre")
	if !ok1 || !ok2 || !ok3 {
		t.Fatal("the three window controls are drawn")
	}
	for _, a := range []ui.AccessInfo{min, max, cl} {
		if a.Bounds.W != 46 || a.Bounds.H != 31 {
			t.Errorf("Windows control %+v, want 46x31", a.Bounds)
		}
	}
	if !approx(cl.Bounds.X+cl.Bounds.W, 1040) {
		t.Errorf("close is flush right: ends at %v", cl.Bounds.X+cl.Bounds.W)
	}
	if !approx(max.Bounds.X-min.Bounds.X, 46) || !approx(cl.Bounds.X-max.Bounds.X, 46) {
		t.Errorf("controls are adjacent: %v %v %v", min.Bounds.X, max.Bounds.X, cl.Bounds.X)
	}
	// Actions sit before the divider; the chip after the brand.
	set, _ := tt.AccessByRole(ui.RoleButton, "Réglages")
	if set.Bounds.X+set.Bounds.W > min.Bounds.X-1 {
		t.Error("the actions come before the window controls")
	}
	if h.status.X < h.leading.X+16 {
		t.Errorf("the chip %+v comes after the brand %+v", h.status, h.leading)
	}
	if a, ok := tt.AccessByRole(ui.RoleBanner, "Barre de titre"); !ok || a.Bounds.H != 32 {
		t.Errorf("banner %+v %v", a, ok)
	}
}

func TestTitleBarLinuxLayout(t *testing.T) {
	h, tt := newBar(t, TitleBarProps{OS: Linux}, kittest.Options{})
	min, _ := tt.AccessByRole(ui.RoleButton, "Réduire la fenêtre")
	max, _ := tt.AccessByRole(ui.RoleButton, "Agrandir la fenêtre")
	cl, _ := tt.AccessByRole(ui.RoleButton, "Fermer la fenêtre")
	for _, a := range []ui.AccessInfo{min, max, cl} {
		if a.Bounds.W != 32 || a.Bounds.H != 28 {
			t.Errorf("Linux control %+v, want 32x28", a.Bounds)
		}
	}
	if !approx(max.Bounds.X-(min.Bounds.X+min.Bounds.W), 2) || !approx(cl.Bounds.X-(max.Bounds.X+max.Bounds.W), 2) {
		t.Errorf("gap of 2: %v %v %v", min.Bounds.X, max.Bounds.X, cl.Bounds.X)
	}
	if !approx(cl.Bounds.X+cl.Bounds.W, 1040-6) {
		t.Errorf("6 DIPs of padding on the right: ends at %v", cl.Bounds.X+cl.Bounds.W)
	}
	if !approx(h.leading.X, 12) {
		t.Errorf("brand at %v", h.leading.X)
	}
}

func TestTitleBarControlsCallChromeAndRestoreSwapsLabelAndIcon(t *testing.T) {
	fc := &fakeChrome{}
	h, tt := newBar(t, TitleBarProps{OS: Windows, Chrome: fc}, kittest.Options{})
	for _, n := range []string{"Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
		if err := tt.Click(n); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if len(fc.calls) != 3 || fc.calls[0] != "min" || fc.calls[1] != "max" || fc.calls[2] != "close" {
		t.Errorf("native calls %v", fc.calls)
	}
	if len(h.errs) != 0 {
		t.Errorf("errors %v", h.errs)
	}
	// Maximised: the control reads "restore" and shows the two-squares glyph.
	_, tt2 := newBar(t, TitleBarProps{OS: Windows, Chrome: fc, Maximized: true}, kittest.Options{})
	if _, ok := tt2.Access("Agrandir la fenêtre"); ok {
		t.Error("maximised: the maximise name goes")
	}
	a, ok := tt2.AccessByRole(ui.RoleButton, "Restaurer la fenêtre")
	if !ok {
		t.Fatal("maximised: restore control")
	}
	// The glyphs differ (square vs two squares): compare the ink of the two states.
	_, ttMax := newBar(t, TitleBarProps{OS: Windows, Chrome: fc}, kittest.Options{})
	norm, _ := ttMax.AccessByRole(ui.RoleButton, "Agrandir la fenêtre")
	if maskDiff(inkMask(ttMax, norm.Bounds, tokens.Light.Surface), inkMask(tt2, a.Bounds, tokens.Light.Surface)) < 0.01 {
		t.Error("the restore glyph must differ from the maximise glyph")
	}
	// Full screen: the same control leaves full screen instead of toggling maximise.
	fc2 := &fakeChrome{}
	_, tt3 := newBar(t, TitleBarProps{OS: Linux, Chrome: fc2, FullScreen: true}, kittest.Options{})
	if err := tt3.Click("Restaurer la fenêtre"); err != nil {
		t.Fatal(err)
	}
	if len(fc2.calls) != 1 || fc2.calls[0] != "full" {
		t.Errorf("full screen restore calls %v", fc2.calls)
	}
}

func TestTitleBarErrorsAndBusyGuard(t *testing.T) {
	fc := &fakeChrome{err: errors.New("boom")}
	h, tt := newBar(t, TitleBarProps{OS: Windows, Chrome: fc}, kittest.Options{})
	tt.Click("Réduire la fenêtre")
	tt.Frame()
	if len(h.errs) != 1 || h.errs[0] != ActionMinimize {
		t.Errorf("errors %v", h.errs)
	}
	// A request that arrives while an operation runs is ignored: reentrancy from the native call.
	fc2 := &fakeChrome{}
	fc2.reentrantFn = func() {
		if len(fc2.calls) == 1 {
			// Simulate a second click during the first call by running the guard again.
			busy := true
			runWindowAction(&busy, TitleBarProps{}, ActionClose, func() error { fc2.calls = append(fc2.calls, "ignored"); return nil })
		}
	}
	_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: fc2}, kittest.Options{})
	tt.Click("Fermer la fenêtre")
	tt.Frame()
	if len(fc2.calls) != 1 {
		t.Errorf("a second operation during the first must be ignored: %v", fc2.calls)
	}
	// Busy from the caller: the controls are disabled and report nothing.
	fc3 := &fakeChrome{}
	_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: fc3, Busy: true}, kittest.Options{})
	if a, _ := tt.AccessByRole(ui.RoleButton, "Fermer la fenêtre"); !a.Disabled {
		t.Error("busy disables the controls")
	}
	tt.Click("Fermer la fenêtre")
	if len(fc3.calls) != 0 {
		t.Errorf("busy controls report no click: %v", fc3.calls)
	}
	// No Chrome: inert, no panic.
	_, tt = newBar(t, TitleBarProps{OS: Windows}, kittest.Options{})
	tt.Click("Fermer la fenêtre")
}

func TestTitleBarSlotsStayInteractiveAndTabOrder(t *testing.T) {
	h, tt := newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{})
	if err := tt.Click("Prêt"); err != nil || h.clicks["status"] != 1 {
		t.Fatalf("the chip inside the bar takes clicks: %v %v", err, h.clicks)
	}
	if err := tt.Click("Réglages"); err != nil || h.clicks["Réglages"] != 1 {
		t.Fatalf("the action takes clicks: %v %v", err, h.clicks)
	}
	// Tab order: the chip, the actions, then the window controls.
	_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{})
	var order []string
	for i := 0; i < 6; i++ {
		kittest.Tab(tt)
		for _, n := range []string{"Prêt", "Aide", "Réglages", "Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
			if tt.Focused(n) {
				order = append(order, n)
			}
		}
	}
	want := []string{"Prêt", "Aide", "Réglages", "Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"}
	if len(order) != len(want) {
		t.Fatalf("tab order %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("tab order %v, want %v", order, want)
			break
		}
	}
}

func TestTitleBarPixelsBothThemes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		_, tt := newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{Dark: dark})
		if got := kittest.Pixel(tt, 500, 10); !kittest.Near(got, pal.Surface, 2) {
			t.Errorf("dark=%v bar fill %+v", dark, got)
		}
		if got := kittest.Pixel(tt, 500, 31.5); !kittest.Near(got, pal.Border, 4) {
			t.Errorf("dark=%v bottom border %+v, want %+v", dark, got, pal.Border)
		}
		if got := kittest.Pixel(tt, 500, 40); !kittest.Near(got, pal.Surface, 2) {
			t.Errorf("dark=%v below the bar %+v", dark, got)
		}
		cl, _ := tt.AccessByRole(ui.RoleButton, "Fermer la fenêtre")
		min, _ := tt.AccessByRole(ui.RoleButton, "Réduire la fenêtre")
		kittest.Hover(tt, cl.Bounds)
		if got := kittest.Pixel(tt, cl.Bounds.X+3, cl.Bounds.Y+3); !kittest.Near(got, pal.DangerSolid, 3) {
			t.Errorf("dark=%v close hover %+v, want %+v", dark, got, pal.DangerSolid)
		}
		kittest.Hover(tt, min.Bounds)
		if got := kittest.Pixel(tt, min.Bounds.X+3, min.Bounds.Y+3); !kittest.Near(got, pal.Hover, 3) {
			t.Errorf("dark=%v minimise hover %+v, want %+v", dark, got, pal.Hover)
		}
		// Keyboard focus: the 2 DIP accent outline inside the minimise control.
		_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{Dark: dark})
		for i := 0; i < 4; i++ {
			kittest.Tab(tt)
		}
		if !tt.Focused("Réduire la fenêtre") {
			t.Fatal("expected the minimise control to hold the focus")
		}
		min, _ = tt.AccessByRole(ui.RoleButton, "Réduire la fenêtre")
		if got := kittest.Pixel(tt, min.Bounds.X+min.Bounds.W/2, min.Bounds.Y+1); !kittest.Near(got, pal.Accent, 40) {
			t.Errorf("dark=%v focus outline %+v", dark, got)
		}
	}
}

func TestTitleBarInactiveWindowDimsAndNarrowWidths(t *testing.T) {
	_, tt := newBar(t, TitleBarProps{OS: Windows}, kittest.Options{W: 360, H: 100})
	active := ink(tt, ui.Rect{X: 0, Y: 0, W: 360, H: 31}, tokens.Light.Surface)
	h := &barHarness{props: TitleBarProps{OS: Windows, Label: "Barre"}}
	tt2 := kittest.New(t, h.view, kittest.Options{W: 360, H: 100})
	tt2.SetWindowActive(false)
	tt2.Frame()
	tt2.Frame()
	if a, b := active, ink(tt2, ui.Rect{X: 0, Y: 0, W: 360, H: 31}, tokens.Light.Surface); b >= a {
		t.Errorf("an inactive window dims the bar: %d -> %d ink", a, b)
	}
	// At the 320 minimum nothing overflows: the right edge is the close control.
	h, tt = newBar(t, TitleBarProps{OS: Windows}, kittest.Options{W: 320, H: 100})
	cl, _ := tt.AccessByRole(ui.RoleButton, "Fermer la fenêtre")
	if !approx(cl.Bounds.X+cl.Bounds.W, 320) {
		t.Errorf("at 320 the close control ends at %v", cl.Bounds.X+cl.Bounds.W)
	}
	if h.status.X+h.status.W > cl.Bounds.X {
		t.Errorf("the chip %+v must not run under the controls", h.status)
	}
}

func TestTitleBarWindowOptions(t *testing.T) {
	// The literal carries a Content, as the noweb guard requires of every WindowOptions literal.
	base := mygo.WindowOptions{Title: "x", Width: 960, Height: 640, MinWidth: 320, MinHeight: 480, Content: ui.View(func(c *ui.Context) {})}
	mac := TitleBarWindowOptions(Darwin, base)
	if mac.TitleBarStyle != mygo.TitleBarHiddenInset || mac.HideWindowButtons || mac.TrafficLightPosition == nil ||
		mac.TrafficLightPosition.X != tokens.TrafficLightX || mac.TrafficLightPosition.Y != tokens.TrafficLightY {
		t.Errorf("macOS options %+v", mac)
	}
	for _, os := range []OS{Windows, Linux} {
		o := TitleBarWindowOptions(os, base)
		if o.TitleBarStyle != mygo.TitleBarHidden || !o.HideWindowButtons || o.TrafficLightPosition != nil || o.Frameless {
			t.Errorf("%s options %+v", os, o)
		}
	}
	// Everything else is kept; the input is not modified.
	if mac.Title != "x" || mac.Width != 960 || mac.MinWidth != 320 || mac.MinHeight != 480 || mac.Content == nil {
		t.Errorf("other fields lost %+v", mac)
	}
	if base.TitleBarStyle != "" || base.HideWindowButtons {
		t.Error("the input options were modified")
	}
	// An OS switch undoes the other's settings.
	if o := TitleBarWindowOptions(Windows, mac); o.TrafficLightPosition != nil || !o.HideWindowButtons {
		t.Errorf("windows over mac %+v", o)
	}
	if o := TitleBarWindowOptions(Darwin, TitleBarWindowOptions(Linux, base)); o.HideWindowButtons || o.TrafficLightPosition == nil {
		t.Errorf("mac over linux %+v", o)
	}
	// The host default is one of the three.
	if o := TitleBarWindowOptions("", base); o.TitleBarStyle == "" {
		t.Errorf("host options %+v", o)
	}
}

func TestGuardTurnsPanicsIntoErrors(t *testing.T) {
	if err := guard(func() { panic("pas de fenêtre") }); err == nil || err.Error() != "pas de fenêtre" {
		t.Errorf("guard %v", err)
	}
	if err := guard(func() {}); err != nil {
		t.Errorf("guard %v", err)
	}
	var _ Chrome = NativeChrome(nil)
	var _ Chrome = (*fakeChrome)(nil)
}

func TestCurrentOS(t *testing.T) {
	switch CurrentOS() {
	case Darwin, Windows, Linux:
	default:
		t.Errorf("CurrentOS %q", CurrentOS())
	}
	if OS("").orCurrent() != CurrentOS() || Windows.orCurrent() != Windows {
		t.Error("orCurrent")
	}
}

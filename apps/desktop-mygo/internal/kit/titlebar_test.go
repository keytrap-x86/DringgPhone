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
	// chipText overrides the chip's text ("Prêt" by default).
	chipText string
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
			h.leading = ui.Box(c.Key("mark")).Size(16, 16).Background(env.P.BrandInk).Radius(tokens.Radius).AccessHidden(true).Bounds()
		}
		p.Wordmark = "DringgPhone"
		chipText := h.chipText
		if chipText == "" {
			chipText = "Prêt"
		}
		p.Status = func(fit *ChipFit) {
			chip := StatusChip(c, StatusChipProps{State: ChipOK, Text: chipText, Chevron: true, Fit: fit})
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
	// Tab order: the chip, then the actions; the window controls are NOT tab
	// stops (the native window buttons are not either) and a sixth Tab leaves the bar.
	_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{})
	var order []string
	names := []string{"Prêt", "Aide", "Réglages", "Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"}
	for i := 0; i < 6; i++ {
		kittest.Tab(tt)
		for _, n := range names {
			if tt.Focused(n) {
				order = append(order, n)
			}
		}
	}
	want := []string{"Prêt", "Aide", "Réglages"}
	if len(order) < len(want) {
		t.Fatalf("tab order %v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Errorf("tab order %v, want %v then nothing of the window controls", order, want)
			break
		}
	}
	for _, n := range order {
		if n == "Réduire la fenêtre" || n == "Agrandir la fenêtre" || n == "Fermer la fenêtre" {
			t.Errorf("%q is a tab stop: %v", n, order)
		}
	}
	// They stay named, enabled, focusable by assistive technology and pressable.
	for _, os := range []OS{Windows, Linux} {
		fc := &fakeChrome{}
		_, tt = newBar(t, TitleBarProps{OS: os, Chrome: fc}, kittest.Options{})
		for _, n := range []string{"Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
			a, ok := tt.AccessByRole(ui.RoleButton, n)
			if !ok || a.Disabled || !a.Focusable {
				t.Errorf("%s %q: %+v %v", os, n, a, ok)
			}
		}
		for _, n := range []string{"Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
			if err := tt.Click(n); err != nil {
				t.Fatal(err)
			}
		}
		if len(fc.calls) != 3 {
			t.Errorf("%s: window controls pressed: %v", os, fc.calls)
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
		wantBar := pal.Surface
		if dark {
			wantBar = pal.SurfaceRaised
		}
		if got := kittest.Pixel(tt, 500, 10); !kittest.Near(got, wantBar, 2) {
			t.Errorf("dark=%v bar fill %+v, want %+v", dark, got, wantBar)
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
		// Keyboard focus: the 2 DIP accent outline inside the action.
		_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}}, kittest.Options{Dark: dark})
		for i := 0; i < 2; i++ {
			kittest.Tab(tt)
		}
		if !tt.Focused("Aide") {
			t.Fatal("expected the help action to hold the focus")
		}
		aide, _ := tt.AccessByRole(ui.RoleButton, "Aide")
		if got := kittest.Pixel(tt, aide.Bounds.X+aide.Bounds.W/2, aide.Bounds.Y+1); !kittest.Near(got, pal.Focus, 40) {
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

// The order in which the bar gives way as it narrows, on the three layouts: the wordmark text
// goes first (whole, never a fragment; the mark stays), then the chip's text truncates (never to a
// fragment), then the chip collapses to its glyph; nothing overlaps, nothing leaves the window.
func TestTitleBarGivesWayInOrderAtNarrowWidths(t *testing.T) {
	ins := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
	widths := []int{320, 360, 400, 440, 480, 560, 680}
	const chipText = "Prêt . sonne ici"
	for _, os := range []OS{Windows, Linux, Darwin} {
		prevRank := -1
		for _, w := range widths {
			h2 := &barHarness{props: TitleBarProps{OS: os, Insets: &ins, Label: "Barre", Chrome: &fakeChrome{}}, chipText: chipText}
			tt := kittest.New(t, h2.view, kittest.Options{W: w, H: 60})
			kittest.Settle(tt)
			chip, ok := tt.AccessByRole(ui.RoleButton, chipText)
			if !ok {
				t.Fatalf("%s %d: the chip keeps its name", os, w)
			}
			wm, wordShown := tt.Find("DringgPhone")
			m := (StatusChipProps{Text: chipText, Chevron: true}).metrics(measureTextForTest(t, chipText, tokens.ChipText))
			rank := 0
			switch {
			case chip.Bounds.W <= tokens.ChipCollapsed+0.5:
				rank = 0
			case chip.Bounds.W < m.natural-0.5:
				rank = 1
			case !wordShown:
				rank = 2
			default:
				rank = 3
			}
			t.Logf("%-7s %3d: wordmark=%-5v chip %5.1f wide (full %.1f, floor %.1f) rank %d", os, w, wordShown, chip.Bounds.W, m.natural, m.floor, rank)
			if wordShown && rank < 3 {
				t.Errorf("%s %d: the wordmark shows while the chip is cut (rank %d)", os, w, rank)
			}
			if rank == 1 && chip.Bounds.W < m.floor-0.5 {
				t.Errorf("%s %d: a truncated chip %v wide shows a fragment (floor %v)", os, w, chip.Bounds.W, m.floor)
			}
			if rank < prevRank {
				t.Errorf("%s %d: rank %d after %d at a narrower width: the order is not monotonic", os, w, rank, prevRank)
			}
			prevRank = rank
			if wordShown {
				// Whole word: the text's box is its natural width.
				want, _ := textWidth(t, "DringgPhone", tokens.TitleBarWordmark)
				if !approx(wm.W, want) {
					t.Errorf("%s %d: the wordmark is %v wide, want %v whole", os, w, wm.W, want)
				}
			}
			// The mark always stays.
			if h2.leading.W != 16 {
				t.Errorf("%s %d: the mark %+v", os, w, h2.leading)
			}
			// No overlap, nothing outside the window.
			type item struct {
				name string
				r    ui.Rect
			}
			items := []item{{"mark", h2.leading}, {"chip", chip.Bounds}}
			if wordShown {
				items = append(items, item{"wordmark", wm})
			}
			for _, n := range []string{"Aide", "Réglages", "Réduire la fenêtre", "Agrandir la fenêtre", "Fermer la fenêtre"} {
				if a, ok := tt.AccessByRole(ui.RoleButton, n); ok {
					items = append(items, item{n, a.Bounds})
				}
			}
			for i, a := range items {
				if a.r.X < -0.5 || a.r.X+a.r.W > float32(w)+0.5 {
					t.Errorf("%s %d: %s %+v leaves the window", os, w, a.name, a.r)
				}
				for _, b := range items[i+1:] {
					if a.r.X < b.r.X+b.r.W-0.5 && b.r.X < a.r.X+a.r.W-0.5 {
						t.Errorf("%s %d: %s %+v overlaps %s %+v", os, w, a.name, a.r, b.name, b.r)
					}
				}
			}
			// The chip is reachable and its name complete whatever it shows.
			if chip.Name != chipText {
				t.Errorf("%s %d: chip name %q", os, w, chip.Name)
			}
		}
		if prevRank != 3 {
			t.Errorf("%s: at 680 everything shows (rank %d)", os, prevRank)
		}
	}
	// The narrowest Windows bar is the glyph chip with the mark only.
	h := &barHarness{props: TitleBarProps{OS: Windows, Label: "Barre"}, chipText: chipText}
	tt := kittest.New(t, h.view, kittest.Options{W: 320, H: 60})
	kittest.Settle(tt)
	if _, shown := tt.Find("DringgPhone"); shown {
		t.Error("Windows at 320: no wordmark")
	}
	if h.status.W != tokens.ChipCollapsed {
		t.Errorf("Windows at 320: chip %v wide, want the %v glyph square", h.status.W, tokens.ChipCollapsed)
	}
}

func measureTextForTest(t *testing.T, s string, st tokens.TextStyle) float32 {
	w, _ := textWidth(t, s, st)
	return w
}

// A bar narrower than its window (beside a rail, in a split) plans for the room it really has,
// without the caller passing a width; Width stays an override.
func TestTitleBarPlansForItsOwnWidthBesideARail(t *testing.T) {
	besideARail := func(width float32) (*barHarness, *ui.Tester) {
		h := &barHarness{props: TitleBarProps{OS: Windows, Label: "Barre", Width: width}, chipText: "Prêt . sonne ici"}
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Row(c).Fill().Background(env.P.Surface).Children(func() {
				ui.Box(c.Key("rail")).Width(680).Shrink(0).Background(env.P.SurfaceMuted)
				ui.Column(c.Key("main")).Grow(1).MinWidth(0).Children(func() { h.view(c) })
			})
		}, kittest.Options{W: 1040, H: 60})
		kittest.Settle(tt)
		return h, tt
	}
	// A 1040 window, the bar 360 wide: no wordmark and a cut chip, as in a 360 window.
	h, tt := besideARail(0)
	if _, shown := tt.Find("DringgPhone"); shown {
		t.Error("a 360 wide bar in a wide window drops the wordmark")
	}
	if h.status.W >= 135 {
		t.Errorf("the chip is %v wide in a 360 wide bar: it should be cut or collapsed", h.status.W)
	}
	if h.status.X+h.status.W > 1040 {
		t.Errorf("the chip %+v leaves the window", h.status)
	}
	// The override takes precedence over the measured width.
	h2, tt2 := besideARail(1000)
	if _, shown := tt2.Find("DringgPhone"); !shown {
		t.Errorf("Width 1000 plans for a wide bar (chip %+v)", h2.status)
	}
}

// The window state is read from the Chrome in every frame.
func TestTitleBarReadsTheChromeEachFrame(t *testing.T) {
	fc := &fakeChrome{}
	_, tt := newBar(t, TitleBarProps{OS: Windows, Chrome: fc}, kittest.Options{})
	if _, ok := tt.Access("Agrandir la fenêtre"); !ok {
		t.Fatal("restored: the control maximises")
	}
	fc.max = true // a double click on the drag area, Win+Up or a snap
	tt.Frame()
	kittest.Settle(tt)
	if _, ok := tt.Access("Restaurer la fenêtre"); !ok {
		t.Error("maximised by the system: the control turns into restore")
	}
	if _, ok := tt.Access("Agrandir la fenêtre"); ok {
		t.Error("the maximise name goes")
	}
	fc.max = false
	tt.Frame()
	kittest.Settle(tt)
	if _, ok := tt.Access("Agrandir la fenêtre"); !ok {
		t.Error("restored again")
	}
	// Full screen on macOS drops the traffic light room without the caller passing FullScreen.
	ins := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
	fc2 := &fakeChrome{}
	h, tt := newBar(t, TitleBarProps{OS: Darwin, Insets: &ins, Chrome: fc2}, kittest.Options{})
	if !approx(h.leading.X, 82) {
		t.Fatalf("windowed: brand at %v", h.leading.X)
	}
	fc2.full = true
	tt.Frame()
	kittest.Settle(tt)
	if !approx(h.leading.X, 12) {
		t.Errorf("full screen from the Chrome: brand at %v, want 12", h.leading.X)
	}
	// The props stay overrides.
	_, tt = newBar(t, TitleBarProps{OS: Windows, Chrome: &fakeChrome{}, Maximized: true}, kittest.Options{})
	if _, ok := tt.Access("Restaurer la fenêtre"); !ok {
		t.Error("Maximized forces the restore control")
	}
}

func TestTitleBarVersionSubtleAndDropsBeforeWordmark(t *testing.T) {
	ins := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
	const chipText = "Prêt . sonne ici"
	for _, os := range []OS{Windows, Linux, Darwin} {
		// Wide enough: wordmark and version both show without overlapping the chip.
		hWide := &barHarness{props: TitleBarProps{OS: os, Insets: &ins, Label: "Barre", Chrome: &fakeChrome{}, Version: "v0.8.0"}, chipText: chipText}
		ttWide := kittest.New(t, hWide.view, kittest.Options{W: 680, H: 60})
		kittest.Settle(ttWide)
		wm, okW := ttWide.Find("DringgPhone")
		ver, okV := ttWide.Find("v0.8.0")
		if !okW || !okV {
			t.Fatalf("%s 680: want wordmark (%v) and version (%v) shown", os, okW, okV)
		}
		if ver.X < wm.X+wm.W-0.5 {
			t.Errorf("%s 680: version %+v overlaps wordmark %+v", os, ver, wm)
		}
		if ver.X+ver.W > hWide.status.X+0.5 {
			t.Errorf("%s 680: version %+v overlaps chip %+v", os, ver, hWide.status)
		}
		// Narrowest: version is dropped before/with wordmark and never overflows.
		hNarrow := &barHarness{props: TitleBarProps{OS: os, Insets: &ins, Label: "Barre", Chrome: &fakeChrome{}, Version: "v0.8.0"}, chipText: chipText}
		ttNarrow := kittest.New(t, hNarrow.view, kittest.Options{W: 320, H: 60})
		kittest.Settle(ttNarrow)
		if _, shown := ttNarrow.Find("v0.8.0"); shown {
			t.Errorf("%s 320: version must drop at narrow width", os)
		}
	}
	// Pure planner check: version drops first while wordmark still fits.
	if pl := planTitleBar(200, 16, 80, 40, 100, true); !pl.showWordmark || pl.showVersion {
		t.Errorf("want wordmark without version when only wordmark+chip fit, got %+v", pl)
	}
	if pl := planTitleBar(240, 16, 80, 40, 100, true); !pl.showWordmark || !pl.showVersion {
		t.Errorf("want wordmark and version when both fit with chip, got %+v", pl)
	}
}

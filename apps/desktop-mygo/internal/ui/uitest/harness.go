package uitest

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/calls"
	"dringgphone/desktop/internal/ui/dial"
	"dringgphone/desktop/internal/ui/shell"
)

// Options configures a harness.
type Options struct {
	// Lang is "en" or "fr" (default "en").
	Lang string
	// W and H are the window size in DIPs (default 480 x 800).
	W, H int
	Dark bool
	// OS is the chrome (default macOS).
	OS           kit.OS
	ReduceMotion bool
	// HighContrast draws with the high-contrast palettes (the system setting).
	HighContrast bool
	// TextScale sets the OS text scaling factor (e.g. 1.2, 1.5); 0 defaults to 1.
	TextScale float32
}

// Harness is the main window of the screens over the fake core, rendered headlessly.
type Harness struct {
	T    testing.TB
	Fake *Fake
	Win  *shell.Window
	TT   *ui.Tester
	// Dial is the Dial destination the harness registered.
	Dial *dial.Dest
	// Calls is the Calls destination the harness registered.
	Calls *calls.Dest
	// M is what only a mounted window (NewMounted) has: the five destinations, the full core and the theme manager. Nil otherwise.
	M *Mounted
}

// New builds the main window with the Dial and Calls destinations over a fresh fake core. The
// fake's state is set up by the caller (accounts, calls) BEFORE or after; call Step to draw.
func New(t testing.TB, o Options) *Harness {
	t.Helper()
	if o.Lang == "" {
		o.Lang = "en"
	}
	if o.W == 0 {
		o.W = 480
	}
	if o.H == 0 {
		o.H = 800
	}
	if o.OS == "" {
		o.OS = kit.Darwin
	}
	f := NewFake(t, o.Lang)
	h := &Harness{T: t, Fake: f}
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	h.Win = shell.New(shell.Deps{Core: f, Themes: themes, OS: o.OS})
	h.Dial = dial.New(h.Win, shell.NewCoreSuggestions(h.Win))
	h.Calls = calls.New(h.Win)
	h.Win.Register(h.Dial, h.Calls)
	h.Win.Bind(f.Window())
	h.TT = kittest.New(t, h.Win.View, kittest.Options{W: o.W, H: o.H, Dark: o.Dark, ReduceMotion: o.ReduceMotion, HighContrast: o.HighContrast, TextScale: o.TextScale, Locale: o.Lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Step()
	return h
}

// Step lets the UI goroutine's queue run and draws the frames: a posted update and the redraw it asks for.
func (h *Harness) Step() {
	h.T.Helper()
	h.Fake.OnUI("a frame", func() {
		for i := 0; i < 3; i++ {
			h.Fake.PumpUI()
			h.TT.Frame()
		}
	})
}

// Lanes runs what the UI submitted to the two lanes, then lets the results come back and draws them.
func (h *Harness) Lanes() {
	h.T.Helper()
	h.Fake.RunLanes()
	h.Step()
	h.Fake.RunLanes()
	h.Step()
}

// PhoneItem is the label of the phone item of the navigation: the dialler, and the calls while there is one.
func (h *Harness) PhoneItem() string { return uistr.T(h.Fake.Localizer(), uistr.NavPhone) }

// CallAppears sends the event the engine sends for the call it accepted last (the fake engine logs a placement without reporting
// the call): the call enters the state as an outgoing call being dialled, which is when the window can show Calls.
func (h *Harness) CallAppears() {
	h.T.Helper()
	var n int
	var account, dest string
	for _, c := range h.Fake.EngineCalls() {
		if rest, ok := strings.CutPrefix(c, "makeCall:"); ok {
			n++
			account, dest, _ = strings.Cut(rest, ":")
		}
	}
	a, err := strconv.Atoi(account)
	if n == 0 || err != nil {
		h.T.Fatalf("no placed call to report: %v", h.Fake.EngineCalls())
	}
	h.Fake.Outgoing(domain.CallID(9+n), domain.AccountID(a), dest, domain.CallDialing) // the fake engine's call ids start at 10
	h.Settle()
}

// Settle runs the lanes and the UI to quiet, and lets the animations finish.
func (h *Harness) Settle() {
	h.T.Helper()
	h.Fake.Settle()
	h.TT.Frame()
	kittest.Settle(h.TT)
	h.Fake.Settle()
	h.TT.Frame()
}

// noEngine runs an input as UI-goroutine work (Fake.OnUI): it fails the test when the input reached the engine, changed the
// store, or ran a lane job. Every view and every handler runs on the UI goroutine, which must never block on the core.
func (h *Harness) noEngine(what string, f func()) {
	h.T.Helper()
	h.Fake.OnUI(what, f)
}

// Click presses the control with this accessible name or text, then lets the UI settle.
func (h *Harness) Click(name string) {
	h.T.Helper()
	h.noEngine("click "+name, func() {
		if err := h.TT.Click(name); err != nil {
			h.T.Fatalf("click %q: %v", name, err)
		}
		h.Step()
	})
}

// Type types text into the focused text input.
func (h *Harness) Type(text string) {
	h.T.Helper()
	h.noEngine("typing "+text, func() { h.TT.Type(text); h.Step() })
}

// Key presses a key with modifiers.
func (h *Harness) Key(mods ui.Modifiers, k ui.Key) {
	h.T.Helper()
	h.noEngine("a key", func() { h.TT.Key(mods, k); h.Step() })
}

// Elapse advances the toolkit's clock (debounces, motion) and draws.
func (h *Harness) Elapse(ms int) {
	h.T.Helper()
	h.noEngine("a frame", func() { h.TT.Advance(time.Duration(ms) * time.Millisecond); h.Step() })
}

// Has reports whether a text or an accessible name is on screen.
func (h *Harness) Has(text string) bool { return h.TT.HasText(text) }

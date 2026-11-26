package uitest

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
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
	h.Win = shell.New(shell.Deps{Core: f, Themes: themes, OS: o.OS, Now: func() domain.Timestamp { return f.Now() }})
	h.Dial = dial.New(h.Win, shell.NewCoreSuggestions(h.Win))
	h.Calls = calls.New(h.Win)
	h.Win.Register(h.Dial, h.Calls)
	h.Win.Bind(f.Window())
	h.TT = kittest.New(t, h.Win.View, kittest.Options{W: o.W, H: o.H, Dark: o.Dark, ReduceMotion: o.ReduceMotion, Locale: o.Lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Step()
	return h
}

// Step lets the UI goroutine's queue run and draws the frames: a posted update and the redraw it asks for.
func (h *Harness) Step() {
	h.T.Helper()
	for i := 0; i < 3; i++ {
		h.Fake.PumpUI()
		h.TT.Frame()
	}
}

// Lanes runs what the UI submitted to the two lanes, then lets the results come back and draws them.
func (h *Harness) Lanes() {
	h.T.Helper()
	h.Fake.RunLanes()
	h.Step()
	h.Fake.RunLanes()
	h.Step()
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

// noEngine runs an input and fails the test when it reached the engine: every view and every handler runs on the UI goroutine,
// which must never block on the core; an engine call that is not the work of a lane job is exactly that. The engine's log moves
// only when RunLanes (Lanes, Settle) runs what the UI submitted.
func (h *Harness) noEngine(what string, f func()) {
	h.T.Helper()
	before := len(h.Fake.EngineCalls())
	f()
	if after := h.Fake.EngineCalls(); len(after) != before {
		h.T.Fatalf("%s reached the engine on the UI goroutine: %v", what, after[before:])
	}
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

package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

// The keypad of the compact Dial pane is shown when it fits the room the pane really has (measured), and hidden behind a button only
// when it does not; the choice of what the keys do (tones or a new call) stays reachable during a call; nothing is cut by the Call
// button's footer, and the choice does not flip between frames.

type padState struct {
	keys    bool // the keypad is drawn
	toggle  bool // the footer's button that shows or hides the keys is drawn
	pressed bool // ... and is on (the keys were asked for)
	mode    bool // the "What do the keys do?" switch is drawn
	call    ui.Rect
	keysR   ui.Rect // the keys of the first row to the last: the "5" key and the "0" key
	toggleR ui.Rect
	modeR   ui.Rect
}

func (w *win) padState() (s padState) {
	loc := w.loc
	if a, ok := w.TT.AccessByRole(ui.RoleToggleButton, loc.T(i18n.DialPad)); ok && a.Bounds.W > 0 {
		s.toggle, s.toggleR, s.pressed = true, a.Bounds, a.Checked
	}
	for _, a := range w.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.W > 0 && (strings.HasPrefix(a.Name, "5") || a.Name == "0") {
			if !s.keys {
				s.keys, s.keysR = true, a.Bounds
			} else if a.Name == "0" {
				s.keysR.H = a.Bounds.Y + a.Bounds.H - s.keysR.Y
			}
		}
	}
	if a, ok := w.TT.Access(loc.T(i18n.PadKeysDo)); ok && a.Bounds.W > 0 {
		s.mode, s.modeR = true, a.Bounds
	}
	if a, ok := w.TT.AccessByRole(ui.RoleButton, loc.T(i18n.Call)); ok {
		s.call = a.Bounds
	}
	return s
}

func (w *win) twoBands() {
	a, _ := w.Fake.AddAccount("Branch", "bob", "sip.example.net")
	w.Fake.RegistrationFailed(a, 403, "Forbidden")
	w.Win.ShowError(errors.New("something failed"))
	w.Settle()
}

func TestDialPadFollowsTheMeasuredRoom(t *testing.T) {
	cases := []struct {
		name       string
		w, h       int
		bands      int
		live       bool
		wantKeys   func(s padState) bool // nil: either, the invariants only
		wantReveal bool
	}{
		{name: "320x480-two-bands", w: 320, h: 480, bands: 2},
		{name: "320x480-no-band", w: 320, h: 480, bands: 0},
		{name: "360x640-one-band-live-call", w: 360, h: 640, bands: 1, live: true},
		{name: "360x640-no-band-no-call", w: 360, h: 640, bands: 0},
		{name: "360x800-live-call", w: 360, h: 800, bands: 0, live: true},
		{name: "760x600", w: 760, h: 600, bands: 0},
		{name: "760x600-live-call", w: 760, h: 600, bands: 0, live: true},
	}
	for _, c := range cases {
		for _, lang := range []string{"en", "fr"} {
			t.Run(c.name+"-"+lang, func(t *testing.T) {
				w := newWin(t, uitest.Options{W: c.w, H: c.h, Lang: lang})
				a := w.office()
				if c.bands == 2 {
					w.twoBands()
				} else if c.bands == 1 {
					w.Win.ShowError(errors.New("something failed"))
				}
				if c.live {
					w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
				}
				w.Settle()
				w.Win.FocusDial()
				w.Settle()
				// the pane is measured by its first frames (the keys are drawn once to be measured, then give way if they do not fit):
				// from then on it is the same in every frame, and it changes at most once on the way
				changes, last := 0, w.padState()
				for i := 0; i < 12; i++ {
					w.Step()
					if now := w.padState(); now.keys != last.keys || now.toggle != last.toggle {
						changes++
						last = now
					}
				}
				if changes > 1 {
					t.Errorf("the keypad changed %d times while settling", changes)
				}
				s := w.padState()
				kittest.Snapshot(t, w.TT, fmt.Sprintf("dial-pad-%s-%s", c.name, lang))
				// the keys are drawn, or the toggle that shows them is: never neither
				if !s.keys && !s.toggle {
					t.Fatalf("neither the keypad nor the toggle that shows it: %v", w.TT.Texts())
				}
				// the choice of what the keys do is reachable whenever a call is on the speaker, hidden pad or not
				if c.live != s.mode {
					t.Errorf("a call is live=%v and the switch of what the keys do is drawn=%v", c.live, s.mode)
				}
				// the footer holds the toggle with Call: inside the window, beside it, never over it
				if s.toggle {
					r := s.toggleR
					if r.X < 0 || r.X+r.W > float32(c.w) || r.Y+r.H > float32(c.h) || r.X+r.W > s.call.X+0.5 {
						t.Errorf("the toggle %v is outside the window or over Call %v", r, s.call)
					}
				}
				// keys that are drawn without having been asked for fit the room above the footer: nothing is cut
				if s.keys && !s.pressed && s.keysR.Y+s.keysR.H > s.call.Y+0.5 {
					t.Errorf("the keypad %v is cut by the Call footer (top %v)", s.keysR, s.call.Y)
				}
				if s.mode && s.modeR.Y+s.modeR.H > s.call.Y+0.5 && !s.toggle {
					t.Errorf("the switch %v is cut by the footer (top %v)", s.modeR, s.call.Y)
				}
				// asking for the keys when they were hidden shows them, and the toggle is on; the same press hides them again
				if s.toggle && !s.keys {
					w.clickAt(w.loc.T(i18n.DialPad))
					w.Settle()
					if r := w.padState(); !r.keys || !r.pressed {
						t.Errorf("the toggle did not show the keypad: %+v", r)
					}
					w.clickAt(w.loc.T(i18n.DialPad))
					w.Settle()
					if r := w.padState(); r.keys || r.pressed {
						t.Errorf("the toggle did not hide the keypad again: %+v", r)
					}
				}
				// no flip: several frames later it is the same
				first := w.padState()
				for i := 0; i < 12; i++ {
					w.Elapse(100)
				}
				if again := w.padState(); again.keys != first.keys || again.toggle != first.toggle || again.mode != first.mode {
					t.Errorf("the keypad flipped between frames: %+v -> %+v", first, again)
				}
			})
		}
	}
}

// The decision follows the window: a taller window shows the pad that a shorter one hid, a shorter one hides it again, never both at once.
func TestDialPadFollowsTheWindowHeight(t *testing.T) {
	w := newWin(t, uitest.Options{W: 360, H: 800})
	a := w.office()
	w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	w.Settle()
	w.Win.FocusDial()
	w.Settle()
	if s := w.padState(); !s.keys || !s.mode || s.toggle {
		t.Fatalf("a tall pane with a call must show the switch and the keys: %+v", s)
	}
	w.TT.SetSize(360, 420)
	w.Settle()
	short := w.padState()
	if short.keys || !short.toggle || !short.mode {
		t.Fatalf("a short pane: keys %v, toggle %v, switch %v", short.keys, short.toggle, short.mode)
	}
	w.TT.SetSize(360, 800)
	w.Settle()
	if s := w.padState(); !s.keys || s.toggle {
		t.Fatalf("back to a tall pane the keypad must be shown again, with no toggle: %+v", s)
	}
}

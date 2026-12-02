package calls_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

var audioDevices = []domain.AudioDevice{
	{ID: 0, Name: "Built-in Mic", Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true},
	{ID: 1, Name: "USB Mic", Driver: "CoreAudio", InputChannels: 1},
	{ID: 2, Name: "Built-in Speakers", Driver: "CoreAudio", OutputChannels: 2, IsDefaultOutput: true},
	{ID: 3, Name: "Headset", Driver: "CoreAudio", InputChannels: 1, OutputChannels: 2},
}

// callWithAudio is the whole window over the full core with one live call (Alice) on the Calls destination and the audio devices known.
func callWithAudio(t *testing.T, lang string, w, hgt int) (*uitest.Harness, domain.AccountID) {
	t.Helper()
	h := uitest.NewMounted(t, uitest.Options{Lang: lang, W: w, H: hgt})
	a := uitest.Office(h)
	h.Fake.Rig.Engine.SetDevices(audioDevices)
	h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	return h, a
}

// visibleButton fails unless a button with this name is wholly inside the window (and above the bottom bar of the compact layout).
func visibleButton(t *testing.T, h *uitest.Harness, w, hgt int, name string) {
	t.Helper()
	floor := float32(hgt)
	if w < int(tokens.BreakpointMedium) {
		floor -= tokens.NavBottomHeight
	}
	n := 0
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			n++
			b := a.Bounds
			if b.Y < 0 || b.Y+b.H > floor+0.5 || b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
				t.Errorf("%dx%d: %q is not visible without scrolling: %+v (floor %.0f)", w, hgt, name, b, floor)
			}
		}
	}
	if n == 0 {
		t.Errorf("%dx%d: no button %q", w, hgt, name)
	}
}

// pressControl clicks the enabled focusable control with this exact name (a picker is found by its accessible name; its label is text).
func pressControl(t *testing.T, h *uitest.Harness, name string) {
	t.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Name == name && a.Focusable && !a.Disabled && a.Bounds.W > 0 {
			before := len(h.Fake.EngineCalls())
			h.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
			h.Step()
			if len(h.Fake.EngineCalls()) != before {
				t.Fatalf("a click reached the engine on the UI goroutine: %v", h.Fake.EngineCalls()[before:])
			}
			return
		}
	}
	t.Fatalf("no enabled control %q in %v", name, h.TT.Texts())
}

func selectNamed(t *testing.T, h *uitest.Harness, name string) ui.AccessInfo {
	t.Helper()
	for _, a := range h.TT.AccessAll() {
		if a.Name == name && a.Role != ui.RoleText && a.Role != ui.RoleButton && a.Bounds.W > 0 {
			return a
		}
	}
	t.Fatalf("no control %q in %v", name, h.TT.Texts())
	return ui.AccessInfo{}
}

// During a call the microphone and the speaker are chosen on the call surface itself: a button shows the two pickers (the Settings ones, over
// the same model), a choice reaches the engine at once and is saved as the preference, a device that appears while the pickers are shown is
// offered when the core reports the change (Snapshot.AudioReloads, no poll here), the pickers are put away with the call, and nothing of
// it is asked on the UI goroutine. French and English.
// Parity rows: UI-273.
func TestInCallAudioPickers(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, _ := callWithAudio(t, lang, 1040, 800)
			loc := h.Fake.Localizer()
			toggle := loc.T(i18n.CallAudioDevices)
			mic, spk := loc.T(i18n.Microphone), loc.T(i18n.Speaker)
			if !h.Has(toggle) {
				t.Fatalf("no %q button on a live call: %v", toggle, h.TT.Texts())
			}
			if _, ok := h.TT.Access(mic); ok {
				t.Fatal("the pickers are shown before the button is pressed")
			}
			h.Click(toggle)
			h.Lanes()
			h.Settle()
			if a, ok := h.TT.AccessByRole(ui.RoleToggleButton, toggle); !ok || !a.Checked {
				t.Fatalf("the button does not say the pickers are shown: %+v %v", a, ok)
			}
			for _, want := range []string{mic, spk, loc.Tr(i18n.SystemDefaultNamed, i18n.A("name", "Built-in Mic")), loc.Tr(i18n.SystemDefaultNamed, i18n.A("name", "Built-in Speakers"))} {
				if !h.Has(want) {
					t.Fatalf("%q missing: %v", want, h.TT.Texts())
				}
			}
			// choose the microphone: the engine gets it (on the lane, not here), the preference is saved
			before := len(h.Fake.EngineCalls())
			pressControl(t, h, mic)
			h.Click("USB Mic")
			if len(h.Fake.EngineCalls()) != before {
				t.Fatal("the engine was reached on the UI goroutine")
			}
			h.Lanes()
			h.Settle()
			if got := h.Fake.Rig.Engine.DBCalls(); !slices.Contains(got, "setAudioDevices:1:default") {
				t.Fatalf("engine calls %v", got)
			}
			if h.M.Core.Audio.Preference().Input != domain.Some(present.NewAudioDeviceKey("USB Mic", "CoreAudio")) {
				t.Fatalf("preference %+v", h.M.Core.Audio.Preference())
			}
			if v := selectNamed(t, h, mic).Value; v != "USB Mic" {
				t.Fatalf("the picker shows %q", v)
			}
			// the speaker
			pressControl(t, h, spk)
			h.Click("Headset")
			h.Lanes()
			h.Settle()
			if got := h.Fake.Rig.Engine.DBCalls(); !slices.Contains(got, "setAudioDevices:1:3") {
				t.Fatalf("engine calls %v", got)
			}
			// a device that comes while the pickers are shown: not read until the core reports the change, then offered
			more := append(slices.Clone(audioDevices), domain.AudioDevice{ID: 4, Name: "Conference Puck", Driver: "CoreAudio", InputChannels: 1, OutputChannels: 2})
			h.Fake.Rig.Engine.SetDevices(more)
			h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
			h.Settle()
			pressControl(t, h, mic)
			if h.Has("Conference Puck") {
				t.Fatal("a change the core did not report was read (the call surface polls)")
			}
			h.Key(0, ui.KeyEscape)
			h.Fake.BumpAudioReloads()
			h.Lanes()
			h.Settle()
			pressControl(t, h, mic)
			if !h.Has("Conference Puck") {
				t.Fatalf("the new device is not offered: %v", h.TT.Texts())
			}
			h.Key(0, ui.KeyEscape)
			kittest.AssertAllNamed(t, h.TT)
			// pressing the button again puts the pickers away
			h.Click(toggle)
			if _, ok := h.TT.Access(mic); ok {
				t.Fatal("the pickers stay after the button is pressed again")
			}
		})
	}
}

// There is nothing to choose on without a call: no button, and the pickers go with the last call.
// Parity rows: UI-273.
func TestInCallAudioIsOfferedOnlyWithALiveCall(t *testing.T) {
	h, a := callWithAudio(t, "en", 1040, 800)
	loc := h.Fake.Localizer()
	toggle := loc.T(i18n.CallAudioDevices)
	h.Click(toggle)
	h.Lanes()
	h.Settle()
	if !h.Has(loc.T(i18n.Microphone)) {
		t.Fatal("no pickers")
	}
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
	h.Fake.Advance(30)
	h.Settle()
	if h.Has(toggle) || h.Has(loc.T(i18n.Microphone)) {
		t.Fatalf("the audio devices stay without a call: %v", h.TT.Texts())
	}
	// the next call starts with the pickers put away
	// (the calls screen gave way to the dialler when its last call was dismissed)
	if h.Win.Current() != shell.DestDial {
		t.Fatalf("the calls screen stays with no call: %v", h.Win.Current())
	}
	h.Fake.Connect(21, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if !h.Has(toggle) || h.Has(loc.T(i18n.Microphone)) {
		t.Fatalf("a new call: %v", h.TT.Texts())
	}
}

// Closing to the tray can drop an audio read's completion. Reopening starts a new generation, whether the old job completed while
// hidden or completes after the new window is bound. Its controls must load again and accept selections.
// Parity rows: UI-273.
func TestInCallAudioReloadsAfterWindowReopens(t *testing.T) {
	for _, finishHidden := range []bool{false, true} {
		t.Run(fmt.Sprint("old-job-finishes-hidden-", finishHidden), func(t *testing.T) {
			h, _ := callWithAudio(t, "en", 1040, 800)
			loc := h.Fake.Localizer()
			h.Click(loc.T(i18n.CallAudioDevices)) // leave its first read pending
			h.Win.Unbind()
			h.Fake.PumpUI() // the actual shell.Hider lifecycle runs
			if finishHidden {
				h.Fake.RunLanes() // w.Post drops the old completion while unbound
			}
			h.Win.Bind(h.Fake.Window())
			h.Step()
			h.Click(loc.T(i18n.CallAudioDevices))
			h.Lanes() // can deliver the previous window's callback after the new bind
			h.Settle()
			if !h.Has(loc.T(i18n.Microphone)) || !h.Has(loc.T(i18n.Speaker)) {
				t.Fatalf("audio never finished loading after reopen: %v", h.TT.Texts())
			}
			pressControl(t, h, loc.T(i18n.Microphone))
			h.Click("USB Mic")
			h.Lanes()
			h.Settle()
			if got := selectNamed(t, h, loc.T(i18n.Microphone)).Value; got != "USB Mic" {
				t.Fatalf("fresh controls did not accept the choice: %q", got)
			}
		})
	}
}

// A call that rings shuts an open list (a popup would swallow the first press on Answer or Decline), as the Settings pickers do.
// Parity rows: UI-273.
func TestInCallAudioListClosesWhenACallRings(t *testing.T) {
	h, a := callWithAudio(t, "en", 1040, 800)
	loc := h.Fake.Localizer()
	h.Click(loc.T(i18n.CallAudioDevices))
	h.Lanes()
	h.Settle()
	pressControl(t, h, loc.T(i18n.Microphone))
	if !h.Has("USB Mic") {
		t.Fatalf("the list did not open: %v", h.TT.Texts())
	}
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	if h.Has("USB Mic") {
		t.Fatal("the list stayed open over a ringing call")
	}
	answer, _ := names(loc, "Bob Durand")
	h.Click(answer)
	if got := h.Fake.Asked(); !slices.Contains(got, "answer 21") {
		t.Fatalf("the first press on Answer was lost: %v", got)
	}
}

// Hang up stays in view, without scrolling, at every size with the pickers shown (the call card in a tall pane, the compact surface with its
// pinned bar in a short one), in both languages; the pickers are reachable (the body scrolls) and the pickers' names are all accessible.
// Parity rows: UI-273.
func TestInCallAudioKeepsHangUpVisible(t *testing.T) {
	sizes := [][2]int{{320, 480}, {360, 640}, {760, 800}, {1040, 800}}
	for _, lang := range []string{"en", "fr"} {
		for _, sz := range sizes {
			t.Run(fmt.Sprintf("%s-%dx%d", lang, sz[0], sz[1]), func(t *testing.T) {
				h, _ := callWithAudio(t, lang, sz[0], sz[1])
				loc := h.Fake.Localizer()
				hang := loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin"))
				visibleButton(t, h, sz[0], sz[1], hang)
				h.Click(loc.T(i18n.CallAudioDevices))
				h.Lanes()
				h.Settle()
				visibleButton(t, h, sz[0], sz[1], hang)
				if !h.Has(loc.T(i18n.Microphone)) || !h.Has(loc.T(i18n.Speaker)) {
					t.Fatalf("pickers missing: %v", h.TT.Texts())
				}
				kittest.AssertAllNamed(t, h.TT)
			})
		}
	}
}

// Tones, mute, hold and inline devices share the Calls surface. Holding closes the keypad and removes Mute in both the full card
// and the compact pinned bar, while the device choices remain available.
// Parity rows: UI-273.
func TestInCallControlsAndAudioAfterHold(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, size := range [][2]int{{360, 640}, {1040, 800}} {
			t.Run(fmt.Sprintf("%s-%d", lang, size[0]), func(t *testing.T) {
				h, _ := callWithAudio(t, lang, size[0], size[1])
				loc := h.Fake.Localizer()
				h.Click(loc.T(i18n.Mute))
				h.Lanes()
				if engine(h, "mute") != 1 {
					t.Fatalf("Mute did not reach the engine: %v", h.Fake.EngineCalls())
				}
				h.Click(uistr.T(loc, uistr.DTMFHeading, i18n.A("name", "Alice Martin")))
				h.Click("5")
				h.Key(0, ui.Key9)
				h.Lanes()
				if engine(h, "dtmf") != 2 {
					t.Fatalf("pointer and typed tones: %v", h.Fake.EngineCalls())
				}
				h.Click(loc.T(i18n.CallAudioDevices))
				h.Lanes()
				h.Settle()
				if !h.Has(loc.T(i18n.Microphone)) || !h.Has(loc.T(i18n.Speaker)) {
					t.Fatal("the keypad hides inline audio choices")
				}
				h.Click(loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")))
				h.Lanes()
				h.Fake.Media(20, domain.MediaLocalHold)
				h.Settle()
				h.Calls.Cycle(1) // keep the held call expanded, exercising the compact bar as well as the full card
				h.Settle()
				for _, a := range h.TT.AccessAll() {
					if a.Name == loc.T(i18n.Mute) && (a.Role == ui.RoleButton || a.Role == ui.RoleToggleButton) {
						t.Fatal("Mute stays available after hold")
					}
				}
				if h.Has("5") || !h.Has(loc.T(i18n.CallAudioDevices)) || !h.Has(loc.T(i18n.Microphone)) {
					t.Fatalf("after hold the keypad must close and audio choices remain: %v", h.TT.Texts())
				}
				h.Key(0, ui.Key9)
				h.Lanes()
				if engine(h, "dtmf") != 2 {
					t.Fatal("held call still accepted typed tones")
				}
			})
		}
	}
}

// The states, to look at (DRINGGPHONE_SNAPSHOTS).
func TestInCallAudioSnapshots(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, sz := range [][2]int{{320, 480}, {360, 640}, {480, 800}, {760, 800}, {1040, 800}} {
			for _, dark := range []bool{false, true} {
				name := fmt.Sprintf("calls-audio-%s-%dx%d", lang, sz[0], sz[1])
				if dark {
					name += "-dark"
				}
				t.Run(name, func(t *testing.T) {
					h := uitest.NewMounted(t, uitest.Options{Lang: lang, W: sz[0], H: sz[1], Dark: dark})
					a := uitest.Office(h)
					h.Fake.Rig.Engine.SetDevices(audioDevices)
					h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
					h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
					h.Win.Go(shell.DestCalls)
					h.Settle()
					h.Click(h.Fake.Localizer().T(i18n.CallAudioDevices))
					h.Lanes()
					h.Settle()
					kittest.Snapshot(t, h.TT, name)
				})
			}
		}
	}
}

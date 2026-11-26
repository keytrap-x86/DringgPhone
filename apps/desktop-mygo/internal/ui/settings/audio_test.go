package settings_test

import (
	"github.com/egoist/mygo/ui"

	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

var devices = []domain.AudioDevice{
	{ID: 0, Name: "Built-in Mic", Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true},
	{ID: 1, Name: "USB Mic", Driver: "CoreAudio", InputChannels: 1},
	{ID: 2, Name: "Built-in Speakers", Driver: "CoreAudio", OutputChannels: 2, IsDefaultOutput: true},
	{ID: 3, Name: "Headset", Driver: "CoreAudio", InputChannels: 1, OutputChannels: 2},
}

// onAudio opens Settings on the Audio pane with the devices loaded.
func (h *harness) onAudio() {
	h.T.Helper()
	h.Fake.Rig.Engine.SetDevices(devices)
	h.Core.audio.Reload(h.Fake.Rig.Store, false)
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
}

func (h *harness) lastShown() domain.Option[present.SettingsPane] {
	h.T.Helper()
	if len(h.Core.Shown) == 0 {
		h.T.Fatal("the core was never told which pane is shown")
	}
	return h.Core.Shown[len(h.Core.Shown)-1]
}

// choose opens the picker and chooses an entry with the mouse.
func (h *harness) choose(picker, entry string) {
	h.T.Helper()
	h.press(picker)
	h.Click(entry)
}

// Parity rows: UI-204, UI-205.
func TestAudioPickersAndSelection(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.onAudio()
			for _, want := range []string{l.T(i18n.Microphone), l.T(i18n.Speaker), l.T(i18n.AudioChangeAppliesImmediately),
				l.Tr(i18n.SystemDefaultNamed, i18n.A("name", "Built-in Mic")), l.Tr(i18n.SystemDefaultNamed, i18n.A("name", "Built-in Speakers"))} {
				if !h.Has(want) {
					t.Fatalf("%q missing: %s", want, h.screen())
				}
			}
			h.choose(l.T(i18n.Microphone), "USB Mic")
			if got := h.asked(); !strings.Contains(got[len(got)-1], "audio-input") {
				t.Fatalf("asked %v", got)
			}
			h.Lanes()
			h.Settle()
			if got := h.Fake.Rig.Engine.DBCalls(); !slices.Contains(got, "setAudioDevices:1:default") {
				t.Fatalf("engine calls %v", got)
			}
			if h.Core.audio.Preference().Input != domain.Some(present.NewAudioDeviceKey("USB Mic", "CoreAudio")) {
				t.Fatalf("preference %+v", h.Core.audio.Preference())
			}
			if m, _ := h.control(l.T(i18n.Microphone)); m.Value != "USB Mic" {
				t.Fatalf("the picker shows %q", m.Value)
			}
			// the speaker, and back to the system default
			h.choose(l.T(i18n.Speaker), "Headset")
			h.Lanes()
			h.Settle()
			if got := h.Fake.Rig.Engine.DBCalls(); !slices.Contains(got, "setAudioDevices:1:3") {
				t.Fatalf("engine calls %v", got)
			}
			h.choose(l.T(i18n.Microphone), l.Tr(i18n.SystemDefaultNamed, i18n.A("name", "Built-in Mic")))
			h.Lanes()
			h.Settle()
			if h.Core.audio.Preference().Input.IsSome() {
				t.Fatal("the system default did not clear the saved microphone")
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// A saved device that is not connected stays listed as such, with a notice; the system default is in use meanwhile.
// Parity rows: UI-204.
func TestAudioMissingDeviceNotice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			h.Fake.Rig.Engine.SetDevices(devices)
			h.Core.audio.Reload(h.Fake.Rig.Store, false)
			h.Core.audio.SelectInput(h.Fake.Rig.Store, domain.Some(present.NewAudioDeviceKey("Old Conference Mic", "CoreAudio")))
			h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
			notice := l.Tr(i18n.MicrophoneNotConnected, i18n.A("name", "Old Conference Mic"))
			if !h.Has(notice) {
				t.Fatalf("no notice %q: %s", notice, h.screen())
			}
			entry := l.Tr(i18n.DeviceNotConnected, i18n.A("name", "Old Conference Mic"))
			if m, _ := h.control(l.T(i18n.Microphone)); m.Value != entry {
				t.Fatalf("the picker shows %q, want the saved device %q", m.Value, entry)
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// A device that appears while the pane is shown updates the pickers when the core says its audio model changed
// (Snapshot.AudioReloads). The pane has no poll of its own: the core's hardware poll runs while it is shown.
func TestAudioHotPlug(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAudio()
	reads := func() int { return strings.Count(strings.Join(h.asked(), ","), "audio-read") }
	before := reads()
	more := append(slices.Clone(devices), domain.AudioDevice{ID: 4, Name: "Conference Puck", Driver: "CoreAudio", InputChannels: 1, OutputChannels: 2})
	h.Fake.Rig.Engine.SetDevices(more)
	h.Core.audio.Reload(h.Fake.Rig.Store, false) // what the core's reload does
	h.Settle()
	if reads() != before {
		t.Fatal("a change the core did not report was read (the pane polls)")
	}
	h.Fake.BumpAudioReloads() // ... and what it then reports
	h.Settle()
	if reads() <= before {
		t.Fatalf("the report of the core did not re-read the devices (%d reads)", reads())
	}
	h.press(l.T(i18n.Microphone))
	if !h.Has("Conference Puck") {
		t.Fatalf("the new device is not offered: %s", h.screen())
	}
	h.Key(0, ui.KeyEscape) // close the popup
	// no poll: a long time with no report asks nothing
	n := reads()
	h.Elapse(10000)
	h.Settle()
	if reads() != n {
		t.Fatalf("the pane polls while it is shown (%d reads after 10 s)", reads()-n)
	}
	// a report while another pane is shown reads nothing; coming back reads once
	h.Click(present.SettingsPaneGeneral.Title(l))
	h.Settle()
	n = reads()
	h.Fake.BumpAudioReloads()
	h.Settle()
	if reads() != n {
		t.Fatal("the Audio pane read while it was not shown")
	}
}

// SettingsPaneShown is edge-triggered on the pane really on screen.
// Parity rows: UI-202.
func TestSettingsPaneShownEdges(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.open()
	if h.lastShown() != domain.Some(present.SettingsPaneGeneral) {
		t.Fatalf("shown %v", h.Core.Shown)
	}
	n := len(h.Core.Shown)
	h.Settle()
	h.Settle()
	if len(h.Core.Shown) != n {
		t.Fatalf("the core is told again and again: %v", h.Core.Shown)
	}
	h.Click(present.SettingsPaneAudio.Title(l))
	h.Settle()
	if h.lastShown() != domain.Some(present.SettingsPaneAudio) {
		t.Fatalf("shown %v", h.Core.Shown)
	}
	h.Click(present.SettingsPaneAccounts.Title(l))
	h.Settle()
	if h.lastShown() != domain.Some(present.SettingsPaneAccounts) {
		t.Fatalf("shown %v", h.Core.Shown)
	}
	h.Click(present.SettingsPaneAudio.Title(l))
	h.Win.Go(shell.DestDial)
	h.Settle()
	if h.lastShown() != domain.None[present.SettingsPane]() {
		t.Fatalf("leaving Settings: shown %v", h.Core.Shown)
	}
}

func TestSettingsPaneShownCompact(t *testing.T) {
	h := newHarness(t, opts("en", 360))
	l := loc(h)
	h.open() // the remembered pane first
	if h.lastShown() != domain.Some(present.SettingsPaneGeneral) {
		t.Fatalf("shown %v", h.Core.Shown)
	}
	h.Click(settings.BackLabel(l))
	h.Settle()
	if h.lastShown() != domain.None[present.SettingsPane]() {
		t.Fatalf("on the list of panes nothing is shown: %v", h.Core.Shown)
	}
	h.Click(present.SettingsPaneAudio.Title(l))
	h.Settle()
	if h.lastShown() != domain.Some(present.SettingsPaneAudio) {
		t.Fatalf("shown %v", h.Core.Shown)
	}
}

// focusPicker puts the keyboard focus on the picker with this name by Tab.
func (h *harness) focusPicker(name string) {
	h.T.Helper()
	for i := 0; i < 60; i++ {
		if h.TT.Focused(name) {
			return
		}
		h.tab()
	}
	h.T.Fatalf("Tab never reached %q", name)
}

// The audio pickers work with the keyboard alone (UI-207, UI-250): Space or Enter opens, Up and Down move, Enter chooses, Escape
// closes without changing anything.
func TestAudioPickersWorkWithTheKeyboard(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.onAudio()
			mic := l.T(i18n.Microphone)
			choices := h.Core.audio.InputChoices()
			if len(choices) < 3 {
				t.Fatalf("the test needs three choices: %v", choices)
			}
			titles := func() (open, closed bool) { return h.Has(choices[2].Title), !h.Has(choices[2].Title) }
			// the entries are not on screen while the list is closed (the picker shows only the chosen one)
			h.focusPicker(mic)
			if _, closed := titles(); !closed {
				t.Fatalf("an entry of the list is shown while it is closed: %s", h.screen())
			}
			for _, key := range []ui.Key{ui.KeySpace, ui.KeyEnter} {
				h.Key(0, key)
				if open, _ := titles(); !open {
					t.Fatalf("key %v did not open the list: %s", key, h.screen())
				}
				h.Key(0, ui.KeyEscape)
				if _, closed := titles(); !closed {
					t.Fatalf("Escape did not close the list: %s", h.screen())
				}
				if strings.Contains(strings.Join(h.asked(), ","), "audio-input") {
					t.Fatalf("Escape changed the choice: %v", h.asked())
				}
				if !h.TT.Focused(mic) {
					t.Fatal("the focus left the picker")
				}
			}
			// Down, Down, Up moves to the second entry, Enter chooses it
			h.Key(0, ui.KeySpace)
			h.Key(0, ui.KeyDown)
			h.Key(0, ui.KeyDown)
			h.Key(0, ui.KeyUp)
			h.Key(0, ui.KeyEnter)
			if _, closed := titles(); !closed {
				t.Fatal("Enter did not close the list")
			}
			h.Lanes()
			h.Settle()
			if got := h.Core.audio.Preference().Input; got != choices[1].Key {
				t.Fatalf("Down, Down, Up, Enter chose %v, want %q (%v)", got, choices[1].Title, choices[1].Key)
			}
			if !strings.Contains(strings.Join(h.asked(), ","), "audio-input") {
				t.Fatalf("the core was not asked: %v", h.asked())
			}
			// the speaker works the same way
			h.focusPicker(l.T(i18n.Speaker))
			h.Key(0, ui.KeySpace)
			h.Key(0, ui.KeyDown)
			h.Key(0, ui.KeyEnter)
			h.Lanes()
			h.Settle()
			if !strings.Contains(strings.Join(h.asked(), ","), "audio-output") {
				t.Fatalf("the speaker was not chosen with the keyboard: %v", h.asked())
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

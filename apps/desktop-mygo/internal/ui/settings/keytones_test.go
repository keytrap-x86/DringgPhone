package settings_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

// Settings > Audio offers the key tones switch when the app can play them: it is on by default, a press turns it off at once
// (Snapshot.KeyTones) and saves the preference; without a player (null audio) the switch is absent.
func TestKeyTonesSwitch(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := newHarness(t, uitest.Options{Lang: lang})
		l := h.Fake.Localizer()
		label := settings.KeyTonesLabel(l)
		h.openAudio()
		if _, ok := h.control(label); ok {
			t.Fatalf("%s: the switch is offered without a player: %s", lang, h.screen())
		}
		h.Core.OS.KeyTones = true
		h.Fake.Publish()
		h.Settle()
		sw, ok := h.control(label)
		if !ok || !sw.Checked {
			t.Fatalf("%s: no switch, or off by default (%+v): %s", lang, sw, h.screen())
		}
		h.press(label)
		if h.Core.Snapshot().KeyTones {
			t.Fatalf("%s: the preference did not change at once", lang)
		}
		if !strings.Contains(strings.Join(h.asked(), ","), "key-tones false") {
			t.Fatalf("%s: asked %v", lang, h.asked())
		}
		h.Lanes()
		h.Settle()
		if h.Core.prefs.KeyTones() {
			t.Fatalf("%s: the preference was not saved", lang)
		}
		if sw, _ := h.control(label); sw.Checked {
			t.Fatalf("%s: the switch still shows on", lang)
		}
		h.press(label)
		h.Lanes()
		h.Settle()
		if !h.Core.Snapshot().KeyTones || !h.Core.prefs.KeyTones() {
			t.Fatalf("%s: not on again", lang)
		}
	}
}

// The section fits the narrowest window in French: the long label wraps, nothing is cut. Snapshots for the eye.
func TestKeyTonesSectionAtTheNarrowestWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h := newHarness(t, uitest.Options{Lang: "fr", W: 320, H: 900, Dark: dark})
		h.Core.OS.KeyTones = true
		h.Fake.Publish()
		h.openAudio()
		label := settings.KeyTonesLabel(h.Fake.Localizer())
		sw, ok := h.control(label)
		if !ok {
			t.Fatalf("no switch: %s", h.screen())
		}
		if sw.Bounds.X < 0 || sw.Bounds.X+sw.Bounds.W > 320 {
			t.Fatalf("the switch leaves the window: %+v", sw.Bounds)
		}
		name := "settings-audio-keytones-fr-320-light"
		if dark {
			name = "settings-audio-keytones-fr-320-dark"
		}
		kittest.Snapshot(t, h.TT, name)
	}
}

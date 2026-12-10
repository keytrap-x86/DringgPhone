package settings_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

type scene struct {
	name      string
	textHeavy bool
	// at320 asks for the captures at the 320 DIP minimum width too (the screens the review looks at).
	at320 bool
	setup func(h *harness)
}

type shot struct {
	dark  bool
	lang  string
	width int
}

func (s shot) name(state string) string {
	th := "light"
	if s.dark {
		th = "dark"
	}
	return fmt.Sprintf("screen-%s-%s-%s-%d", state, th, s.lang, s.width)
}

// height is tall enough in the compact layout to show the whole pane.
func (s shot) height() int {
	switch {
	case s.width < 400:
		return 1100
	case s.width < 700:
		return 1100
	}
	return 960
}

func shots(sc scene) []shot {
	out := []shot{{false, "fr", 360}, {false, "fr", 1040}, {true, "fr", 760}}
	if sc.textHeavy {
		out = append(out, shot{false, "en", 480})
	}
	if sc.at320 {
		out = append(out, shot{false, "fr", 320}, shot{false, "en", 320})
	}
	return out
}

func fillSaved(h *harness) {
	st := domain.NewStoredAccount(domain.UUID{0xB0, 9}, "alice", "sip.example.org")
	st.DisplayName = domain.Some("Bureau")
	_ = h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("saved")))
}

var scenes = []scene{
	{name: "settings-general", textHeavy: true, at320: true, setup: func(h *harness) {
		h.Core.OS.Autostart = autostart.Enabled
		h.Core.URI = "ms-settings:defaultapps"
		h.Fake.Publish()
		h.open()
	}},
	{name: "settings-general-no-tray", setup: func(h *harness) {
		h.Core.Tray = app.TrayStatus{Availability: app.TrayNoHost, Detail: "no StatusNotifierWatcher on the session bus"}
		h.Core.OS.Autostart = autostart.DisabledInSystemSettings
		h.Fake.Publish()
		h.open()
	}},
	{name: "settings-accounts-list", textHeavy: true, at320: true, setup: func(h *harness) {
		a, id := h.Fake.AddAccount("Office", "alice", "sip.example.org")
		h.Fake.Register(a)
		b, _ := h.Fake.AddAccount("Home", "bob", "sip.home.example")
		h.Fake.RegistrationFailed(b, 403, "Forbidden")
		h.Settle()
		h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"),
			Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}},
			Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1",
				Master: domain.Some(realtime.Master{InstallationID: "mine", Name: "This computer", Kind: "desktop"})}}})}
		h.Fake.Publish()
		h.onAccounts()
	}},
	{name: "settings-accounts-empty", setup: func(h *harness) {
		h.open()
		if _, ok := h.control(settings.BackLabel(loc(h))); ok {
			h.Click(settings.BackLabel(loc(h))) // compact: back to the list of panes
		}
		h.Click(present.SettingsPaneAccounts.Title(loc(h)))
	}},
	{name: "settings-account-form-new", setup: func(h *harness) {
		h.onAccounts()
		h.Type("1003")
		h.tab()
		h.Type("sip.example.org")
		h.tab()
		h.Type(secretPW)
	}},
	{name: "settings-account-form-move", setup: func(h *harness) {
		// the "Move calls between devices" group with a range the user got wrong
		h.onAccounts()
		h.Type("1003")
		h.tab()
		h.Type("sip.example.org")
		h.pressButton(settings.PbxHandoffLabel(loc(h)))
		h.focus(loc(h).H(i18n.MoveSettingsCode))
		h.Type("8{slot}")
		h.focus(loc(h).H(i18n.MoveSettingsSlots))
		h.Type("720-701")
		h.Settle()
	}},
	{name: "settings-account-form-errors", textHeavy: true, at320: true, setup: func(h *harness) {
		h.onAccounts()
		h.Type("")
		h.tab()
		h.tab()
		h.Type(secretPW)
		h.pressButton(settings.AdvancedLabel(loc(h)))
		h.Click(domain.StoredSrtpOptional.Label(loc(h)))
		h.focus(loc(h).T(i18n.Password))
		h.Key(0, ui.KeyEnter) // Enter in a field of a form that cannot be saved reveals its problems
	}},
	{name: "settings-account-form-retype", textHeavy: true, at320: true, setup: func(h *harness) {
		h.onAccounts()
		h.fillNew("alice", "sip.example.org", secretPW)
		h.Core.SaveErr = errors.New("the engine said no")
		h.Click(loc(h).T(i18n.Save))
		h.Lanes()
	}},
	{name: "settings-account-form-tls-unavailable", setup: func(h *harness) {
		h.Core.TLS = domain.Some(domain.TLSUnavailable("no system trust store could be loaded"))
		h.Fake.Publish()
		h.onAccounts()
		h.Type("alice")
		h.tab()
		h.Type("sip.example.org")
	}},
	{name: "settings-account-delete-confirm", setup: func(h *harness) {
		h.office()
		h.onAccounts()
		h.Click(loc(h).Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	}},
	{name: "settings-audio", at320: true, setup: func(h *harness) { h.onAudio() }},
	{name: "settings-audio-ringtone", at320: true, setup: func(h *harness) {
		h.withRingtone("")
		h.Fake.SetRingtone(app.RingtoneStatus{Custom: true, Name: strings.Repeat("Marimba-remix-final-v2_", 5) + ".wav"})
		h.onAudio()
	}},
	{name: "settings-audio-ringtone-fallback", textHeavy: true, at320: true, setup: func(h *harness) {
		h.withRingtone("")
		h.Fake.SetRingtone(app.RingtoneStatus{Name: "Sonnerie du bureau.wav", Fallback: true})
		h.openAudio() // the engine is not running: the ringtone is there anyway
	}},
	{name: "settings-audio-ringtone-error", textHeavy: true, at320: true, setup: func(h *harness) {
		h.withRingtone("/tmp/notes.txt")
		h.Core.RingtoneAnswer = app.RingtoneUnsupported
		h.onAudio()
		h.pressButton(map[string]string{"en": "Choose a file…", "fr": "Choisir un fichier…"}[loc(h).Language().Code])
		h.Lanes()
	}},
	{name: "settings-audio-mic-denied", textHeavy: true, at320: true, setup: func(h *harness) {
		h.Core.OS.Microphone = micaccess.Status{State: micaccess.Denied, Reason: micaccess.ReasonDesktopApps, SettingsURI: micaccess.SettingsURIWindows}
		h.Fake.Publish()
		h.onAudio()
	}},
	{name: "settings-audio-missing-device", textHeavy: true, at320: true, setup: func(h *harness) {
		h.Fake.Rig.Engine.SetDevices(devices)
		h.Core.audio.Reload(h.Fake.Rig.Store, false)
		h.Core.audio.SelectInput(h.Fake.Rig.Store, domain.Some(present.NewAudioDeviceKey("Jabra Speak 510 USB", "CoreAudio")))
		h.Core.audio.SelectOutput(h.Fake.Rig.Store, domain.Some(present.NewAudioDeviceKey("AirPods Pro de Jean-Baptiste", "CoreAudio")))
		h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
	}},
}

// TestScreenshotMatrix draws every state of Settings (PNGs when DRINGGPHONE_SNAPSHOTS names a folder) and audits every image for
// unnamed controls.
func TestScreenshotMatrix(t *testing.T) {
	for _, sc := range scenes {
		for _, sh := range shots(sc) {
			t.Run(sh.name(sc.name), func(t *testing.T) {
				h := newHarness(t, uitest.Options{Lang: sh.lang, W: sh.width, H: sh.height(), Dark: sh.dark})
				sc.setup(h)
				h.Settle()
				kittest.Snapshot(t, h.TT, sh.name(sc.name))
				kittest.AssertAllNamed(t, h.TT)
				for _, tx := range h.TT.Texts() {
					// "{slot}" is not a placeholder but the literal syntax of the parking code the user types (move.go)
					if strings.ContainsAny(strings.ReplaceAll(tx, domain.ParkSlotToken, ""), "{}") {
						t.Errorf("an unfilled placeholder on screen: %q", tx)
					}
				}
			})
		}
	}
}

// Every state is also drawn at the minimum width and at 760 in both languages: no named button leaves the window.
func TestNarrowWindowsDoNotOverflow(t *testing.T) {
	for _, sc := range scenes {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{320, 360, 680, 999} {
				t.Run(fmt.Sprintf("%s-%s-%d", sc.name, lang, w), func(t *testing.T) {
					h := newHarness(t, uitest.Options{Lang: lang, W: w, H: 1500})
					sc.setup(h)
					h.Settle()
					for _, a := range h.TT.AccessAll() {
						b := a.Bounds
						if b.W <= 0 || b.H <= 0 {
							continue
						}
						switch a.Role {
						case ui.RoleButton, ui.RoleTextField, ui.RolePopUpButton, ui.RoleSwitch, ui.RoleText, ui.RoleCheckBox, ui.RoleStatus, ui.RoleAlert:
						default:
							continue
						}
						if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
							t.Errorf("%q (%v) leaves the %d wide window: %+v", a.Name, a.Role, w, b)
						}
					}
				})
			}
		}
	}
}

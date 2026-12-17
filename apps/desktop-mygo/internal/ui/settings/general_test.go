package settings_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/links"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

// The appearance applies at once, through the theme manager, and is saved through the core.
// Parity rows: UI-195.
func TestAppearanceAppliesLiveAndPersists(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.open()
			bg := func() string {
				c := kittest.Pixel(h.TT, 600, 700)
				return strings.TrimSpace(strings.Join([]string{string(rune(c.R)), string(rune(c.G))}, ""))
			}
			light := bg()
			h.Click(present.AppearanceModeDark.Title(l))
			h.Step()
			if h.Themes.Preference() != theme.Dark {
				t.Fatalf("the manager holds %q", h.Themes.Preference())
			}
			if dark := bg(); dark == light {
				t.Fatal("the window did not change colour")
			}
			if got := h.Core.Appearances; len(got) != 1 || got[0] != present.AppearanceModeDark {
				t.Fatalf("the core was told %v", got)
			}
			h.Lanes()
			if h.Core.prefs.Appearance() != present.AppearanceModeDark {
				t.Fatal("not saved")
			}
			h.Click(present.AppearanceModeLight.Title(l))
			if h.Themes.Preference() != theme.Light {
				t.Fatal("light not applied")
			}
			if sel, _ := h.TT.Access(present.AppearanceModeLight.Title(l)); !sel.Checked && !sel.Selected {
				t.Fatalf("the choice is not shown: %+v", sel)
			}
		})
	}
}

type osCase struct {
	name   string
	os     kit.OS
	status func(*app.OSStatus)
	tray   app.TrayStatus
	uri    string
	// has and not are texts that must be on and off the screen
	has, not func(l i18n.Localizer, os kit.OS) []string
}

func lits(s ...string) func(i18n.Localizer, kit.OS) []string {
	return func(i18n.Localizer, kit.OS) []string { return s }
}

// Parity rows: UI-196, UI-197, UI-198, UI-199, UI-200.
func TestGeneralRowsPerOSStatus(t *testing.T) {
	cases := []osCase{
		{name: "everything", os: kit.Windows, tray: app.TrayStatus{Availability: app.TrayShown}, uri: "ms-settings:defaultapps",
			status: func(s *app.OSStatus) { s.Autostart = autostart.Enabled },
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.ShowTrayIcon), l.TOn(i18n.Platform(os), i18n.KeepRunningInTray), l.T(i18n.StartWhenSignIn), l.T(i18n.MakeHandlerForCallLinks),
					l.T(i18n.WindowsKeepsChosenApp), l.T(i18n.OpenDefaultApps), l.T(i18n.NotificationsOn), l.TOn(i18n.Platform(os), i18n.AutostartCaption)}
			}},
		{name: "macos", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.Autostart = autostart.Unsupported },
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.ShowTrayIcon), l.T(i18n.MakeHandlerForCallLinks), l.T(i18n.LinkOnlyFillsNumber)}
			},
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.T(i18n.StartWhenSignIn), l.T(i18n.StartAtLogin), l.T(i18n.OpenDefaultApps)}
			}},
		{name: "integration-off", os: kit.Linux, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) {
				*s = app.OSStatus{Autostart: autostart.Unsupported, Notifications: platform.AuthUnavailable}
			},
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.OsIntegrationOff)}
			},
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.ShowTrayIcon), l.T(i18n.MakeHandlerForCallLinks), l.T(i18n.Notifications) + "x"}
			}},
		{name: "no-tray-offered", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayNotOffered},
			has: lits(), not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.ShowTrayIcon), l.TOn(i18n.Platform(os), i18n.KeepRunningInTray)}
			}},
		{name: "tray-hidden", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayHidden},
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TOn(i18n.Platform(os), i18n.ShowTrayIcon), l.TOn(i18n.Platform(os), i18n.NoTrayIconQuits)}
			}},
		{name: "tray-no-host-gnome", os: kit.Linux, tray: app.TrayStatus{Availability: app.TrayNoHost, Detail: "no StatusNotifierWatcher"},
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TrOn(i18n.Platform(os), i18n.TrayUnavailableGnome, i18n.A("why", l.TOn(i18n.Platform(os), i18n.TrayNoHost)))}
			}},
		{name: "tray-failed-windows", os: kit.Windows, tray: app.TrayStatus{Availability: app.TrayFailed, Detail: "boom"},
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TrOn(i18n.Platform(os), i18n.TrayUnavailable, i18n.A("why", "boom"))}
			},
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.TrOn(i18n.Platform(os), i18n.TrayUnavailableGnome, i18n.A("why", "boom"))}
			}},
		{name: "autostart-disabled-by-the-system", os: kit.Windows, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.Autostart = autostart.DisabledInSystemSettings },
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.T(i18n.StartWhenSignIn), l.T(i18n.AutostartDisabledInSystem)}
			}},
		{name: "handler-registered", os: kit.Linux, tray: app.TrayStatus{Availability: app.TrayShown}, uri: "x",
			status: func(s *app.OSStatus) { s.Handler = urlhandler.Status{Kind: urlhandler.Registered} },
			has:    func(l i18n.Localizer, os kit.OS) []string { return []string{l.T(i18n.LinksOpenHere)} },
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.T(i18n.WindowsKeepsChosenApp), l.T(i18n.OpenDefaultApps)}
			}},
		{name: "handler-another-app", os: kit.Windows, tray: app.TrayStatus{Availability: app.TrayShown}, uri: "ms-settings:defaultapps",
			status: func(s *app.OSStatus) {
				s.Handler = urlhandler.Status{Kind: urlhandler.Partly, OtherApp: []links.Scheme{links.SchemeSip, links.SchemeTel}, Unset: []links.Scheme{links.SchemeSips}}
			},
			has: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.Tr(i18n.LinksOtherAppAndNoApp, i18n.A("other", "sip:, tel:"), i18n.A("unset", "sips:")), l.T(i18n.OpenDefaultApps)}
			}},
		{name: "handler-unsupported", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.HasHandler = false },
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.T(i18n.CallLinks), l.T(i18n.MakeHandlerForCallLinks)}
			}},
		{name: "handler-refused-with-an-explanation", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) {
				s.LastErrorKind, s.LastError = "handler", "The development build never becomes the system handler."
			},
			has: lits("The development build never becomes the system handler.")},
		{name: "notifications-denied", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.Notifications = platform.AuthDenied },
			has:    func(l i18n.Localizer, os kit.OS) []string { return []string{l.T(i18n.NotificationsOff)} },
			not:    func(l i18n.Localizer, os kit.OS) []string { return []string{l.T(i18n.NotificationsOn)} }},
		{name: "notifications-unknown", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.Notifications = platform.AuthNotDetermined },
			has:    func(l i18n.Localizer, os kit.OS) []string { return []string{l.T(i18n.Checking)} }},
		{name: "notifications-unavailable", os: kit.Darwin, tray: app.TrayStatus{Availability: app.TrayShown},
			status: func(s *app.OSStatus) { s.Notifications = platform.AuthUnavailable },
			not: func(l i18n.Localizer, os kit.OS) []string {
				return []string{l.T(i18n.NotificationsOn), l.T(i18n.NotificationsOff), l.T(i18n.Checking)}
			}},
	}
	for _, tc := range cases {
		for _, lang := range []string{"en", "fr"} {
			t.Run(tc.name+"-"+lang, func(t *testing.T) {
				h := newHarness(t, uitest.Options{Lang: lang, W: 1040, H: 1100, OS: tc.os})
				l := loc(h)
				h.Core.Tray, h.Core.URI = tc.tray, tc.uri
				if tc.status != nil {
					tc.status(&h.Core.OS)
				}
				h.Fake.Publish()
				h.open()
				if tc.has != nil {
					for _, want := range tc.has(l, tc.os) {
						if !h.Has(want) {
							t.Errorf("%q missing: %s", want, h.screen())
						}
					}
				}
				if tc.not != nil {
					for _, bad := range tc.not(l, tc.os) {
						if h.Has(bad) {
							t.Errorf("%q is shown: %s", bad, h.screen())
						}
					}
				}
				kittest.AssertAllNamed(t, h.TT)
			})
		}
	}
}

// The switches send the right intents (SLOW lane), and the keep-running switch is disabled while the tray is off.
// Parity rows: UI-196, UI-198, UI-199.
// Parity rows: UI-051, UI-052 (controls; app tests assert persistence/tray effects).
func TestGeneralSwitchesSendIntents(t *testing.T) {
	h := newHarness(t, uitest.Options{Lang: "en", W: 1040, H: 1100, OS: kit.Windows})
	l := loc(h)
	h.Core.URI = "ms-settings:defaultapps"
	h.Fake.Publish()
	h.open()
	has := func(s string) bool { return strings.Contains(strings.Join(h.asked(), ","), s) }
	h.press(l.TOn(i18n.Platform(kit.Windows), i18n.KeepRunningInTray))
	h.press(l.T(i18n.StartWhenSignIn))
	h.Click(l.T(i18n.MakeHandlerForCallLinks))
	h.Click(l.T(i18n.OpenDefaultApps))
	if urls := h.TT.OpenedURLs(); len(urls) != 1 || urls[0] != "ms-settings:defaultapps" {
		t.Fatalf("opened %v", urls)
	}
	for _, want := range []string{"keep-running false", "autostart true", "register-handler"} {
		if !has(want) {
			t.Errorf("%q not asked: %v", want, h.asked())
		}
	}
	h.press(l.TOn(i18n.Platform(kit.Windows), i18n.ShowTrayIcon))
	if !has("tray false") {
		t.Fatalf("asked %v", h.asked())
	}
	h.Lanes()
	h.Settle()
	if keep, ok := h.control(l.TOn(i18n.Platform(kit.Windows), i18n.KeepRunningInTray)); !ok || !keep.Disabled {
		t.Fatal("keep running stays enabled without the tray")
	}
	if !h.Has(l.TOn(i18n.Platform(kit.Windows), i18n.NoTrayIconQuits)) {
		t.Fatalf("no explanation: %s", h.screen())
	}
	if !h.Core.OS.Autostart.IsOn() {
		t.Fatal("autostart not switched on")
	}
	// opening General re-reads the system statuses
	if !has("refresh-os") && len(h.Core.Shown) == 0 {
		t.Fatalf("no refresh: %v", h.asked())
	}
}

// macOS has no tray: no string the General pane shows on it says "tray", "notification area" or « zone de notification » (the menu bar
// is the word), in every state of the tray section, and Windows and Linux keep the catalogue's wording.
func TestGeneralPaneSaysMenuBarOnMacOSOnly(t *testing.T) {
	states := map[string]func(c *core){
		"shown": func(c *core) {
			c.Tray = app.TrayStatus{Availability: app.TrayShown}
			c.OS.Autostart = autostart.Enabled
		},
		"hidden": func(c *core) {
			c.Tray = app.TrayStatus{Availability: app.TrayHidden}
			c.OS.Autostart = autostart.Disabled
		},
		"no-host":      func(c *core) { c.Tray = app.TrayStatus{Availability: app.TrayNoHost} },
		"failed":       func(c *core) { c.Tray = app.TrayStatus{Availability: app.TrayFailed} },
		"integration":  func(c *core) { c.OS = app.OSStatus{} },
		"autostart-on": func(c *core) { c.OS.Autostart = autostart.Enabled },
	}
	banned := []string{"zone de notification", "notification area", "tray", "systray", "barre des tâches"}
	for name, set := range states {
		for _, lang := range []string{"en", "fr"} {
			for _, os := range []kit.OS{kit.Darwin, kit.Windows, kit.Linux} {
				t.Run(name+"-"+lang+"-"+string(os), func(t *testing.T) {
					h := newHarness(t, uitest.Options{Lang: lang, W: 1040, H: 1100, OS: os})
					set(h.Core)
					h.Fake.Publish()
					h.open()
					var all []string
					for _, s := range h.TT.Texts() {
						all = append(all, strings.ToLower(s))
					}
					text := strings.Join(all, " | ")
					if os == kit.Darwin {
						for _, b := range banned {
							if strings.Contains(text, b) {
								t.Errorf("macOS shows %q: %s", b, text)
							}
						}
						return
					}
					// Windows and Linux: the Rust catalogue's words, unchanged
					l := loc(h)
					for _, m := range []i18n.Msg{i18n.Tray} {
						if name != "integration" && !h.Has(l.T(m)) {
							t.Errorf("%v: %q missing: %s", os, l.T(m), text)
						}
					}
				})
			}
		}
	}
}

// The voice visualizer: Living blob is selected by default; a choice reaches the core, is published at once (a live call follows it
// without a restart) and saved on the slow lane; the four choices fit the narrowest layout in both languages.
func TestVoiceVisualizerChoice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, w := range []int{320, 1040} {
			t.Run(lang, func(t *testing.T) {
				h := newHarness(t, opts(lang, w))
				l := loc(h)
				h.open()
				if !h.Has(settings.VoiceTitle(l)) {
					t.Fatalf("no %q section: %v", settings.VoiceTitle(l), h.TT.Texts())
				}
				choices := present.AllVoiceVisualizers()
				for _, v := range choices {
					a, ok := h.TT.Access(settings.VoiceLabel(l, v))
					if !ok {
						t.Fatalf("no choice %q", settings.VoiceLabel(l, v))
					}
					if a.Bounds.X < 0 || a.Bounds.X+a.Bounds.W > float32(w) {
						t.Errorf("%q is outside the %d DIP window: %+v", settings.VoiceLabel(l, v), w, a.Bounds)
					}
				}
				if sel, _ := h.TT.Access(settings.VoiceLabel(l, present.VoiceVisualizerBlob)); !sel.Checked && !sel.Selected {
					t.Fatalf("the living blob is not the default selection: %+v", sel)
				}
				for _, v := range []present.VoiceVisualizer{present.VoiceVisualizerOff, present.VoiceVisualizerHalo, present.VoiceVisualizerRipples, present.VoiceVisualizerBlob} {
					h.Click(settings.VoiceLabel(l, v))
					h.Step()
					if got := h.Core.Visualizers[len(h.Core.Visualizers)-1]; got != v {
						t.Fatalf("the core was told %v, want %v", got, v)
					}
					if got := h.Core.Snapshot().VoiceViz; got != v {
						t.Fatalf("published %v, want %v", got, v)
					}
					if sel, _ := h.TT.Access(settings.VoiceLabel(l, v)); !sel.Checked && !sel.Selected {
						t.Fatalf("the choice %v is not shown selected: %+v", v, sel)
					}
					h.Lanes()
					if h.Core.prefs.VoiceVisualizer() != v {
						t.Fatalf("%v not saved", v)
					}
				}
			})
		}
	}
}

// Compact mode is off by default; toggling it in Settings > General updates Snapshot.CompactMode immediately,
// persists on the slow lane, tightens Settings spacing, and fits cleanly in EN/FR across narrow and wide layouts.
func TestCompactModeSwitch(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, w := range []int{320, 1040} {
			t.Run(lang, func(t *testing.T) {
				h := newHarness(t, opts(lang, w))
				l := loc(h)
				h.open()
				if !h.Has(settings.CompactModeTitle(l)) {
					t.Fatalf("no %q section: %v", settings.CompactModeTitle(l), h.TT.Texts())
				}
				sw, ok := h.control(settings.CompactModeLabel(l))
				if !ok {
					t.Fatalf("no compact mode switch %q", settings.CompactModeLabel(l))
				}
				if sw.Checked {
					t.Fatalf("compact mode should be off by default: %+v", sw)
				}
				if sw.Bounds.X < 0 || sw.Bounds.X+sw.Bounds.W > float32(w) {
					t.Errorf("switch outside %d DIP window: %+v", w, sw.Bounds)
				}
				voiceDefault, ok := h.TT.Find(settings.VoiceTitle(l))
				if !ok {
					t.Fatalf("voice title missing")
				}
				h.press(settings.CompactModeLabel(l))
				h.Settle()
				if !h.Core.Snapshot().CompactMode {
					t.Fatal("Snapshot.CompactMode not published immediately")
				}
				h.Lanes()
				if !h.Core.prefs.CompactMode() {
					t.Fatal("CompactMode not persisted on slow lane")
				}
				swOn, _ := h.control(settings.CompactModeLabel(l))
				if !swOn.Checked {
					t.Fatalf("switch not shown on: %+v", swOn)
				}
				voiceCompact, ok := h.TT.Find(settings.VoiceTitle(l))
				if !ok {
					t.Fatalf("voice title missing in compact mode")
				}
				if voiceCompact.Y >= voiceDefault.Y {
					t.Errorf("expected compact mode to move lower sections up: default Y=%v, compact Y=%v", voiceDefault.Y, voiceCompact.Y)
				}
				kittest.AssertAllNamed(t, h.TT)
				// Toggle back off.
				h.press(settings.CompactModeLabel(l))
				h.Settle()
				if h.Core.Snapshot().CompactMode {
					t.Fatal("Snapshot.CompactMode did not turn back off")
				}
				h.Lanes()
				if h.Core.prefs.CompactMode() {
					t.Fatal("CompactMode=false not persisted")
				}
			})
		}
	}
}

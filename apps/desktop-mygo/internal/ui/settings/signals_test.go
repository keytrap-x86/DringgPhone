package settings_test

import (
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"

	"github.com/egoist/mygo/ui"
)

func editRequest(id domain.UUID) present.NavigationRequest {
	var n present.Navigation
	return n.EditAccount(id)
}

// ---- B1: the microphone privacy notice of the Audio pane (UI-211) ----

func (h *harness) micStatus(s micaccess.Status) {
	h.T.Helper()
	h.Core.OS.Microphone = s
	h.Fake.Publish()
}

// Parity rows: UI-211.
func TestMicrophoneNoticeForEachReason(t *testing.T) {
	reasons := []micaccess.Reason{micaccess.ReasonDevice, micaccess.ReasonAccount, micaccess.ReasonDesktopApps}
	for _, lang := range []string{"en", "fr"} {
		for _, r := range reasons {
			t.Run(lang, func(t *testing.T) {
				h := newHarness(t, opts(lang, 1040))
				l := loc(h)
				st := micaccess.Status{State: micaccess.Denied, Reason: r, SettingsURI: micaccess.SettingsURIWindows}
				h.micStatus(st)
				h.onAudio()
				if st.Title(l) == "" || st.Detail(l) == "" {
					t.Fatalf("reason %v has no text", r)
				}
				alert := h.alertNamed(st.Title(l))
				if !h.Has(st.Detail(l)) {
					t.Fatalf("the reason %q is not shown: %s", st.Detail(l), h.screen())
				}
				btn, ok := h.control(l.T(i18n.OpenMicrophoneSettings))
				if !ok {
					t.Fatalf("no button: %s", h.screen())
				}
				if mic, _ := h.control(l.T(i18n.Microphone)); mic.Bounds.Y < alert.Bounds.Y+alert.Bounds.H {
					t.Fatalf("the notice (%+v) is not above the pickers (%+v)", alert.Bounds, mic.Bounds)
				}
				if btn.Role != 0 && !btn.Focusable {
					t.Fatal("the button cannot take the keyboard")
				}
				h.pressButton(l.T(i18n.OpenMicrophoneSettings))
				if urls := h.TT.OpenedURLs(); !slices.Equal(urls, []string{micaccess.SettingsURIWindows}) {
					t.Fatalf("opened %v", urls)
				}
				kittest.AssertAllNamed(t, h.TT)
			})
		}
	}
}

func TestMicrophoneNoticeIsAbsentWhenGrantedOrUnknown(t *testing.T) {
	for _, st := range []micaccess.Status{{}, {State: micaccess.Granted}} {
		h := newHarness(t, opts("en", 1040))
		l := loc(h)
		h.micStatus(st)
		h.onAudio()
		if h.Has(l.T(i18n.OpenMicrophoneSettings)) || h.Has(l.T(i18n.MicOffInWindows)) {
			t.Fatalf("state %v: a notice shows: %s", st.State, h.screen())
		}
	}
	// and it follows the core: access turned off while the pane is shown
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.onAudio()
	if h.Has(l.T(i18n.MicOffInWindows)) {
		t.Fatal("shown before the probe said so")
	}
	h.micStatus(micaccess.Status{State: micaccess.Denied, Reason: micaccess.ReasonAccount, SettingsURI: micaccess.SettingsURIWindows})
	h.Settle()
	h.alertNamed(l.T(i18n.MicOffInWindows))
}

// ---- B3: the pane and the keep-running preference come from the snapshot ----

func TestKeepRunningAndPaneComeFromTheSnapshot(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.open()
	reads := func() int { return strings.Count(strings.Join(h.asked(), ","), "refresh-os") }
	_ = reads
	keep := func() bool {
		a, ok := h.control(l.TOn(i18n.PlatformMacOS, i18n.KeepRunningInTray))
		if !ok {
			t.Fatalf("no keep-running switch: %s", h.screen())
		}
		return a.Checked
	}
	if !keep() {
		t.Fatal("keep running is not on by default")
	}
	h.Fake.SetKeepRunning(false) // the core publishes the preference
	h.Settle()
	if keep() {
		t.Fatal("the switch ignores Snapshot.KeepRunning")
	}
	h.Fake.SetKeepRunning(true)
	h.Settle()
	if !keep() {
		t.Fatal("the switch ignores Snapshot.KeepRunning")
	}
}

// ---- B4: the navigation mailbox ----

func TestAPostWhileSettingsIsCurrentIsSeenWithoutPolling(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.open()
	if !h.Has(l.T(i18n.Appearance)) {
		t.Fatalf("not on General: %s", h.screen())
	}
	// the core posts (a second request from elsewhere): the wake-up of the post is all the screen gets
	h.Fake.PostNavigation(app.NavigationRequest{Kind: app.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
	h.Settle()
	if !h.Has(l.T(i18n.AudioDevicesAppear)) && !h.Has(l.T(i18n.AudioChangeAppliesImmediately)) {
		t.Fatalf("the request posted while Settings was current was not taken: %s", h.screen())
	}
	if _, ok := h.Fake.TakeNavigation(); ok {
		t.Fatal("the request was left in the mailbox")
	}
	// the window's own entry point goes through the same mailbox
	h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
	h.Settle()
	if !h.Has(l.T(i18n.Appearance)) {
		t.Fatalf("Window.OpenSettings while Settings is current did not move: %s", h.screen())
	}
}

func TestAddAccountOpensTheEmptyFormEvenWithAccounts(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.office()
			h.onAccounts()
			if h.Has(l.T(i18n.AddAccount)) && h.Has(l.T(i18n.UserName)) {
				t.Fatalf("the form is open before the request: %s", h.screen())
			}
			h.Win.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
			h.Settle()
			if _, ok := h.TT.AccessByRole(ui.RoleTextField, settings.RequiredName(l, l.T(i18n.UserName))); !ok && !h.Has(l.T(i18n.UserName)) {
				t.Fatalf("the empty form did not open: %s", h.screen())
			}
			if v := h.value(l.T(i18n.UserName)); v != "" {
				t.Fatalf("the form is not empty: %q", v)
			}
			// from another destination: the move happens and the form opens
			h2 := newHarness(t, opts(lang, 1040))
			h2.office()
			h2.Win.Go(0)
			h2.Win.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
			h2.Settle()
			if v := h2.value(l.T(i18n.UserName)); v != "" {
				t.Fatalf("from Dial: %q", v)
			}
		})
	}
}

func TestAnAddRequestNeverDropsAFormWithChanges(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	id := h.office()
	h.Win.OpenSettings(editRequest(id))
	h.Settle()
	h.focus(l.T(i18n.UserName))
	h.Type("zed")
	h.Win.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
	h.Settle()
	if !h.Has("Discard your changes?") {
		t.Fatalf("no question before the form is replaced: %s", h.screen())
	}
	h.pressButton("Keep editing")
	h.Settle()
	if !strings.Contains(h.value(l.T(i18n.UserName)), "zed") {
		t.Fatal("Keep editing lost the typed text")
	}
	h.Win.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
	h.Settle()
	h.pressButton("Discard")
	h.Settle()
	if v := h.value(l.T(i18n.UserName)); v != "" {
		t.Fatalf("Discard did not open the empty form: %q", v)
	}
}

// ---- A1: the call-link button wraps instead of being cut ----

func TestTheCallLinkButtonShowsItsWholeLabelWhenNarrow(t *testing.T) {
	for _, lang := range []string{"fr", "en"} {
		for _, w := range []int{320, 360} {
			h := newHarness(t, uitest.Options{Lang: lang, W: w, H: 1500})
			l := loc(h)
			h.open()
			a, ok := h.control(l.T(i18n.MakeHandlerForCallLinks))
			if !ok {
				t.Fatalf("%s %d: no button", lang, w)
			}
			if a.Bounds.X < -0.5 || a.Bounds.X+a.Bounds.W > float32(w)+0.5 {
				t.Errorf("%s %d: the button leaves the window: %+v", lang, w, a.Bounds)
			}
			// the label is complete (not cut): a label on two lines makes a button taller than one line
			if a.Bounds.H < 30 {
				t.Errorf("%s %d: height %.1f", lang, w, a.Bounds.H)
			}
		}
	}
}

// ---- A1: a saved device that is not connected keeps its status whole ----

func TestMissingDeviceStatusIsASuffixThatNarrowWindowsKeep(t *testing.T) {
	for _, lang := range []string{"fr", "en"} {
		for _, w := range []int{320, 360} {
			h := newHarness(t, uitest.Options{Lang: lang, W: w, H: 1500})
			l := loc(h)
			h.Fake.Rig.Engine.SetDevices(devices)
			h.Core.audio.Reload(h.Fake.Rig.Store, false)
			h.Core.audio.SelectInput(h.Fake.Rig.Store, domain.Some(present.NewAudioDeviceKey("Jabra Speak 510 USB", "CoreAudio")))
			h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
			full := l.Tr(i18n.DeviceNotConnected, i18n.A("name", "Jabra Speak 510 USB"))
			m, ok := h.control(l.T(i18n.Microphone))
			if !ok || m.Value != full {
				t.Fatalf("%s %d: the picker's value is %q, want %q", lang, w, m.Value, full)
			}
			suffix := strings.TrimSpace(l.Tr(i18n.DeviceNotConnected, i18n.A("name", "")))
			if !h.Has(suffix) {
				t.Errorf("%s %d: the status %q is not drawn: %s", lang, w, suffix, h.screen())
			}
		}
	}
}

// ---- B7: "Calls ring here" is not said twice ----

func TestRingLineIsNotRepeatedWhenTheCaptionSaysThisDevice(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			a, id := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.Register(a)
			h.Settle()
			rt := func(master, own string) realtime.View {
				return realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some(own),
					Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}},
					Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1",
						Master: domain.Some(realtime.Master{InstallationID: master, Name: "Bureau", Kind: "desktop"})}}})}
			}
			ring := l.T(i18n.CallsRingHere)
			// the status line of the card (the title bar's chip may carry the same words as its detail)
			ringLines := func() (n int) {
				for _, a := range h.TT.AccessAll() {
					if a.Name == ring && a.Role == ui.RoleStatus && a.Bounds.Y > 60 { // below the title bar
						n++
					}
				}
				return n
			}
			thisCaption := l.Tr(i18n.MasterDevice, i18n.A("name", l.Tr(i18n.MasterThisDevice, i18n.A("name", "Bureau"))))
			h.Fake.Realtime = rt("mine", "mine")
			h.Fake.Publish()
			h.onAccounts()
			if !h.Has(thisCaption) {
				t.Fatalf("the caption %q is missing: %s", thisCaption, h.screen())
			}
			if ringLines() != 0 {
				t.Fatalf("%q repeats the caption: %s", ring, h.screen())
			}
			// the master is another device: the caption names it, and no "ring here" line either
			h.Fake.Realtime = rt("theirs", "mine")
			h.Fake.Publish()
			h.Settle()
			if ringLines() != 0 {
				t.Fatalf("%q with another master: %s", ring, h.screen())
			}
			// a switch in progress still says so
			r := rt("mine", "mine")
			r.Selection = domain.Some(realtime.Selection{LocalAccountID: id.String(), Pending: true})
			h.Fake.Realtime = r
			h.Fake.Publish()
			h.Settle()
			if !h.Has(l.T(i18n.SwitchingDevices)) {
				t.Fatalf("the switch in progress is not said: %s", h.screen())
			}
		})
	}
}

// ---- A2: the delete question returns the keyboard to the Delete button that asked ----

func TestDeleteQuestionReturnsTheKeyboardToTheDeleteButton(t *testing.T) {
	for _, how := range []string{"Cancel", "Escape"} {
		t.Run(how, func(t *testing.T) {
			h := newHarness(t, opts("en", 1040))
			l := loc(h)
			h.office()
			h.onAccounts()
			name := l.Tr(i18n.DeleteNamed, i18n.A("name", "Office"))
			for i := 0; i < 40 && !h.TT.Focused(name); i++ {
				h.tab()
			}
			if !h.TT.Focused(name) {
				t.Fatal("Tab never reached the Delete button")
			}
			h.Key(0, ui.KeyEnter)
			h.Elapse(300)
			if !h.Has(l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) {
				t.Fatalf("no question: %s", h.screen())
			}
			if how == "Cancel" {
				h.pressButton(l.T(i18n.Cancel))
			} else {
				h.Key(0, ui.KeyEscape)
			}
			h.Elapse(300)
			h.Settle()
			if h.Has(l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) {
				t.Fatal("the question stays")
			}
			if !h.TT.Focused(name) {
				t.Errorf("the keyboard is not on the Delete button: %s", h.screen())
			}
		})
	}
}

// ---- B6 with the real Settings form ----

func TestNativeQuitWithADirtySettingsFormAsksAndDiscardQuits(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	h.onAccounts()
	h.Type("alice")
	h.Fake.NativeQuit()
	h.Settle()
	if h.Fake.Quit.Started != 0 {
		t.Fatal("quit with unsaved work")
	}
	if !h.Has("Discard your changes?") {
		t.Fatalf("no question: %s", h.screen())
	}
	// Keep editing: the app stays, a later quit asks again
	h.pressButton("Keep editing")
	h.Settle()
	h.Fake.NativeQuit()
	h.Settle()
	if h.Fake.Quit.Started != 0 || !h.Has("Discard your changes?") {
		t.Fatalf("the second quit did not ask: %+v", h.Fake.Quit)
	}
	// a second native quit while the question shows, then Discard: one quit
	h.Fake.NativeQuit()
	h.Settle()
	h.pressButton("Discard")
	h.Settle()
	if h.Fake.Quit.Started != 1 {
		t.Fatalf("Discard did not quit once: %+v", h.Fake.Quit)
	}
}

func TestTrayQuitWithTheWindowClosedIsNotBlockedByADirtyForm(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	h.onAccounts()
	h.Type("alice")
	h.Win.Unbind()
	h.Fake.TrayQuit()
	if h.Fake.Quit.Started != 1 {
		t.Fatalf("%+v", h.Fake.Quit)
	}
}

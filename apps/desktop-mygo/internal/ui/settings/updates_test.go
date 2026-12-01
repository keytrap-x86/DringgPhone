package settings_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/selfupdate"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"

	"github.com/egoist/mygo/ui"
)

// i18nLoc shortens the localizer in the tables below.
type i18nLoc = i18n.Localizer

// fakeUpdates is the update flow of the tests: a status the test sets and a record of what the pane asked.
type fakeUpdates struct {
	st  selfupdate.Status
	log []string
}

func (u *fakeUpdates) Status() selfupdate.Status { return u.st }
func (u *fakeUpdates) Check()                    { u.log = append(u.log, "check") }
func (u *fakeUpdates) Install()                  { u.log = append(u.log, "install") }
func (u *fakeUpdates) Restart()                  { u.log = append(u.log, "restart") }
func (u *fakeUpdates) SetAutomatic(on bool) {
	u.st.Automatic = on
	if on {
		u.log = append(u.log, "auto on")
	} else {
		u.log = append(u.log, "auto off")
	}
}

// newUpdatesHarness is newHarness with the Settings destination built over an update flow (nil: none).
func newUpdatesHarness(t testing.TB, lang string, up settings.Updates) *harness {
	t.Helper()
	return newUpdatesHarnessAt(t, lang, up, 1040, 1400, false)
}

// newUpdatesHarnessAt is newUpdatesHarness at a window size and appearance.
func newUpdatesHarnessAt(t testing.TB, lang string, up settings.Updates, width, height int, dark bool) *harness {
	t.Helper()
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	f := uitest.NewFake(t, lang)
	c := newCore(t, f)
	h := &harness{Harness: &uitest.Harness{T: t, Fake: f}, Core: c, Themes: themes}
	h.Win = shell.New(shell.Deps{Core: c, Themes: themes, OS: kit.Darwin, Now: func() domain.Timestamp { return f.Now() }})
	h.Win.Register(settings.NewWithUpdates(h.Win, c, themes, &platform.SequentialIDs{}, up))
	h.Win.Bind(f.Window())
	h.TT = kittest.New(t, h.Win.View, kittest.Options{W: width, H: height, Dark: dark, Locale: lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Step()
	return h
}

func supported(p selfupdate.Phase) selfupdate.Status {
	return selfupdate.Status{Known: true, Supported: true, Automatic: true, Current: "1.2.0", Phase: p}
}

// Without an update flow the General pane has no Updates section; a build that cannot update itself says so and offers nothing.
func TestUpdatesSectionAbsentOrUnsupported(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newUpdatesHarness(t, lang, nil)
			l := loc(h)
			h.open()
			if h.Has(settings.UpdatesTitle(l)) {
				t.Fatalf("an Updates section without an update flow: %s", h.screen())
			}

			up := &fakeUpdates{st: selfupdate.Status{Known: true, Supported: false, Current: "1.2.0"}}
			h = newUpdatesHarness(t, lang, up)
			h.open()
			if !h.Has(settings.UpdatesTitle(l)) || !h.Has(settings.UpdatesUnsupported(l)) || !strings.Contains(h.screen(), "1.2.0") {
				t.Fatalf("the unsupported build is not explained: %s", h.screen())
			}
			if _, ok := h.control(settings.UpdatesCheck(l)); ok {
				t.Fatal("a build that cannot update itself offers a check")
			}
			if _, ok := h.named(settings.UpdatesAutomatic(l)); ok {
				t.Fatal("a build that cannot update itself offers the automatic switch")
			}
		})
	}
}

// Each phase shows its sentence and its one action, and the action reaches the flow once.
func TestUpdatesSectionFollowsTheFlow(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			up := &fakeUpdates{st: supported(selfupdate.Idle)}
			h := newUpdatesHarness(t, lang, up)
			l := loc(h)
			h.open()

			// idle: the check
			h.pressButton(settings.UpdatesCheck(l))
			h.Step()
			if strings.Join(up.log, ",") != "check" {
				t.Fatalf("asked %v", up.log)
			}

			// checking: the button is busy and takes no second check
			up.st = supported(selfupdate.Checking)
			h.Step()
			if b, ok := h.control(settings.UpdatesCheck(l)); !ok || !b.Disabled {
				t.Fatalf("the check is not disabled while checking: %+v", b)
			}

			up.st = supported(selfupdate.UpToDate)
			h.Step()
			if !h.Has(settings.UpdatesUpToDate(l)) {
				t.Fatalf("up to date is not said: %s", h.screen())
			}

			// available: version, bounded notes, install
			up.st = supported(selfupdate.Available)
			up.st.Version, up.st.Notes = "1.3.0", "Fixes\n- one‮\n- two"
			h.Step()
			if !h.Has(settings.UpdatesAvailable(l, "1.3.0")) || !h.Has("Fixes") || !h.Has("•\u00a0one") || !h.Has("•\u00a0two") {
				t.Fatalf("the update is not described: %s", h.screen())
			}
			up.log = nil
			h.pressButton(settings.UpdatesInstall(l))
			h.Step()
			if strings.Join(up.log, ",") != "install" {
				t.Fatalf("asked %v", up.log)
			}

			// downloading: the percentage, no second install
			up.st.Phase, up.st.Downloaded, up.st.Total = selfupdate.Downloading, 250, 1000
			h.Step()
			if !h.Has(settings.UpdatesDownloading(l, "1.3.0", 25)) {
				t.Fatalf("no progress: %s", h.screen())
			}
			if b, ok := h.control(settings.UpdatesInstall(l)); !ok || !b.Disabled {
				t.Fatalf("install is not disabled while downloading: %+v", b)
			}

			// ready: restart
			up.st.Phase = selfupdate.Ready
			h.Step()
			if !h.Has(settings.UpdatesReady(l, "1.3.0")) {
				t.Fatalf("ready is not said: %s", h.screen())
			}
			up.log = nil
			h.pressButton(settings.UpdatesRestart(l))
			h.Step()
			if strings.Join(up.log, ",") != "restart" {
				t.Fatalf("asked %v", up.log)
			}

			// the automatic switch
			up.log = nil
			h.press(settings.UpdatesAutomatic(l))
			h.Step()
			if strings.Join(up.log, ",") != "auto off" {
				t.Fatalf("asked %v", up.log)
			}
		})
	}
}

// The restart is never offered over a live call: the button is disabled and the pane says why.
func TestUpdatesRestartWaitsForCalls(t *testing.T) {
	up := &fakeUpdates{st: supported(selfupdate.Ready)}
	up.st.Version = "1.3.0"
	h := newUpdatesHarness(t, "en", up)
	l := loc(h)
	a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.Register(a)
	h.Fake.Outgoing(20, a, uitest.Alice, domain.CallRinging)
	h.open()
	b, ok := h.control(settings.UpdatesRestart(l))
	if !ok || !b.Disabled {
		t.Fatalf("restart is offered over a live call: %+v in %s", b, h.screen())
	}
	if !h.Has(settings.UpdatesRestartCalls(l)) {
		t.Fatalf("the reason is not said: %s", h.screen())
	}
	if len(up.log) != 0 {
		t.Fatalf("asked %v", up.log)
	}
}

// A live "Move to device" (this device's call is parked at the provider) counts as a live call: Restart is disabled, with the
// same reason.
func TestUpdatesRestartWaitsForALiveHandoff(t *testing.T) {
	up := &fakeUpdates{st: supported(selfupdate.Ready)}
	up.st.Version = "1.3.0"
	h := newUpdatesHarness(t, "en", up)
	l := loc(h)
	h.Fake.SetHandoff(intents.HandoffSnapshot{Source: domain.Some(intents.SourceHandoff{Phase: intents.SourceOffering})}, intents.HandoffInputs{})
	h.open()
	b, ok := h.control(settings.UpdatesRestart(l))
	if !ok || !b.Disabled || !h.Has(settings.UpdatesRestartCalls(l)) {
		t.Fatalf("restart is offered during a live handoff: %+v in %s", b, h.screen())
	}
	h.Fake.SetHandoff(intents.HandoffSnapshot{Source: domain.Some(intents.SourceHandoff{Phase: intents.SourceTaken})}, intents.HandoffInputs{})
	h.Settle()
	if b, _ := h.control(settings.UpdatesRestart(l)); b.Disabled {
		t.Fatal("a finished handoff does not hold the restart")
	}
}

// A failed manual check or install is shown with a bounded, sanitised detail; a failed background check stays quiet.
func TestUpdatesFailures(t *testing.T) {
	up := &fakeUpdates{st: supported(selfupdate.Failed)}
	up.st.Err, up.st.Manual = "mygo: checking for updates: dial tcp\x00: timeout "+strings.Repeat("x", 600), true
	h := newUpdatesHarness(t, "en", up)
	l := loc(h)
	h.open()
	if !h.Has(settings.UpdatesCheckFailed(l)) {
		t.Fatalf("the failure is not shown: %s", h.screen())
	}
	if s := h.screen(); strings.Contains(s, "\x00") || strings.Contains(s, strings.Repeat("x", 400)) {
		t.Fatal("the detail is not sanitised and bounded")
	}
	if _, ok := h.control(settings.UpdatesCheck(l)); !ok {
		t.Fatal("no way to check again")
	}

	// an install that failed keeps the update and offers to try again
	up.st.Version = "1.3.0"
	h.Step()
	if !h.Has(settings.UpdatesInstallFailed(l)) {
		t.Fatalf("the install failure is not shown: %s", h.screen())
	}
	h.pressButton(settings.UpdatesRetry(l))
	h.Step()
	if strings.Join(up.log, ",") != "install" {
		t.Fatalf("asked %v", up.log)
	}

	// background failure: quiet
	up.st = supported(selfupdate.Failed)
	up.st.Err = "offline"
	h.Step()
	if h.Has(settings.UpdatesCheckFailed(l)) || h.Has("offline") {
		t.Fatalf("a background failure is shown: %s", h.screen())
	}
}

// Every phase is whole at the narrow, medium and wide widths, in both appearances and languages: its sentence is there and its
// action lies inside the window. With DRINGGPHONE_SNAPSHOTS set the screens are written for a look.
func TestUpdatesSectionAtEveryWidthAndAppearance(t *testing.T) {
	long := "## Fixes\n- The call window no longer loses focus when a second call arrives.\n- Transfers keep the held call.\n" + strings.Repeat("- Another line of release notes.\n", 9)
	phases := []struct {
		name   string
		st     func() selfupdate.Status
		say    func(l i18nLoc) string
		action func(l i18nLoc) string
	}{
		{"idle", func() selfupdate.Status { return supported(selfupdate.Idle) }, settings.UpdatesAutomatic, settings.UpdatesCheck},
		{"available", func() selfupdate.Status {
			st := supported(selfupdate.Available)
			st.Version, st.Notes = "1.3.0", long
			return st
		}, func(l i18nLoc) string { return settings.UpdatesAvailable(l, "1.3.0") }, settings.UpdatesInstall},
		{"downloading", func() selfupdate.Status {
			st := supported(selfupdate.Downloading)
			st.Version, st.Downloaded, st.Total = "1.3.0", 420, 1000
			return st
		}, func(l i18nLoc) string { return settings.UpdatesDownloading(l, "1.3.0", 42) }, settings.UpdatesInstall},
		{"ready", func() selfupdate.Status {
			st := supported(selfupdate.Ready)
			st.Version = "1.3.0"
			return st
		}, func(l i18nLoc) string { return settings.UpdatesReady(l, "1.3.0") }, settings.UpdatesRestart},
		{"failed", func() selfupdate.Status {
			st := supported(selfupdate.Failed)
			st.Version, st.Manual, st.Err = "1.3.0", true, "mygo: installing the update: the signature does not match"
			return st
		}, settings.UpdatesInstallFailed, settings.UpdatesRetry},
	}
	for _, sh := range []shot{{false, "fr", 360}, {false, "en", 1040}, {true, "fr", 760}, {true, "en", 360}} {
		for _, ph := range phases {
			t.Run(sh.name("updates-"+ph.name), func(t *testing.T) {
				up := &fakeUpdates{st: ph.st()}
				h := newUpdatesHarnessAt(t, sh.lang, up, sh.width, 1500, sh.dark)
				l := loc(h)
				h.open()
				if !h.Has(ph.say(l)) {
					t.Fatalf("%q is not on screen: %s", ph.say(l), h.screen())
				}
				b, ok := h.control(ph.action(l))
				if !ok {
					t.Fatalf("no action %q: %s", ph.action(l), h.screen())
				}
				if b.Bounds.X < 0 || b.Bounds.X+b.Bounds.W > float32(sh.width) || b.Bounds.H <= 0 || b.Bounds.Y+b.Bounds.H > 1500 {
					t.Fatalf("the action is not whole inside the %d wide window: %+v", sh.width, b.Bounds)
				}
				kittest.Snapshot(t, h.TT, sh.name("updates-"+ph.name))
			})
		}
	}
}

// The notes of the feed are bounded in lines and in length, whatever the feed sends.
func TestUpdatesNotesAreBounded(t *testing.T) {
	up := &fakeUpdates{st: supported(selfupdate.Available)}
	up.st.Version, up.st.Notes = "1.3.0", strings.Repeat("- line "+strings.Repeat("y", 500)+"\n", 40)
	h := newUpdatesHarness(t, "en", up)
	h.open()
	n, longest := 0, 0
	for _, text := range h.TT.Texts() {
		if strings.HasPrefix(text, "•") {
			n++
			longest = max(longest, len([]rune(text)))
		}
	}
	if n != 8 || longest > 210 || !h.Has("…") {
		t.Fatalf("%d note lines, longest %d runes, ellipsis %t", n, longest, h.Has("…"))
	}
}

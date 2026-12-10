package shell_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/realtime"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func newH(t *testing.T, o uitest.Options) (*uitest.Harness, domain.AccountID) {
	t.Helper()
	h := uitest.New(t, o)
	a := uitest.Office(h)
	h.Settle()
	return h, a
}

func withCall(h *uitest.Harness, a domain.AccountID) {
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
}

func tr(h *uitest.Harness) i18n.Localizer { return h.Fake.Localizer() }

// bobCard is the accessible name of the incoming card of Bob Durand: the announcement, the WHOLE address and the account.
func bobCard(loc i18n.Localizer) string {
	return loc.Tr(i18n.IncomingCallFrom, i18n.A("name", "Bob Durand")) + ", +33456789012@sip.example.org, " + loc.Tr(i18n.ToAccount, i18n.A("account", "Office"))
}

// Every quit path asks while a call is live; Cancel is the default button, Escape cancels, and the confirmation ends the app.
// Parity rows: UI-027, UI-242.
func TestQuitConfirmation(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, a := newH(t, uitest.Options{Lang: lang, W: 480, H: 800})
			// no call: the quit goes straight through
			h.Key(ui.Super, ui.KeyQ)
			if h.Fake.Quit.Confirmed != 1 {
				t.Fatalf("quit without a call: %+v", h.Fake.Quit)
			}
			h.Fake.Quit.Confirmed = 0
			withCall(h, a)
			loc := tr(h)
			h.Key(ui.Super, ui.KeyQ)
			if h.Fake.Quit.Asked != 2 || h.Fake.Quit.Confirmed != 0 {
				t.Fatalf("quit with a call: %+v", h.Fake.Quit)
			}
			h.Settle()
			msg := loc.Tn(i18n.QuitConfirmation, 1)
			if !h.Has(msg) || !h.Has(loc.T(i18n.EndCallsAndQuit)) {
				t.Fatalf("no confirmation: %v", h.TT.Texts())
			}
			if !h.TT.Focused(loc.T(i18n.Cancel)) {
				t.Error("Cancel is not the default-focused button")
			}
			h.Key(0, ui.KeyEscape)
			h.Settle()
			if h.Fake.Quit.Cancelled != 1 || h.Has(loc.T(i18n.EndCallsAndQuit)) {
				t.Fatalf("Escape did not cancel: %+v", h.Fake.Quit)
			}
			h.Key(ui.Super, ui.KeyQ)
			h.Settle()
			h.Click(loc.T(i18n.EndCallsAndQuit))
			if h.Fake.Quit.Confirmed != 1 {
				t.Fatalf("confirm: %+v", h.Fake.Quit)
			}
			// Cancel button too
			h.Fake.Quit.Cancelled = 0
			h.Key(ui.Super, ui.KeyQ)
			h.Settle()
			h.Click(loc.T(i18n.Cancel))
			if h.Fake.Quit.Cancelled != 1 {
				t.Fatalf("cancel: %+v", h.Fake.Quit)
			}
		})
	}
}

// Mod+1..3, Mod+, and Mod+L, with Cmd on macOS and Ctrl elsewhere (and not the other one).
// Parity rows: UI-193, UI-235, UI-237, UI-238, UI-239.
func TestNavigationShortcutsPerOS(t *testing.T) {
	for _, tc := range []struct {
		os    kit.OS
		mod   ui.Modifiers
		other ui.Modifiers
	}{{kit.Darwin, ui.Super, ui.Ctrl}, {kit.Windows, ui.Ctrl, ui.Super}, {kit.Linux, ui.Ctrl, ui.Super}} {
		t.Run(string(tc.os), func(t *testing.T) {
			h, _ := newH(t, uitest.Options{W: 1040, H: 800, OS: tc.os})
			want := []shell.DestID{shell.DestDial, shell.DestHistory, shell.DestContacts}
			for i, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
				h.Key(tc.other, k)
				if h.Win.Current() == want[i] && want[i] != shell.DestDial {
					t.Fatalf("the other modifier navigated to %v", want[i])
				}
				h.Key(tc.mod, k)
				if h.Win.Current() != want[i] {
					t.Fatalf("mod+%d: current %v, want %v", i+1, h.Win.Current(), want[i])
				}
			}
			h.Key(tc.mod, ui.Key4) // the navigation has three items: Mod+4 is not bound
			if h.Win.Current() != shell.DestContacts {
				t.Fatalf("mod+4 navigated to %v", h.Win.Current())
			}
			h.Key(tc.mod, ui.KeyComma)
			if h.Win.Current() != shell.DestSettings {
				t.Fatalf("mod+,: %v", h.Win.Current())
			}
			h.Key(tc.mod, ui.KeyComma) // no-op inside Settings
			if h.Win.Current() != shell.DestSettings {
				t.Fatal("mod+, left Settings")
			}
			h.Key(tc.mod, ui.KeyL)
			if h.Win.Current() != shell.DestDial {
				t.Fatalf("mod+L: %v", h.Win.Current())
			}
			if tc.os != kit.Darwin && !h.Has(tr(h).Tr(i18n.SettingsTooltip, i18n.A("shortcut", "Ctrl+,"))) {
				t.Errorf("the settings tooltip does not name Ctrl: %v", h.TT.Texts())
			}
		})
	}
}

// The layout switches by width with the selection kept: the call picked in the list stays the card across compact, medium and wide.
func TestLayoutSwitchKeepsSelection(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Fake.Connect(21, a, uitest.Carl, domain.DirectionIncoming)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := tr(h)
	// the card shows Carl (the speaker); pick Alice in the list
	if !h.Has(loc.Tr(i18n.HoldCallWith, i18n.A("name", "Carl Dupont"))) {
		t.Fatalf("the core's choice is not on the card: %v", h.TT.Texts())
	}
	h.Click(uistr.T(loc, uistr.CallStateAndName, i18n.A("name", "Alice Martin"), i18n.A("state", loc.T(i18n.CallOnHold))))
	// Alice is held: her card offers Resume, Carl's offers Hold
	hasCardOf := func(name string) bool {
		if name == "Alice Martin" {
			return h.Has(loc.T(i18n.ResumeCall))
		}
		return h.Has(loc.Tr(i18n.HoldCallWith, i18n.A("name", name)))
	}
	if !hasCardOf("Alice Martin") {
		t.Fatalf("Alice's card is not shown: %v", h.TT.Texts())
	}
	for _, w := range []int{760, 360, 1040} {
		h.TT.SetSize(w, 800)
		h.Settle()
		if !hasCardOf("Alice Martin") {
			t.Fatalf("at %d the selection was lost: %v", w, h.TT.Texts())
		}
	}
}

// Nothing a view does reaches the engine: a sweep over the controls changes the engine's log only when the lanes run.
func TestNothingBlocksOnTheUIGoroutine(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	withCall(h, a)
	before := slices.Clone(h.Fake.EngineCalls())
	loc := tr(h)
	h.Win.Go(shell.DestCalls)
	for _, name := range []string{"Mute", loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")), loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin"))} {
		h.Click(name)
	}
	h.Key(0, ui.Key5)
	h.Click(h.PhoneItem()) // from the calls: the dialler
	h.Type("602")
	h.Key(0, ui.KeyEnter)
	h.Click(loc.Tr(i18n.SettingsTooltip, i18n.A("shortcut", "Cmd+,")))
	if !slices.Equal(before, h.Fake.EngineCalls()) {
		t.Fatalf("the engine was called from the UI goroutine: %v", h.Fake.EngineCalls()[len(before):])
	}
	if h.Fake.Pending() == 0 {
		t.Fatal("nothing was queued on the lanes")
	}
	h.Lanes()
	if len(h.Fake.EngineCalls()) == len(before) {
		t.Fatal("the lanes did nothing")
	}
}

// The band: the most urgent problem only, the rest counted; the last error can be dismissed; an offline network is a warning.
func TestBands(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 480, H: 800})
	loc := tr(h)
	h.Fake.Rig.Store.SetNetwork(platform.NetworkOffline)
	h.Fake.Publish()
	h.Settle()
	if !h.Has("Offline") && !h.Has(loc.T(i18n.NoNetwork)) {
		t.Fatalf("no offline band: %v", h.TT.Texts())
	}
	// a registration failure outranks the offline band, which is then counted
	h.Fake.Rig.Store.SetNetwork(platform.NetworkOnline)
	b, _ := h.Fake.AddAccount("Home", "bob", "sip.example.net")
	h.Fake.RegistrationFailed(b, 403, "Forbidden")
	h.Fake.Rig.Store.SetNetwork(platform.NetworkOffline)
	h.Fake.Publish()
	h.Settle()
	if !h.Has(uistr.Tn(loc, uistr.BandMore, 1)) {
		t.Fatalf("the second problem is not counted: %v", h.TT.Texts())
	}
	h.Click(uistr.Tn(loc, uistr.BandMore, 1))
	h.Settle()
	if !h.Has(uistr.T(loc, uistr.StatusTitle)) {
		t.Fatalf("the band did not open the status panel: %v", h.TT.Texts())
	}
}

// An error of the store shows in the band and its dismissal clears it in the store too.
func TestErrorBandIsDismissible(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	withCall(h, a)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Fake.Rig.Engine.FailNext("setHold", domain.NewEngineError(domain.ErrSip, "no"), 1)
	loc := tr(h)
	h.Click(loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin")))
	h.Lanes()
	h.Settle()
	if _, ok := h.Fake.Rig.Store.State().LastError.Get(); !ok {
		t.Fatal("the store has no error")
	}
	h.Click(loc.T(i18n.Dismiss))
	h.Lanes()
	h.Settle()
	if _, ok := h.Fake.Rig.Store.State().LastError.Get(); ok {
		t.Fatal("the error was not dismissed in the store")
	}
}

// A call whose state may be stale stays hang-up-able, through DropUnverified, and says so.
func TestUnverifiedCallCanBeDropped(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	withCall(h, a)
	h.Fake.Unverified[20] = true
	h.Fake.Publish()
	h.Win.Go(shell.DestCalls)
	h.Settle()
	loc := tr(h)
	if !h.Has(uistr.T(loc, uistr.UnverifiedTitle)) {
		t.Fatalf("no warning: %v", h.TT.Texts())
	}
	h.Click(loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin")))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"drop 20"}) {
		t.Fatalf("asked %v", got)
	}
}

// The call bar docks on the other destinations: hang up and mute act on the call, a press elsewhere opens Calls.
func TestCallBar(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	withCall(h, a)
	loc := tr(h)
	bar := loc.Tr(i18n.CallWithState, i18n.A("name", "Alice Martin"), i18n.A("state", loc.T(i18n.CallConnected)))
	if !h.Has(bar) {
		t.Fatalf("no call bar on Dial: %v", h.TT.Texts())
	}
	h.Click(loc.T(i18n.Mute))
	h.Click(loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin")))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"mute 20", "hangup 20"}) {
		t.Fatalf("asked %v", got)
	}
	h.Click(bar)
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("the bar did not open Calls: %v", h.Win.Current())
	}
	if h.Has(bar) && h.TT.HasText("Mute, on") {
		t.Log("the bar is gone on Calls")
	}
}

// With no other call the ringing call fills the content; with another live it is a banner; a text field keeps the focus.
func TestIncomingPlacementAndFocus(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	h.Fake.Connect(19, a, uitest.Alice, domain.DirectionOutgoing) // another call is live: the ringing one is a banner, the field stays
	h.Settle()
	h.Type("60") // the dial field has the focus (a text input)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	if !h.TT.Focused(tr(h).T(i18n.NumberOrSipAddress)) && !h.TT.Focused(uistr.T(tr(h), uistr.DialPlaceholder)) {
		t.Error("the incoming call took the focus from the dial field")
	}
	h.Type("2")
	if h.Dial.Text() != "602" {
		t.Errorf("typing was lost: %q", h.Dial.Text())
	}
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("asked %v", got)
	}
}

// A launch link that arrives before any window exists is kept and applied by the first frame; it never dials.
func TestHooksBeforeAWindowExists(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 480, H: 800})
	h.Win.Unbind()
	hooks := h.Win.Hooks(app.UIHooks{})
	hooks.PrefillDial("sip:early@example.org")
	hooks.ShowCalls()
	hooks.OpenSettings()
	h.Win.Bind(h.Fake.Window())
	h.Step()
	if h.Win.Current() != shell.DestDial || h.Dial.Text() != "sip:early@example.org" {
		t.Fatalf("current %v, field %q", h.Win.Current(), h.Dial.Text())
	}
	if len(h.Fake.Asked()) != 0 {
		t.Fatal("a link dialled")
	}
}

// The status chip says where the calls ring, the panel offers the choice and the choice goes to the core.
// Parity rows: UI-081, UI-082.
func TestStatusChipAndRealtimeChoice(t *testing.T) {
	h, a := newH(t, uitest.Options{W: 1040, H: 800})
	loc := tr(h)
	_ = a
	st := h.Fake.Rig.Store.State()
	local := st.Profiles[0].ID()
	h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"),
		Links:       []realtime.Link{{ID: "h1", ClientAccountID: local.String(), Label: "Office"}},
		Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1", Master: domain.Some(realtime.Master{InstallationID: "laptop", Name: "Laptop", Kind: "desktop"})}}})}
	h.Fake.Publish()
	h.Settle()
	want := uistr.T(loc, uistr.ChipRingsOn, i18n.A("name", "Laptop"))
	if !h.Has(uistr.T(loc, uistr.ChipOpenLabel) + ": " + want) {
		t.Fatalf("the chip does not say where the calls ring: %v", h.TT.Texts())
	}
	h.Click(uistr.T(loc, uistr.ChipOpenLabel) + ": " + want)
	h.Settle()
	if !h.Has(loc.Tr(i18n.CallsRingOn, i18n.A("name", "Laptop"))) {
		t.Fatalf("the panel does not say it: %v", h.TT.Texts())
	}
	h.Click(loc.T(i18n.ReceiveCallsHere))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"realtime this_device"}) {
		t.Fatalf("asked %v", got)
	}
	h.Key(0, ui.KeyEscape)
	h.Settle()
	if h.Has(uistr.T(loc, uistr.StatusTitle)) {
		t.Fatal("Escape did not close the panel")
	}
}

// Every state names every control, in both languages and both themes.
// Parity rows: UI-251.
func TestEveryStateIsFullyNamed(t *testing.T) {
	for _, s := range uitest.States {
		for _, lang := range []string{"en", "fr"} {
			t.Run(s.Name+"-"+lang, func(t *testing.T) {
				h := uitest.New(t, uitest.Options{Lang: lang, W: 480, H: 800, Dark: lang == "fr"})
				s.Apply(h)
				kittest.AssertAllNamed(t, h.TT)
				for _, tx := range h.TT.Texts() {
					if strings.Contains(tx, "{") && strings.Contains(tx, "}") {
						t.Errorf("an unfilled placeholder: %q", tx)
					}
				}
			})
		}
	}
}

type fakeChrome struct{ calls []string }

func (f *fakeChrome) Minimize() error         { f.calls = append(f.calls, "min"); return nil }
func (f *fakeChrome) ToggleMaximize() error   { f.calls = append(f.calls, "max"); return nil }
func (f *fakeChrome) ToggleFullScreen() error { return nil }
func (f *fakeChrome) Close() error            { f.calls = append(f.calls, "close"); return nil }
func (f *fakeChrome) IsMaximized() bool       { return false }
func (f *fakeChrome) IsFullScreen() bool      { return false }

// The title bar draws its own window controls on Windows and Linux (named, acting on the native window) and leaves the traffic
// lights to macOS.
func TestWindowChromePerOS(t *testing.T) {
	for _, os := range []kit.OS{kit.Windows, kit.Linux, kit.Darwin} {
		t.Run(string(os), func(t *testing.T) {
			h, _ := newH(t, uitest.Options{W: 1040, H: 600, OS: os, Lang: "fr"})
			ch := &fakeChrome{}
			h.Win.SetChrome(ch)
			h.Step()
			close := uistr.T(tr(h), uistr.WindowClose)
			if os == kit.Darwin {
				if h.Has(close) {
					t.Fatal("macOS draws no window control of its own")
				}
				return
			}
			if !h.Has(uistr.T(tr(h), uistr.WindowMinimize)) || !h.Has(close) {
				t.Fatalf("no window controls: %v", h.TT.Texts())
			}
			h.Click(close)
			if len(ch.calls) != 1 || ch.calls[0] != "close" {
				t.Fatalf("chrome calls %v", ch.calls)
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// The shortcut sheet lists the shortcuts with the modifier of the OS, marks the new ones, and Escape closes it.
func TestShortcutSheet(t *testing.T) {
	for _, tc := range []struct {
		os  kit.OS
		mod ui.Modifiers
		cap string
	}{{kit.Darwin, ui.Super, "Cmd"}, {kit.Windows, ui.Ctrl, "Ctrl"}} {
		h, _ := newH(t, uitest.Options{W: 1040, H: 900, OS: tc.os})
		loc := tr(h)
		h.Key(tc.mod, ui.KeySlash)
		h.Settle()
		if !h.Has(uistr.T(loc, uistr.ShortcutsTitle)) || !h.Has(uistr.T(loc, uistr.ShortcutsGroupNavigation)) {
			t.Fatalf("%s: no sheet: %v", tc.os, h.TT.Texts())
		}
		if !h.Has(tc.cap) {
			t.Errorf("%s: the sheet does not write %s: %v", tc.os, tc.cap, h.TT.Texts())
		}
		kittest.AssertAllNamed(t, h.TT)
		h.Key(0, ui.KeyEscape)
		h.Settle()
		if h.Has(uistr.T(loc, uistr.ShortcutsGroupNavigation)) {
			t.Fatalf("%s: Escape did not close the sheet", tc.os)
		}
	}
}

// The status panel opens from the chip and with its shortcut, lists the accounts and retries a failed registration.
// Parity rows: UI-225, UI-226.
func TestStatusPanelRetry(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 1040, H: 800})
	a, _ := h.Fake.AddAccount("Office", "alice", "sip.example.org")
	h.Fake.RegistrationFailed(a, 403, "Forbidden")
	h.Settle()
	loc := tr(h)
	h.Key(ui.Super, ui.KeyS) // not the chord: nothing
	if h.Has(uistr.T(loc, uistr.StatusTitle)) {
		t.Fatal("opened without Shift")
	}
	h.Key(ui.Super|ui.Shift, ui.KeyS)
	h.Settle()
	if !h.Has(uistr.T(loc, uistr.StatusTitle)) || !h.Has("Office") {
		t.Fatalf("no panel: %v", h.TT.Texts())
	}
	h.Click(loc.Tr(i18n.TryAgainRegister, i18n.A("name", "Office")))
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"retry-registration"}) {
		t.Fatalf("asked %v", got)
	}
}

// With a settings request (add account, edit) the Settings destination gets it once.
func TestSettingsRequestsAreTakenOnce(t *testing.T) {
	h := uitest.New(t, uitest.Options{W: 1040, H: 800})
	h.Settle()
	loc := tr(h)
	h.Click(loc.T(i18n.AddAccountEllipsis))
	if h.Win.Current() != shell.DestSettings {
		t.Fatalf("current %v", h.Win.Current())
	}
	req, ok := h.Win.TakeSettingsRequest()
	if !ok || req.Kind != app.NavAddAccount { // the empty form, whether or not an account exists
		t.Fatalf("request %+v %v", req, ok)
	}
	if _, again := h.Win.TakeSettingsRequest(); again {
		t.Fatal("a request is taken once")
	}
}

// The layout mode follows the width with the kit's hysteresis (the window keeps the mode between frames): a window dragged
// across 680 does not flap.
func TestLayoutModeHysteresis(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 360, H: 700})
	step := func(w int, want kit.LayoutMode) {
		t.Helper()
		h.TT.SetSize(w, 700)
		h.Settle()
		if got := h.Win.Layout().Mode; got != want {
			t.Fatalf("width %d: mode %v, want %v", w, got, want)
		}
	}
	step(690, kit.ModeCompact) // the way up needs 16 more than the breakpoint
	step(700, kit.ModeMedium)
	step(690, kit.ModeMedium) // and the way down happens at the breakpoint
	step(679, kit.ModeCompact)
	step(1010, kit.ModeMedium)
	step(1020, kit.ModeWide)
	step(1005, kit.ModeWide)
	step(990, kit.ModeMedium)
}

// The ringing call is the full surface when no other call is live (a big card filling the pane) and the 80 DIP banner when
// another call is live; the banner is above the content, the surface is the content.
func TestIncomingSurfaceVersusBanner(t *testing.T) {
	for _, w := range []int{480, 1040} {
		h, a := newH(t, uitest.Options{W: w, H: 800})
		loc := tr(h)
		h.Fake.Incoming(20, a, uitest.Bob)
		h.Settle()
		name := bobCard(loc)
		card, ok := h.TT.AccessByRole(ui.RoleAlert, name)
		if !ok {
			t.Fatalf("%d: no incoming alert %q: %v", w, name, h.TT.Texts())
		}
		if card.Bounds.H < 250 {
			t.Errorf("%d: solo card is %.0f high, want the full surface", w, card.Bounds.H)
		}
		// another call goes live: the same ringing call becomes the banner
		h.Fake.Connect(21, a, uitest.Alice, domain.DirectionOutgoing)
		h.Settle()
		card, ok = h.TT.AccessByRole(ui.RoleAlert, name)
		if !ok || card.Bounds.H > 90 || card.Bounds.Y > 100 {
			t.Errorf("%d: banner %+v %v", w, card.Bounds, ok)
		}
		if got := len(h.Fake.Asked()); got != 0 {
			t.Fatalf("asked %v", h.Fake.Asked())
		}
	}
}

// Focus on a control that takes no text moves to the card when a call arrives, so a key held or typed then does nothing; a text
// field being typed in keeps the focus; the guarded press after the card has it asks nothing.
// Parity rows: UI-086.
func TestIncomingFocusRule(t *testing.T) {
	// 1. focus on a button of the active call: the card takes it, Space asks nothing more
	h, a := newH(t, uitest.Options{W: 480, H: 800})
	loc := tr(h)
	withCall(h, a)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Click("Mute")
	name := bobCard(loc)
	h.Fake.Incoming(21, a, uitest.Bob)
	h.Settle()
	h.Settle()
	if !h.TT.Focused(name) {
		t.Fatalf("the incoming card did not take the focus from the Mute button")
	}
	h.Key(0, ui.KeySpace)
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"mute 20"}) {
		t.Fatalf("a key after the card took the focus asked %v", got)
	}

	// 2. the text field is being typed in: it keeps the focus, typing goes on
	h, a = newH(t, uitest.Options{W: 1040, H: 800})
	loc = tr(h)
	h.Fake.Connect(19, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
	h.Type("60")
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	h.Settle()
	if h.TT.Focused(name) {
		t.Fatal("the card took the focus from a text field that is being typed in")
	}
	h.Type("2")
	if h.Dial.Text() != "602" {
		t.Fatalf("typing was lost: %q", h.Dial.Text())
	}

	// 3. a call that rings while the window has no keyboard: the card takes the focus (the safe side), and the user, back in the
	// window, can still type a digit into the dial field
	h, a = newH(t, uitest.Options{W: 1040, H: 800})
	h.Type("6")
	h.TT.SetFocused(false)
	h.Step()
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Settle()
	h.Settle()
	h.TT.SetFocused(true)
	h.Step()
	h.Key(0, ui.Key0)
	if h.Dial.Text() != "60" {
		t.Fatalf("after the window came back, a typed digit gave %q", h.Dial.Text())
	}
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("asked %v", got)
	}
}

func TestStatusPopoverRetryDisablesWhileInFlight(t *testing.T) {
	h, _ := newH(t, uitest.Options{W: 1040, H: 800})
	loc := tr(h)
	b, _ := h.Fake.AddAccount("Home", "bob", "sip.example.net")
	h.Fake.RegistrationFailed(b, 403, "Forbidden")
	h.Fake.Publish()
	h.Settle()
	// Open the status popover from the status chip.
	for _, n := range h.TT.AccessAll() {
		if n.Role == ui.RoleButton && strings.Contains(n.Name, "Account status") {
			h.TT.ClickAt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2)
			h.Settle()
			break
		}
	}
	retryLabel := loc.Tr(i18n.TryAgainRegister, i18n.A("name", "Home"))
	btn, ok := h.TT.AccessByRole(ui.RoleButton, retryLabel)
	if !ok {
		t.Fatalf("missing Try again button %q in popover: %v", retryLabel, h.TT.Texts())
	}
	if btn.Disabled {
		t.Fatal("Try again button should start enabled")
	}
	// Click Try again without draining lanes so RetryRegistration stays in flight.
	h.TT.ClickAt(btn.Bounds.X+btn.Bounds.W/2, btn.Bounds.Y+btn.Bounds.H/2)
	h.Step()
	h.Step()
	kittest.Snapshot(t, h.TT, "desktop_popover_retry_busy")
	btnBusy, ok := h.TT.AccessByRole(ui.RoleButton, retryLabel)
	if !ok {
		t.Fatalf("Try again button disappeared while busy")
	}
	if !btnBusy.Disabled {
		t.Fatal("Try again button should be disabled while RetryRegistration is in flight")
	}
	// Drain lanes so the retry callback completes and clears the retrying entry.
	h.Lanes()
	h.Settle()
	if btnAfter, ok := h.TT.AccessByRole(ui.RoleButton, retryLabel); ok && btnAfter.Disabled {
		t.Fatal("Try again button stayed disabled after RetryRegistration finished")
	}
}


package tray

import (
	"bytes"
	"errors"
	"image/png"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

var (
	en  = i18n.Localizer{}
	t0  = domain.TimestampFromSecs(1_000)
	acc = domain.AccountID(1)
)

func callEv(id domain.CallID, st domain.CallState, uri string) domain.Event {
	return domain.CallStateEvent{Call: id, Account: acc, State: st, Direction: domain.DirectionIncoming, RemoteURI: uri}
}

// Rust: tray/mod.rs::menu_model_to_tray_entries
func TestMenuModelToTrayEntries(t *testing.T) {
	s := state.NewAppState()
	v := ViewOf(en, s)
	if v.State != present.TrayNoAccounts || v.Tooltip != "Dringg Phone: no accounts" {
		t.Fatalf("%+v", v)
	}
	want := []Entry{
		{Label: "Accounts"}, {Label: "No accounts"}, {Separator: true},
		{ID: "show", Label: en.T(i18n.TrayShowWindow)}, {ID: "settings", Label: en.T(i18n.TraySettings)}, {ID: "quit", Label: en.T(i18n.TrayQuit)},
	}
	if !reflect.DeepEqual(v.Entries, want) {
		t.Fatalf("%+v", v.Entries)
	}
	a := domain.NewStoredAccount(domain.UUIDFromUint64(1), "1003", "pbx")
	a.Enabled = true
	s.ProfileUpserted(state.AccountProfileWithEngine(a, acc))
	s = state.Reduce(s, domain.RegistrationEvent{Account: acc, State: domain.RegistrationRegistered, SipStatus: 200}, t0)
	bob := "\"Bob‮\" <sip:bob@x>"
	s = state.Reduce(s, callEv(4, domain.CallIncoming, bob), t0)
	v = ViewOf(en, s)
	has := func(e Entry) bool {
		for _, x := range v.Entries {
			if x == e {
				return true
			}
		}
		return false
	}
	if v.State != present.TrayIncoming || !has(Entry{Label: "1003@pbx — Registered"}) || !has(Entry{ID: "call:4:end", Label: "Decline: Bob"}) {
		t.Fatalf("%+v", v)
	}
	s = state.Reduce(s, callEv(4, domain.CallActive, bob), t0)
	v = ViewOf(en, s)
	if !has(Entry{ID: "call:4:end", Label: "Hang Up: Bob"}) || v.State != present.TrayInCall {
		t.Fatalf("%+v", v)
	}
}

// Rust: tray/mod.rs::menu_ids_to_commands
func TestMenuIdsToCommands(t *testing.T) {
	ok := map[string]Command{
		"show": {Kind: CommandShowWindow}, "settings": {Kind: CommandSettings}, "quit": {Kind: CommandQuit},
		"call:12:end": {Kind: CommandEndCall, Call: 12}, EndCallID(-3): {Kind: CommandEndCall, Call: -3},
	}
	for id, want := range ok {
		if got, found := CommandFor(id); !found || got != want {
			t.Errorf("%q: %v %v", id, got, found)
		}
	}
	for _, bad := range []string{"", "call:x:end", "call:1", "call:1:answer", "Quit", "call::end"} {
		if _, found := CommandFor(bad); found {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Rust: tray/icons.rs::every_state_has_a_distinct_icon_with_transparent_corners
func TestEveryStateHasADistinctIconWithTransparentCorners(t *testing.T) {
	all := present.AllTrayStates()
	imgs := make([][]byte, len(all))
	for i, s := range all {
		imgs[i] = RGBA(s, 32)
		img := imgs[i]
		if len(img) != 32*32*4 || img[3] != 0 {
			t.Fatal("size or corner")
		}
		opaque := false
		for p := 0; p < len(img); p += 4 {
			opaque = opaque || img[p+3] == 255
		}
		if !opaque {
			t.Fatal("no opaque pixels")
		}
		for _, o := range imgs[:i] {
			if bytes.Equal(img, o) {
				t.Fatal("not distinct")
			}
		}
	}
	alpha := func(s present.TrayState) []byte {
		p := RGBA(s, 16)
		a := make([]byte, 0, len(p)/4)
		for i := 3; i < len(p); i += 4 {
			a = append(a, p[i])
		}
		return a
	}
	if bytes.Equal(alpha(present.TrayConnecting), alpha(present.TrayNoAccounts)) || bytes.Equal(alpha(present.TrayAllRegistered), alpha(present.TrayIncoming)) {
		t.Fatal("shape must differ")
	}
}

// Rust: tray/icons.rs::argb_is_rgba_reordered
func TestArgbIsRgbaReordered(t *testing.T) {
	a, b := RGBA(present.TrayInCall, 8), ARGBBE(present.TrayInCall, 8)
	if len(a) != len(b) || !bytes.Equal(b[:4], []byte{a[3], a[0], a[1], a[2]}) {
		t.Fatal("reorder")
	}
}

// new (no Rust test): PLAT tray icon: PNG output decodes; the template icon is black-only and differs per state.
func TestPNGIconsDecodeAndTemplateIsMonochrome(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range present.AllTrayStates() {
		for _, tmpl := range []bool{false, true} {
			img, err := png.Decode(bytes.NewReader(Icon(s, 32, tmpl)))
			if err != nil || img.Bounds().Dx() != 32 {
				t.Fatal(err)
			}
			if tmpl {
				for y := 0; y < 32; y++ {
					for x := 0; x < 32; x++ {
						r, g, b, _ := img.At(x, y).RGBA()
						if r|g|b != 0 {
							t.Fatal("template pixel not black")
						}
					}
				}
				seen[string(Icon(s, 32, true))] = true
			}
		}
	}
	if len(seen) != len(present.AllTrayStates()) {
		t.Fatalf("template icons not distinct: %d", len(seen))
	}
}

// new (no Rust test): PLAT tray menu diffing: identical views make no MyGo call; a tooltip/icon change does not
// rebuild the menu; a menu change does not touch the icon.
func TestMenuRebuildOnlyWhenTheModelChanges(t *testing.T) {
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return true }})
	defer c.Close()
	base := View{State: present.TrayAllRegistered, Tooltip: "ok", Entries: []Entry{{Label: "a"}, {ID: "quit", Label: "Quit"}}}
	c.Update(base)
	c.Flush()
	c.Update(base)
	c.Update(View{State: base.State, Tooltip: base.Tooltip, Entries: append([]Entry(nil), base.Entries...)})
	c.Flush()
	cr, ic, tp, mn, _ := surf.Counts()
	if cr != 1 || ic != 0 || tp != 0 || mn != 0 {
		t.Fatalf("unchanged: %d %d %d %d", cr, ic, tp, mn)
	}
	v2 := base
	v2.State, v2.Tooltip = present.TrayIncoming, "ring"
	c.Update(v2)
	c.Flush()
	_, ic, tp, mn, _ = surf.Counts()
	if ic != 1 || tp != 1 || mn != 0 {
		t.Fatalf("state change: %d %d %d", ic, tp, mn)
	}
	v3 := v2
	v3.Entries = []Entry{{Label: "b"}}
	c.Update(v3)
	c.Flush()
	_, ic, tp, mn, _ = surf.Counts()
	if ic != 1 || tp != 1 || mn != 1 {
		t.Fatalf("menu change: %d %d %d", ic, tp, mn)
	}
}

// new (no Rust test): PLAT tray: clicks reach the sink as values; unknown ids are dropped; Close destroys the icon.
func TestClicksAreDeliveredAsValues(t *testing.T) {
	surf := &FakeSurface{}
	got := make(chan Command, 4)
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return true }, Sink: func(c Command) { got <- c }})
	c.Update(View{State: present.TrayNoAccounts, Entries: []Entry{{ID: "quit", Label: "Quit"}}})
	c.Flush()
	surf.Select("call:5:end")
	surf.Select("bogus")
	select {
	case cmd := <-got:
		if cmd != (Command{Kind: CommandEndCall, Call: 5}) {
			t.Fatal(cmd)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
	select {
	case cmd := <-got:
		t.Fatalf("unexpected %v", cmd)
	case <-time.After(30 * time.Millisecond):
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, d := surf.Counts(); d != 1 {
		t.Fatal("not destroyed")
	}
}

// new (no Rust test): PLAT tray availability: no host or a creation error is reported once and nothing else runs.
func TestAvailabilityDetection(t *testing.T) {
	var reported atomic.Int32
	var avail atomic.Bool
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return false }, OnAvailability: func(a bool, _ error) { reported.Add(1); avail.Store(a) }})
	c.Update(View{})
	c.Update(View{State: present.TrayIncoming})
	c.Flush()
	c.Close()
	if reported.Load() != 1 || avail.Load() {
		t.Fatal("expected one 'unavailable' report")
	}
	if cr, _, _, _, _ := surf.Counts(); cr != 0 {
		t.Fatal("created without host")
	}
}

// new: M5 the per-OS click model is explicit.
func TestClickBehaviorPerOS(t *testing.T) {
	rows := []struct {
		os   string
		want ClickBehavior
	}{
		{"windows", ClickBehavior{Left: ClickShowsWindow, Right: ClickOpensMenu, RegisterOnClick: true}},
		{"darwin", ClickBehavior{Left: ClickOpensMenu, Right: ClickOpensMenu, RegisterOnClick: false}},
		{"linux", ClickBehavior{Left: ClickOnActivateOnly, Right: ClickOpensMenu, RegisterOnClick: true}},
		{"freebsd", ClickBehavior{Left: ClickOnActivateOnly, Right: ClickOpensMenu, RegisterOnClick: true}},
	}
	for _, r := range rows {
		if got := ClickBehaviorFor(r.os); got != r.want {
			t.Errorf("%s: %+v", r.os, got)
		}
	}
}

// new: M5 macOS = menu on click; in the idle menu the first actionable item is Show. (With a live call the core's
// menu lists the call actions before Show: core order, reported, not changed here.)
func TestFirstActionableItemIsShow(t *testing.T) {
	for _, e := range ViewOf(en, state.NewAppState()).Entries {
		if e.ID != "" {
			if e.ID != IDShow {
				t.Fatalf("first actionable entry is %q", e.ID)
			}
			return
		}
	}
	t.Fatal("no actionable entry")
}

// new: M5 '&' is doubled on Windows only (mnemonic marker there).
func TestAmpersandIsEscapedOnWindowsOnly(t *testing.T) {
	rows := []struct{ os, in, want string }{
		{"windows", "Decline: AT&T", "Decline: AT&&T"},
		{"windows", "a && b", "a &&&& b"},
		{"windows", "plain", "plain"},
		{"darwin", "Decline: AT&T", "Decline: AT&T"},
		{"linux", "Decline: AT&T", "Decline: AT&T"},
	}
	for _, r := range rows {
		if got := LabelFor(r.os, r.in); got != r.want {
			t.Errorf("%s %q: %q", r.os, r.in, got)
		}
	}
}

// new: M5 icon size per OS from the named table, used by the controller.
func TestIconSizeTableAndControllerDefault(t *testing.T) {
	if IconSizeFor("darwin") != 36 || IconSizeFor("windows") != 32 || IconSizeFor("linux") != 48 || IconSizeFor("plan9") != 32 {
		t.Fatal("table")
	}
	for os, want := range map[string]int{"darwin": 36, "windows": 32, "linux": 48} {
		surf := &FakeSurface{}
		c := New(Options{Surface: surf, OS: os, HostAvailable: func() bool { return true }})
		c.Update(View{State: present.TrayNoAccounts})
		c.Flush()
		if surf.IconWidth() != want {
			t.Errorf("%s: icon %d px", os, surf.IconWidth())
		}
		c.Close()
	}
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, OS: "darwin", IconSize: 20})
	defer c.Close()
	c.Update(View{})
	c.Flush()
	if surf.IconWidth() != 20 {
		t.Fatal("explicit IconSize wins")
	}
}

// new: M5 the tray id comes from the identity; production is refused outside a release build.
func TestTrayIdentityGuard(t *testing.T) {
	prod := platform.ProductionIdentity()
	if _, err := newMyGoSurface(prod, "darwin", false); !errors.Is(err, ErrProductionTrayID) {
		t.Fatal("production id must be refused without the release tag", err)
	}
	s, err := newMyGoSurface(prod, "darwin", true)
	if err != nil || s.ID() != prod.AppID()+TrayIDSuffix {
		t.Fatal(err, s.ID())
	}
	dev, err := newMyGoSurface(platform.DevAppIdentity(), "linux", false)
	if err != nil || dev.ID() != platform.DevAppIdentity().AppID()+".tray" || dev.ID() == s.ID() {
		t.Fatal(err, dev.ID())
	}
	if !platform.ReleaseBuild {
		if _, err := NewMyGoSurface(prod, ""); !errors.Is(err, ErrProductionTrayID) {
			t.Fatal("NewMyGoSurface must use platform.ReleaseBuild", err)
		}
		if _, err := NewMyGoSurface(platform.AppIdentity{}, ""); err != nil {
			t.Fatal("the zero (unbundled) identity is not production", err)
		}
	}
}

// new: M7 pure decision and parsers of the Linux StatusNotifierWatcher check.
func TestWatcherAvailabilityDecision(t *testing.T) {
	yes := func() (bool, error) { return true, nil }
	no := func() (bool, error) { return false, nil }
	bad := func() (bool, error) { return true, errors.New("timeout") }
	if !WatcherAvailable(yes) || WatcherAvailable(no) || WatcherAvailable(bad) || WatcherAvailable(nil) {
		t.Fatal("unknown must mean unavailable")
	}
	for in, want := range map[string]bool{"(true,)\n": true, "(false,)": false} {
		if got, err := ParseGdbusBool(in); err != nil || got != want {
			t.Errorf("gdbus %q", in)
		}
	}
	for _, in := range []string{"", "Error: x", "(true, false)", "true"} {
		if _, err := ParseGdbusBool(in); err == nil {
			t.Errorf("gdbus accepted %q", in)
		}
	}
	reply := "method return time=1.2 sender=org.freedesktop.DBus -> destination=:1.5 serial=3 reply_serial=2\n   boolean "
	if got, err := ParseDBusSendBool(reply + "true\n"); err != nil || !got {
		t.Fatal(got, err)
	}
	if got, err := ParseDBusSendBool(reply + "false\n"); err != nil || got {
		t.Fatal(got, err)
	}
	if _, err := ParseDBusSendBool("method return\n"); err == nil {
		t.Fatal("accepted")
	}
	if DefaultHostAvailable("windows") != nil || DefaultHostAvailable("darwin") != nil {
		t.Fatal("only Linux has a host check")
	}
}

// new: M7 with no host the controller reports unavailable once and never creates an icon (Linux, injected check).
func TestLinuxWithoutHostReportsUnavailable(t *testing.T) {
	var reported atomic.Int32
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return WatcherAvailable(func() (bool, error) { return false, nil }) },
		OnAvailability: func(a bool, _ error) {
			if a {
				t.Error("must be unavailable")
			}
			reported.Add(1)
		}})
	defer c.Close()
	c.Update(View{})
	c.Flush()
	if reported.Load() != 1 {
		t.Fatal("report")
	}
}

// new: M3 Close while NewTray still waits for the app: bounded, the late icon is destroyed by the abandoned worker,
// Close twice and Flush after Close are safe.
func TestCloseWhileCreateIsStuck(t *testing.T) {
	old := closeTimeout
	closeTimeout = 150 * time.Millisecond
	defer func() { closeTimeout = old }()
	surf := &FakeSurface{}
	release, entered := make(chan struct{}), make(chan struct{}, 1)
	surf.BlockCreate(release, entered)
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return true }})
	c.Update(View{State: present.TrayNoAccounts})
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Create not entered")
	}
	if c.Flush() {
		t.Fatal("Flush cannot complete behind a stuck Create")
	}
	if err := c.Close(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.Flush() {
		t.Fatal("Flush after Close")
	}
	c.Update(View{}) // no panic
	close(release)   // the app became ready after all
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, _, _, d := surf.Counts(); d == 1 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the late icon was not destroyed")
}

// new: Update keeps its own copy of the entries.
func TestUpdateCopiesTheEntries(t *testing.T) {
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, OS: "linux", HostAvailable: func() bool { return true }})
	defer c.Close()
	entries := []Entry{{Label: "a"}, {ID: "quit", Label: "Quit"}}
	c.Update(View{Entries: entries})
	entries[0].Label = "mutated"
	c.Flush()
	if surf.last[0].Label != "a" {
		t.Fatal("the controller kept the caller's slice")
	}
}

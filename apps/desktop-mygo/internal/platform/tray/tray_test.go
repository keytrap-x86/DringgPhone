package tray

import (
	"bytes"
	"image/png"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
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
	c := New(Options{Surface: surf})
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
	c := New(Options{Surface: surf, Sink: func(c Command) { got <- c }})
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
	c.Close()
	if _, _, _, _, d := surf.Counts(); d != 1 {
		t.Fatal("not destroyed")
	}
}

// new (no Rust test): PLAT tray availability: no host or a creation error is reported once and nothing else runs.
func TestAvailabilityDetection(t *testing.T) {
	var reported atomic.Int32
	var avail atomic.Bool
	surf := &FakeSurface{}
	c := New(Options{Surface: surf, HostAvailable: func() bool { return false }, OnAvailability: func(a bool, _ error) { reported.Add(1); avail.Store(a) }})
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

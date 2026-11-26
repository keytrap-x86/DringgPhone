package instance

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
)

func ident(id string) platform.AppIdentity { return platform.NewAppIdentity(domain.Some(id)) }

// Rust: instance/mod.rs::round_trip
// Parity rows: PLAT-026.
func TestRoundTrip(t *testing.T) {
	m := Forwarded{Links: []string{"sip:a@b", "tel:+1 555", "sip:x%y@z\r\n"}}
	wire, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range wire {
		if c >= 0x80 {
			t.Fatal("not ASCII")
		}
	}
	if !IsComplete(wire) {
		t.Error("complete")
	}
	got, err := Decode(wire)
	if err != nil || strings.Join(got.Links, "|") != strings.Join(m.Links, "|") {
		t.Errorf("%v %v", got, err)
	}
	empty, _ := Encode(Forwarded{})
	if got, err := Decode(empty); err != nil || len(got.Links) != 0 {
		t.Error(err)
	}
	one, _ := Encode(Forwarded{Links: []string{"tel:1 2"}})
	if got := string(one); got != "DRINGG-INSTANCE/1\nACTIVATE\nLINK tel:1%202\nEND\n" {
		t.Errorf("%q", got)
	}
}

// Rust: instance/mod.rs::encode_limits (Encode now reports what it left out)
// Parity rows: PLAT-027.
func TestEncodeLimits(t *testing.T) {
	var many Forwarded
	for i := 0; i < 20; i++ {
		many.Links = append(many.Links, "tel:"+strings.Repeat("1", i+1))
	}
	wire, err := Encode(many)
	var dropped *DroppedError
	if !errors.Is(err, ErrLinksDropped) || !errors.As(err, &dropped) || dropped.Dropped != 12 || dropped.Kept != MaxLinks {
		t.Errorf("%v", err)
	}
	if got, _ := Decode(wire); len(got.Links) != MaxLinks || got.Links[0] != "tel:1" || got.Links[7] != "tel:11111111" {
		t.Errorf("the FIRST links are kept: %v", got.Links)
	}
	long := Forwarded{Links: []string{strings.Repeat("x", links.MaxLinkLen+1), "tel:1"}}
	wire, err = Encode(long)
	if !errors.As(err, &dropped) || dropped.Dropped != 1 {
		t.Errorf("%v", err)
	}
	if got, _ := Decode(wire); len(got.Links) != 1 || got.Links[0] != "tel:1" {
		t.Errorf("%v", got.Links)
	}
	if _, err := Encode(Forwarded{Links: []string{"tel:1"}}); err != nil {
		t.Error(err)
	}
}

// new (F3): the largest LEGAL message (8 links of 512 bytes, every byte percent-encoded to 3) fits MaxMessage exactly; it is
// encoded, accepted by Decode and read by the transport. One byte more is impossible: the limits are the legal maximum.
func TestMaxLegalMessageFits(t *testing.T) {
	const want = 27 + 8*(5+3*512+1) + 4 // = 12367
	if MaxMessage != want {
		t.Fatalf("MaxMessage %d, want %d", MaxMessage, want)
	}
	var m Forwarded
	for i := 0; i < MaxLinks; i++ {
		m.Links = append(m.Links, strings.Repeat("\x00", links.MaxLinkLen)) // every byte encodes to %00
	}
	wire, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(wire) != MaxMessage {
		t.Errorf("max legal message is %d bytes, MaxMessage %d", len(wire), MaxMessage)
	}
	got, err := Decode(wire)
	if err != nil || len(got.Links) != MaxLinks || len(got.Links[7]) != links.MaxLinkLen {
		t.Fatalf("%v", err)
	}
	if _, err := Decode(append(append([]byte{}, wire[:len(wire)-4]...), []byte("LINK a\nEND\n")...)); err != ErrTooLarge && err != ErrTooManyLinks {
		t.Errorf("beyond the maximum: %v", err)
	}
}

// new (F3): the encoded size is bounded at encode time; the first links that fit are kept and the count dropped is reported.
func TestEncodeBoundsTheEncodedSize(t *testing.T) {
	m := Forwarded{Links: []string{"tel:111", "tel:222", "tel:333", "tel:444"}}
	full, _ := Encode(m)
	// room for exactly two links
	limit := len(Magic+"\nACTIVATE\n") + 2*len("LINK tel:111\n") + len("END\n")
	wire, err := encodeLimited(m, limit)
	var d *DroppedError
	if !errors.As(err, &d) || d.Dropped != 2 || d.Kept != 2 || len(wire) != limit {
		t.Fatalf("%v %d", err, len(wire))
	}
	if got, err := Decode(wire); err != nil || strings.Join(got.Links, ",") != "tel:111,tel:222" {
		t.Errorf("%v %v", got.Links, err)
	}
	// one byte less than the full message drops the last link only
	wire, err = encodeLimited(m, len(full)-1)
	if !errors.As(err, &d) || d.Dropped != 1 || d.Kept != 3 || len(wire) > len(full)-1 {
		t.Errorf("%v %d", err, len(wire))
	}
	// exactly the full size drops nothing
	if _, err := encodeLimited(m, len(full)); err != nil {
		t.Error(err)
	}
	// a tiny limit still yields a valid, empty message
	wire, err = encodeLimited(m, 0)
	if got, derr := Decode(wire); derr != nil || len(got.Links) != 0 || d == nil || !errors.As(err, &d) || d.Dropped != 4 {
		t.Errorf("%v %v", derr, err)
	}
}

// Rust: instance/mod.rs::garbage_and_oversized_messages_are_rejected
func TestGarbageAndOversizedMessagesAreRejected(t *testing.T) {
	rows := []struct {
		in   []byte
		want error
	}{
		{[]byte(""), ErrIncomplete},
		{[]byte("hello\n"), ErrIncomplete},
		{[]byte("GET / HTTP/1.1\r\n\r\nEND\n"), ErrBadMagic},
		{[]byte("DRINGG-INSTANCE/2\nACTIVATE\nEND\n"), ErrBadMagic},
		{[]byte("DRINGG-INSTANCE/1\nACTIVATE\n"), ErrIncomplete},
		{[]byte("DRINGG-INSTANCE/1\nRUN calc.exe\nEND\n"), ErrBadLine},
		{[]byte("DRINGG-INSTANCE/1\nEND\nLINK tel:1\nEND\n"), ErrBadLine},
		{[]byte("DRINGG-INSTANCE/1\nLINK tel:%ZZ\nEND\n"), ErrBadEncoding},
		{[]byte("DRINGG-INSTANCE/1\nLINK tel:%FF\nEND\n"), ErrBadEncoding},
		{[]byte("DRINGG-INSTANCE/1\nLINK tél\nEND\n"), ErrNotASCII},
		{bytes.Repeat([]byte{'A'}, MaxMessage+1), ErrTooLarge},
	}
	for _, r := range rows {
		if _, err := Decode(r.in); err != r.want {
			t.Errorf("%q: %v want %v", r.in[:min(len(r.in), 40)], err, r.want)
		}
	}
	tooMany := Magic + "\n" + strings.Repeat("LINK tel:1\n", MaxLinks+1) + "END\n"
	if _, err := Decode([]byte(tooMany)); err != ErrTooManyLinks {
		t.Error(err)
	}
	longLink := Magic + "\nLINK " + strings.Repeat("1", links.MaxLinkLen+1) + "\nEND\n"
	if _, err := Decode([]byte(longLink)); err != ErrTooLarge {
		t.Error(err)
	}
}

// Rust: instance/mod.rs::endpoints_are_keyed_by_identity
// Parity rows: PLAT-001, PLAT-003.
func TestEndpointsAreKeyedByIdentity(t *testing.T) {
	dev, prod := ident("org.dringg.phone.desktop.dev"), platform.ProductionIdentity()
	data := "/data/x"
	for _, goos := range []string{"darwin", "linux", "windows"} {
		a, err := EndpointFor(Env{GOOS: goos, Identity: dev, DataDir: dev.DataDirectory(data), User: "bob"})
		b, err2 := EndpointFor(Env{GOOS: goos, Identity: prod, DataDir: prod.DataDirectory(data), User: "bob"})
		if err != nil || err2 != nil || a == b || a.MutexName == b.MutexName || a.Address == b.Address {
			t.Errorf("%s: %+v %+v", goos, a, b)
		}
		if goos == "windows" {
			if a.Address != `\\.\pipe\org.dringg.phone.desktop.dev.bob.s0.instance` || a.MutexName != `Local\org.dringg.phone.desktop.dev.instance` {
				t.Errorf("%+v", a)
			}
		} else if a.Address != "/data/x/DringgPhoneDesktop.dev/instance.sock" || a.LockPath != "/data/x/DringgPhoneDesktop.dev/instance.lock" || a.Dir != "/data/x/DringgPhoneDesktop.dev" || !a.TightenDir {
			t.Errorf("%+v", a)
		}
	}
}

// Rust: instance/mod.rs::linux_prefers_the_runtime_dir
// Parity rows: PLAT-002, PLAT-003.
func TestLinuxPrefersTheRuntimeDir(t *testing.T) {
	dev := ident("org.dringg.phone.desktop.dev")
	tmp := "/run/user/1000"
	isDir := func(p string) bool { return p == tmp }
	e, _ := EndpointFor(Env{GOOS: "linux", Identity: dev, DataDir: "/data", RuntimeDir: tmp, User: "u", IsDir: isDir})
	if e.Address != filepath.Join(tmp, "org.dringg.phone.desktop.dev.instance.sock") || e.LockPath != filepath.Join(tmp, "org.dringg.phone.desktop.dev.instance.lock") ||
		e.Dir != tmp || e.TightenDir {
		t.Errorf("%+v", e) // the system's runtime directory is verified, never chmod'ed
	}
	e, _ = EndpointFor(Env{GOOS: "linux", Identity: dev, DataDir: "/data", RuntimeDir: "/nonexistent-runtime", User: "u", IsDir: isDir})
	if e.Address != "/data/instance.sock" || e.LockPath != "/data/instance.lock" || !e.TightenDir {
		t.Errorf("%+v", e)
	}
	// macOS ignores the runtime dir
	e, _ = EndpointFor(Env{GOOS: "darwin", Identity: dev, DataDir: "/data", RuntimeDir: tmp, User: "u", IsDir: isDir})
	if e.Address != "/data/instance.sock" {
		t.Error(e.Address)
	}
}

// new (F4): the endpoint never depends on TMPDIR: launches with different TMPDIR compute the same endpoint, on every OS, also
// for the hashed fallback.
func TestEndpointDoesNotDependOnTMPDIR(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	for _, c := range []struct {
		goos, home, data string
	}{
		{"darwin", "/Users/someone.with.a.long.name", "/Users/someone.with.a.long.name/Library/Application Support/" + id.DataFolderName()},
		{"darwin", "/Users/bob", "/Users/bob/Library/Application Support/" + id.DataFolderName()},
		{"linux", "/home/someone.with.a.longer.user.name.than.usual", "/home/someone.with.a.longer.user.name.than.usual/.local/share/" + id.DataFolderName()},
		{"linux", "/home/bob", "/home/bob/.local/share/" + id.DataFolderName()},
	} {
		var eps []Endpoint
		for i, tmp := range []string{"/var/folders/aa/bbbb/T", "/tmp", "/private/tmp/other", ""} {
			env := map[string]string{"HOME": c.home, "USER": "bob", "TMPDIR": tmp, "TMP": tmp, "TEMP": tmp}
			if c.goos == "darwin" {
				env["HOME"] = c.home + strings.Repeat("x", i) // the derivation from the data folder does not read HOME at all
				if i == 0 {
					env["HOME"] = c.home
				}
			}
			env["USER"] = "bob" + strings.Repeat("y", i) // nor the user name
			look := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
			e, err := EndpointFor(EnvFromProcess(c.goos, id, c.data, look))
			if err != nil {
				t.Fatalf("%s %s: %v", c.goos, c.home, err)
			}
			if tmp != "" && strings.Contains(e.Address, tmp+"/") {
				t.Errorf("%s uses TMPDIR: %s", c.goos, e.Address)
			}
			eps = append(eps, e)
		}
		for _, e := range eps[1:] {
			if e != eps[0] {
				t.Errorf("%s: %+v != %+v", c.goos, e, eps[0])
			}
		}
	}
}

// new (no Rust test): Windows pipe user part; environment read.
// Parity rows: PLAT-005, PLAT-006.
func TestWindowsUserAndEnvironment(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	e, _ := EndpointFor(Env{GOOS: "windows", Identity: id, User: "Ann Lee\\é" + strings.Repeat("x", 100)})
	want := `\\.\pipe\org.dringg.phone.mygo.dev.Ann_Lee__` + strings.Repeat("x", 64-9) + ".s0.instance"
	if e.Address != want {
		t.Errorf("%s\nwant %s", e.Address, want)
	}
	// F6f: the pipe is per session, like the Local\ mutex: two sessions of one user never share a pipe
	s1, _ := EndpointFor(Env{GOOS: "windows", Identity: id, User: "ann", SessionID: "1"})
	s2, _ := EndpointFor(Env{GOOS: "windows", Identity: id, User: "ann", SessionID: "2"})
	if s1.Address == s2.Address || s1.MutexName != s2.MutexName || !strings.HasSuffix(s1.Address, ".s1.instance") || !strings.HasSuffix(s2.Address, ".s2.instance") {
		t.Errorf("%+v %+v", s1, s2)
	}
	if bad, _ := EndpointFor(Env{GOOS: "windows", Identity: id, User: "ann", SessionID: `1\x`}); !strings.HasSuffix(bad.Address, ".s1.instance") {
		t.Errorf("session id not sanitised: %s", bad.Address)
	}
	if len(e.Address) > 255 || len(e.MutexName) > 255 {
		t.Error("name too long")
	}
	env := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1", "USER": "joe"}
	look := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	got := EnvFromProcess("linux", id, "/d", look)
	if got.User != "joe" || got.RuntimeDir != "/run/user/1" {
		t.Errorf("%+v", got)
	}
	env["USERNAME"] = "ann"
	if EnvFromProcess("windows", id, "/d", look).User != "ann" {
		t.Error("USERNAME wins")
	}
	if EnvFromProcess("linux", id, "/d", nil).User != "" {
		t.Error("nil lookup")
	}
}

// new (no Rust test, F4): endpoint path length limits and the identity-hashed PRIVATE FOLDER fallback.
func TestSocketPathLengthLimits(t *testing.T) {
	id := ident(platform.MyGoDevAppID)
	// the macOS development layout: ~/Library/Application Support/DringgPhoneDesktop.<id>/instance.sock
	data := "/Users/someone.with.a.long.name/Library/Application Support/" + id.DataFolderName()
	a, err := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: data, User: "someone"})
	if err != nil || !a.Hashed || len(a.Address) > 103 || !a.TightenDir {
		t.Fatalf("%+v %v", a, err)
	}
	// the fallback is a private folder under the user's Caches folder (derived from the data folder), not TMPDIR
	if !strings.HasPrefix(a.Address, "/Users/someone.with.a.long.name/Library/Caches/dringg-") || a.Dir != filepath.Dir(a.Address) ||
		filepath.Base(a.Address) != "instance.sock" || a.LockPath != filepath.Join(a.Dir, "instance.lock") {
		t.Errorf("%+v", a)
	}
	b, _ := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: data, User: "someone"})
	if a != b {
		t.Error("both launches must compute the same name")
	}
	// an explicit cache dir wins
	e, _ := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: data, CacheDir: "/c", User: "someone"})
	if !strings.HasPrefix(e.Address, "/c/dringg-") {
		t.Errorf("%+v", e)
	}
	c, _ := EndpointFor(Env{GOOS: "darwin", Identity: platform.ProductionIdentity(), DataDir: data, User: "someone"})
	d, _ := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: data, User: "other"})
	if c.Address == a.Address {
		t.Error("hashed names must differ by identity")
	}
	if d != a {
		t.Error("the user name must not change the endpoint: the cache folder is per user already")
	}
	// no cache dir can be derived (the data folder is not below Application Support): too long
	if _, err := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: "/" + strings.Repeat("d", 100) + "/x", User: "someone"}); !errors.Is(err, ErrPathTooLong) {
		t.Errorf("no cache dir: %v", err)
	}
	if _, err := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: data, CacheDir: "/" + strings.Repeat("t", 100)}); !errors.Is(err, ErrPathTooLong) {
		t.Errorf("cache dir too long: %v", err)
	}
	// boundary: exactly at the limit is accepted, one over is not
	dir := "/" + strings.Repeat("d", 103-len("/instance.sock")-1)
	if e, err := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: dir}); err != nil || e.Hashed || len(e.Address) != 103 {
		t.Errorf("103: %+v %v", e, err)
	}
	if e, err := EndpointFor(Env{GOOS: "darwin", Identity: id, DataDir: dir + "d"}); err == nil || e.Address != "" {
		t.Errorf("104 accepted: %+v", e)
	}
	if e, err := EndpointFor(Env{GOOS: "linux", Identity: id, DataDir: dir + "dddd"}); err != nil || len(e.Address) != 107 {
		t.Errorf("linux 107: %+v %v", e, err)
	}
	// a Linux runtime dir that is too long falls back to the cache folder too
	long := "/run/" + strings.Repeat("u", 90)
	e, err = EndpointFor(Env{GOOS: "linux", Identity: id, DataDir: "/d", RuntimeDir: long, CacheDir: "/home/u/.cache", User: "u", IsDir: func(string) bool { return true }})
	if err != nil || !e.Hashed || !strings.HasPrefix(e.Address, "/home/u/.cache/dringg-") {
		t.Errorf("%+v %v", e, err)
	}
}

// new (no Rust test): the rule of this app: no generated endpoint equals a production endpoint.
// Parity rows: PLAT-001.
func TestDevEndpointsNeverEqualProductionEndpoints(t *testing.T) {
	dev := ident(platform.MyGoDevAppID)
	for _, prod := range []platform.AppIdentity{platform.ProductionIdentity(), ident("org.dringg.phone"), ident("org.dringg.phone.desktop.dev")} {
		for _, goos := range []string{"darwin", "linux", "windows"} {
			rt := "/run/user/1000"
			isDir := func(string) bool { return true }
			a, _ := EndpointFor(Env{GOOS: goos, Identity: dev, DataDir: "/d/" + dev.DataFolderName(), RuntimeDir: rt, User: "u", IsDir: isDir})
			b, _ := EndpointFor(Env{GOOS: goos, Identity: prod, DataDir: "/d/" + prod.DataFolderName(), RuntimeDir: rt, User: "u", IsDir: isDir})
			if a.Address == b.Address || a.MutexName == b.MutexName {
				t.Errorf("%s/%s: %+v %+v", goos, prod.AppID(), a, b)
			}
			// even with the SAME data folder (a misconfiguration) the runtime-dir/pipe/mutex names stay apart
			if goos != "darwin" {
				a2, _ := EndpointFor(Env{GOOS: goos, Identity: dev, DataDir: "/same", RuntimeDir: rt, User: "u", IsDir: isDir})
				b2, _ := EndpointFor(Env{GOOS: goos, Identity: prod, DataDir: "/same", RuntimeDir: rt, User: "u", IsDir: isDir})
				if goos == "windows" && (a2.Address == b2.Address || a2.MutexName == b2.MutexName) {
					t.Errorf("same data dir: %+v %+v", a2, b2)
				}
			}
		}
	}
}

// new (no Rust test): parity-gaps D7 asymmetry 3 + F6a: retries are bounded in TOTAL time, the error is returned, never a
// silent "forwarded".
func TestForwardUntil(t *testing.T) {
	clock := time.Unix(1000, 0)
	now := func() time.Time { return clock }
	var slept []time.Duration
	sleep := func(d time.Duration) { slept = append(slept, d); clock = clock.Add(d) }
	boom := errors.New("pipe busy")
	// an attempt that costs its whole timeout: the total stays within the bound
	calls := 0
	deadline := clock.Add(AcquireTimeout)
	err := forwardUntil(deadline, now, sleep, func(left time.Duration) error {
		calls++
		clock = clock.Add(min(left, ioTimeout)) // a hanging primary: every attempt uses all it may
		return boom
	})
	if err != boom || clock.After(deadline) || calls < 2 {
		t.Errorf("%v calls %d end %v after the deadline %v", err, calls, clock, deadline)
	}
	// instant failures: many retries, the pauses add up to the bound at most
	clock, slept, calls = time.Unix(1000, 0), nil, 0
	deadline = clock.Add(AcquireTimeout)
	err = forwardUntil(deadline, now, sleep, func(time.Duration) error { calls++; return boom })
	if err != boom || clock.After(deadline) || clock.Before(deadline) || calls < 50 {
		t.Errorf("%v calls %d end %v", err, calls, clock)
	}
	// success after a few failures
	clock, slept, calls = time.Unix(1000, 0), nil, 0
	if err := forwardUntil(clock.Add(AcquireTimeout), now, sleep, func(time.Duration) error {
		calls++
		if calls < 3 {
			return boom
		}
		return nil
	}); err != nil || calls != 3 || len(slept) != 2 {
		t.Errorf("%v %d %d", err, calls, len(slept))
	}
	// a wrong reply is final
	calls = 0
	if err := forwardUntil(clock.Add(AcquireTimeout), now, sleep, func(time.Duration) error { calls++; return errUnexpectedReply }); err != errUnexpectedReply || calls != 1 {
		t.Errorf("%v %d", err, calls)
	}
	e := unresponsive(boom, "pipe")
	if !errors.Is(e, ErrPrimaryUnresponsive) || errors.Is(e, ErrSetupFailed) || !errors.Is(e, boom) {
		t.Error("kinds")
	}
	if !errors.Is(setupError(nil, "x"), ErrSetupFailed) || errors.Is(setupError(nil, "x"), ErrPrimaryUnresponsive) {
		t.Error("setup kind")
	}
	// the bounds are the documented ones
	if AcquireTimeout != 4*time.Second || CloseTimeout != 2*time.Second || ioTimeout != 2*time.Second || maxConns != 8 {
		t.Error("constants")
	}
}

type urlHost struct{ fn func(string) }

func (h *urlHost) OnOpenURL(fn func(string)) func() { h.fn = fn; return func() { h.fn = nil } }

// new (no Rust test): Apple Event links reach the same sink on macOS only (elsewhere MyGo would deliver the argument twice).
func TestWatchOpenURLsIsMacOSOnly(t *testing.T) {
	var got []Forwarded
	sink := func(f Forwarded) { got = append(got, f) }
	h := &urlHost{}
	stop := WatchOpenURLs("darwin", h, sink)
	h.fn("tel:600")
	if len(got) != 1 || got[0].Links[0] != "tel:600" {
		t.Errorf("%v", got)
	}
	stop()
	if h.fn != nil {
		t.Error("not stopped")
	}
	for _, goos := range []string{"windows", "linux"} {
		h2 := &urlHost{}
		WatchOpenURLs(goos, h2, sink)()
		if h2.fn != nil {
			t.Errorf("%s subscribed", goos)
		}
	}
	WatchOpenURLs("darwin", nil, sink)()
}

// new (no Rust test): the fake manager and the argument filter the wiring uses.
func TestFakeManagerAndArgs(t *testing.T) {
	// F9: a launch keeps ONE link (the first), honours no flag
	f := ForwardedFromArgs([]string{"--start-in-tray", "tel:600", "x", "sip:a@b"})
	if len(f.Links) != 1 || f.Links[0] != "tel:600" {
		t.Errorf("%v", f)
	}
	if got := ForwardedFromArgs([]string{"--open-link", "sip:a@b", "--evil", "x"}); len(got.Links) != 1 || got.Links[0] != "sip:a@b" {
		t.Errorf("%v", got)
	}
	if got := ForwardedFromArgs([]string{"--start-in-tray"}); len(got.Links) != 0 {
		t.Errorf("%v", got)
	}
	var many []string
	for i := 0; i < 20; i++ {
		many = append(many, "tel:1")
	}
	if len(ForwardedFromArgs(many).Links) != 1 {
		t.Error("bound")
	}
	m := NewFakeManager(RolePrimary, nil)
	r, err := m.Acquire(f)
	if err != nil || r.Role != RolePrimary || r.Server == nil {
		t.Fatal(err)
	}
	var got []Forwarded
	r.Server.Serve(func(x Forwarded) { got = append(got, x) })
	if !m.Server().Deliver(Forwarded{Links: []string{"tel:1"}}) || len(got) != 1 {
		t.Error("deliver")
	}
	r.Server.Close()
	if m.Server().Deliver(Forwarded{}) || !m.Server().Closed() || len(m.Sent()) != 1 {
		t.Error("closed")
	}
	if r, err := NewFakeManager(RoleForwarded, nil).Acquire(f); err != nil || r.Server != nil {
		t.Error("forwarded")
	}
	if _, err := NewFakeManager(0, ErrSetupFailed).Acquire(f); !errors.Is(err, ErrSetupFailed) {
		t.Error("error")
	}
}

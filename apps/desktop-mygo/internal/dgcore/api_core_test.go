package dgcore

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Real-core tests of the bound functions (null audio, every path under t.TempDir(), TLS off or file-only so
// no trust store is read, the only "server" is 127.0.0.1:1 which refuses at once). Each engine costs about a
// second inside the core, so the checks are grouped per engine.

func wantStatus(t *testing.T, what string, err error, status Status) *Error {
	t.Helper()
	var ce *Error
	if !errors.As(err, &ce) {
		t.Errorf("%s: err = %v, want *Error with status %d", what, err, status)
		return nil
	}
	if ce.Status != status {
		t.Errorf("%s: status %d (%v), want %d", what, ce.Status, err, status)
	}
	if ce.Message == "" {
		t.Errorf("%s: no core detail text: %v", what, err)
	}
	if !strings.HasPrefix(ce.Op, "dg_") {
		t.Errorf("%s: op label %q", what, ce.Op)
	}
	return ce
}

func hasEvent(ev []Event, f func(Event) bool) bool {
	for _, e := range ev {
		if f(e) {
			return true
		}
	}
	return false
}

func TestCoreCallPresenceAccountHistoryAndAvailability(t *testing.T) {
	requireLib(t)
	r := newRecorder()
	e, err := Create(testConfig(t, r))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Destroy() })

	// Unknown ids: NotFound with the core's detail text, for every call operation.
	const unknown = 9999
	wantStatus(t, "answer", e.CallAnswer(unknown), ErrNotFound)
	wantStatus(t, "hangup", e.CallHangup(unknown, 0), ErrNotFound)
	wantStatus(t, "hangup 486", e.CallHangup(unknown, 486), ErrNotFound)
	wantStatus(t, "hold", e.CallSetHold(unknown, true), ErrNotFound)
	wantStatus(t, "resume", e.CallSetHold(unknown, false), ErrNotFound)
	wantStatus(t, "mute", e.CallSetMute(unknown, true), ErrNotFound)
	wantStatus(t, "dtmf", e.CallSendDTMF(unknown, "123#"), ErrNotFound)
	_, err = e.CallStats(unknown)
	wantStatus(t, "stats", err, ErrNotFound)
	_, _, err = e.CallAudioLevel(unknown)
	wantStatus(t, "audio level", err, ErrNotFound)
	wantStatus(t, "transfer", e.CallTransfer(unknown, "sip:bob@127.0.0.1"), ErrNotFound)
	wantStatus(t, "attended transfer", e.CallTransferAttended(unknown, unknown+1), ErrNotFound)
	_, err = e.CallMake(unknown, "600")
	wantStatus(t, "make on unknown account", err, ErrNotFound)
	_, err = e.PresenceSubscribe(unknown, "600")
	wantStatus(t, "presence subscribe on unknown account", err, ErrNotFound)
	wantStatus(t, "presence unsubscribe unknown", e.PresenceUnsubscribe(unknown), ErrNotFound)
	wantStatus(t, "remove if idle unknown", e.AccountRemoveIfIdle(unknown), ErrNotFound)
	wantStatus(t, "remove unknown", e.AccountRemove(unknown), ErrNotFound)
	wantStatus(t, "set registered unknown", e.AccountSetRegistered(unknown, true), ErrNotFound)
	wantStatus(t, "dtmf digits syntax", e.CallSendDTMF(1, "xyz"), ErrInvalidArg) // checked before the id lookup

	// Availability: every value is accepted, an out-of-range one is refused and changes nothing.
	for _, a := range []Availability{AvailabilityBusy, AvailabilityAway, AvailabilityDoNotDisturb, AvailabilityAvailable} {
		if err := e.SetAvailability(a); err != nil {
			t.Errorf("SetAvailability(%d): %v", a, err)
		}
	}
	wantStatus(t, "availability 99", e.SetAvailability(99), ErrInvalidArg)

	// An account that does not register (no network involved), with presence and a call that fails at once.
	id, err := e.AccountAdd(AccountConfig{DisplayName: "Bob", Username: "bob", Domain: "127.0.0.1:1", AuthUsername: "bob-auth",
		Password: "never-printed", Transport: TransportTCP, RegExpirySec: 120, UUID: "123e4567-e89b-42d3-a456-426614174000"})
	if err != nil || id <= 0 {
		t.Fatalf("AccountAdd: %d %v", id, err)
	}
	if ev, _ := r.snapshot(); hasEvent(ev, func(x Event) bool { return x.Type == EventRegState }) {
		t.Errorf("RegisterOnAdd=false must not register: %+v", ev)
	}
	pid, err := e.PresenceSubscribe(id, "600")
	if err != nil || pid <= 0 {
		t.Fatalf("PresenceSubscribe: %d %v", pid, err)
	}
	_, err = e.PresenceSubscribe(id, "600")
	wantStatus(t, "duplicate presence subscription", err, ErrAlreadyExists)
	if err := e.PresenceUnsubscribe(pid); err != nil {
		t.Fatalf("PresenceUnsubscribe: %v", err)
	}
	wantStatus(t, "presence unsubscribe twice", e.PresenceUnsubscribe(pid), ErrNotFound)

	// Argument errors reported by the core keep its text; the push parameters reach it.
	_, err = e.AccountAdd(AccountConfig{Username: "x", Domain: "127.0.0.1:1", UUID: "not-a-uuid"})
	wantStatus(t, "bad uuid", err, ErrInvalidArg)
	_, err = e.AccountAdd(AccountConfig{Username: "x", Domain: "127.0.0.1:1", Push: &PushParams{Provider: "apns;x", PRID: "tok"}})
	if ce := wantStatus(t, "bad push provider", err, ErrInvalidArg); ce != nil && strings.Contains(ce.Message, "tok") {
		t.Errorf("message echoes the token: %v", ce)
	}
	_, err = e.AccountAdd(AccountConfig{Username: "x", Domain: "127.0.0.1:1", Transport: TransportUDP, SRTP: SRTPMandatory})
	wantStatus(t, "SRTP over UDP without the opt-in", err, ErrInvalidArg)
	pushID, err := e.AccountAdd(AccountConfig{Username: "pushy", Domain: "127.0.0.1:1", Transport: TransportTCP, SRTP: SRTPOptional,
		SRTPAllowInsecureSignaling: true, OutboundProxy: "127.0.0.1:1",
		Push: &PushParams{Provider: "fcm", Param: "p.a-r_a.m", PRID: "tok:en~1"}})
	if err != nil || pushID <= 0 || pushID == id {
		t.Fatalf("account with push + proxy + SRTP opt-in: %d %v", pushID, err)
	}
	if err := e.AccountRemoveIfIdle(pushID); err != nil {
		t.Fatalf("RemoveIfIdle of an idle account: %v", err)
	}

	// A call on the unregistered account is created and ends by itself; the core records one history row.
	callID, err := e.CallMake(id, "600")
	if err != nil || callID <= 0 {
		t.Fatalf("CallMake: %d %v", callID, err)
	}
	// The level of a call without flowing media: DG_OK and both floats written through the pointers (0 over the
	// sentinels). The call may already be gone (it ends by itself): then NotFound, and nothing is written.
	remote, local := float32(0.5), float32(0.5)
	levelErr := e.with("dg_call_get_audio_level", func(p uintptr) int32 { return api.callGetAudioLevel(p, callID, &remote, &local) })
	switch {
	case levelErr == nil:
		if remote != 0 || local != 0 {
			t.Errorf("audio level of a dialing call = %v, %v, want 0, 0", remote, local)
		}
	case func() bool { var ce *Error; return errors.As(levelErr, &ce) && ce.Status == ErrNotFound }():
		t.Logf("audio level: the call had already ended (%v); the write through the pointers was not exercised", levelErr)
	default:
		t.Errorf("audio level of a dialing call: %v", levelErr)
	}
	r.waitFor(t, "call ended + history changed", func(ev []Event) bool {
		return hasEvent(ev, func(x Event) bool { return x.Type == EventCallState && x.CallID == callID && x.CallState == 6 }) &&
			hasEvent(ev, func(x Event) bool { return x.Type == EventHistoryChanged })
	})
	wantStatus(t, "answer an ended call", e.CallAnswer(callID), ErrNotFound)

	n, err := e.HistoryCount()
	if err != nil || n != 1 {
		t.Fatalf("HistoryCount = %d, %v", n, err)
	}
	rows, err := e.History(0, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("History = %d rows, %v", len(rows), err)
	}
	h := rows[0]
	if h.ID <= 0 || h.Answered || h.Missed || !strings.Contains(h.RemoteURI, "600") || h.AccountUUID != "123e4567-e89b-42d3-a456-426614174000" ||
		!strings.Contains(h.AccountLabel, "bob@127.0.0.1") || h.StartedAt.IsZero() || h.EndedAt.IsZero() || h.Direction != 0 {
		t.Errorf("row = %+v", h)
	}
	t.Logf("history row: %+v", h)
	if more, err := e.History(1, 10); err != nil || len(more) != 0 {
		t.Errorf("offset past the end: %d rows, %v", len(more), err)
	}
	if none, err := e.History(0, 0); err != nil || len(none) != 0 {
		t.Errorf("limit 0: %d rows, %v", len(none), err)
	}
	_, err = e.HistoryGet(1)
	wantStatus(t, "HistoryGet out of range", err, ErrNotFound)
	if _, err := e.History(-1, 5); err == nil {
		t.Error("negative offset must fail")
	}
	wantStatus(t, "HistoryDelete unknown id", e.HistoryDelete(h.ID+1000), ErrNotFound)
	before, _ := r.snapshot()
	nh := 0
	for _, x := range before {
		if x.Type == EventHistoryChanged {
			nh++
		}
	}
	if err := e.HistoryDelete(h.ID); err != nil {
		t.Fatalf("HistoryDelete: %v", err)
	}
	r.waitFor(t, "history changed after delete", func(ev []Event) bool {
		c := 0
		for _, x := range ev {
			if x.Type == EventHistoryChanged {
				c++
			}
		}
		return c > nh
	})
	if n, _ := e.HistoryCount(); n != 0 {
		t.Errorf("HistoryCount after delete = %d", n)
	}
	if err := e.HistoryClear(); err != nil { // empty database: nothing deleted, still OK
		t.Errorf("HistoryClear on an empty database: %v", err)
	}
	if _, err := e.HistoryGet(0); err == nil {
		t.Error("HistoryGet(0) on an empty database must fail")
	}

	// Removal ends the account; the password never appeared in any event or log line.
	if err := e.AccountRemove(id); err != nil {
		t.Fatal(err)
	}
	_, logs := r.snapshot()
	for _, l := range logs {
		if strings.Contains(l, "never-printed") {
			t.Fatalf("the password reached a log line: %q", l)
		}
	}
	if err := e.Destroy(); err != nil {
		t.Fatal(err)
	}
	// Every operation fails cleanly after Destroy.
	if _, err := e.CallMake(id, "600"); err != ErrDestroyed {
		t.Errorf("CallMake after Destroy: %v", err)
	}
	if err := e.SetAvailability(AvailabilityBusy); err != ErrDestroyed {
		t.Errorf("SetAvailability after Destroy: %v", err)
	}
	if _, err := e.SavedAccounts(); err != ErrDestroyed {
		t.Errorf("SavedAccounts after Destroy: %v", err)
	}
}

func TestCoreAudioDevicesWithNullAudio(t *testing.T) {
	requireLib(t)
	r := newRecorder()
	e, err := Create(testConfig(t, r))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Destroy() })

	n, err := e.AudioDeviceCount()
	if err != nil {
		t.Fatal(err)
	}
	devs, err := e.AudioDevices()
	if err != nil || len(devs) != n {
		t.Fatalf("AudioDevices: %d of %d, %v", len(devs), n, err)
	}
	for i, d := range devs {
		legacy, err := e.AudioDeviceGet(i)
		if err != nil {
			t.Fatal(err)
		}
		full, err := e.AudioDeviceGetFull(i)
		if err != nil {
			t.Fatal(err)
		}
		if d != full || legacy.ID != full.ID || legacy.InputChannels != full.InputChannels || !strings.HasPrefix(full.Name, strings.TrimSuffix(legacy.Name, "�")) {
			t.Errorf("device %d differs: list %+v full %+v legacy %+v", i, d, full, legacy)
		}
		t.Logf("device %+v", d)
	}
	_, err = e.AudioDeviceGet(n)
	wantStatus(t, "AudioDeviceGet out of range", err, ErrNotFound)
	_, err = e.AudioDeviceGetFull(n)
	wantStatus(t, "AudioDeviceGetFull out of range", err, ErrNotFound)
	if _, err := e.AudioDeviceGet(-1); err == nil {
		t.Error("negative index must fail")
	}

	// Selection: default -> get -> set a valid device -> get -> invalid ids.
	c0, p0, err := e.AudioGetDevices()
	if err != nil || c0 != DeviceDefault || p0 != DeviceDefault {
		t.Fatalf("initial selection %d/%d, %v", c0, p0, err)
	}
	if err := e.AudioSetDevices(DeviceDefault, DeviceDefault); err != nil {
		t.Fatal(err)
	}
	var in, out *AudioDevice
	for i := range devs {
		if devs[i].InputChannels > 0 && in == nil {
			in = &devs[i]
		}
		if devs[i].OutputChannels > 0 && out == nil {
			out = &devs[i]
		}
	}
	if in != nil && out != nil {
		if err := e.AudioSetDevices(in.ID, out.ID); err != nil {
			t.Fatal(err)
		}
		c, p, err := e.AudioGetDevices()
		if err != nil || c != in.ID || p != out.ID {
			t.Errorf("selection after set: %d/%d, want %d/%d (%v)", c, p, in.ID, out.ID, err)
		}
		wantStatus(t, "capture id without input channels", e.AudioSetDevices(out.ID, DeviceDefault), func() Status {
			if out.InputChannels > 0 {
				return OK
			}
			return ErrInvalidArg
		}())
	} else {
		t.Log("no input and output device on this machine: selection set/get not exercised")
	}
	wantStatus(t, "id below -1", e.AudioSetDevices(-5, DeviceDefault), ErrInvalidArg)
	wantStatus(t, "id beyond the list", e.AudioSetDevices(int32(n)+50, DeviceDefault), ErrNotFound)
	wantStatus(t, "playback id beyond the list", e.AudioSetDevices(DeviceDefault, int32(n)+50), ErrNotFound)
	if err := e.AudioSetDevices(DeviceDefault, DeviceDefault); err != nil {
		t.Fatal(err)
	}
	if c, p, _ := e.AudioGetDevices(); c != DeviceDefault || p != DeviceDefault {
		t.Errorf("selection after reset: %d/%d", c, p)
	}
	if err := e.RefreshAudioDevices(); err != nil {
		t.Errorf("refresh: %v", err)
	}
	// Automatic session mode: the core refuses, even with null audio (the header says so for AUTOMATIC).
	wantStatus(t, "session active in automatic mode", e.AudioSessionSetActive(true), ErrInvalidState)
}

func TestCoreSavedAccountsRoundTripAndEmptyHistory(t *testing.T) {
	requireLib(t)
	r := newRecorder()
	e, err := Create(testConfig(t, r))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Destroy() })

	if n, err := e.SavedAccountCount(); err != nil || n != 0 {
		t.Fatalf("count on a fresh database: %d %v", n, err)
	}
	if l, err := e.SavedAccounts(); err != nil || len(l) != 0 {
		t.Fatalf("list on a fresh database: %v %v", l, err)
	}
	if n, err := e.HistoryCount(); err != nil || n != 0 {
		t.Fatalf("history count on a fresh database: %d %v", n, err)
	}
	if l, err := e.History(0, 50); err != nil || len(l) != 0 {
		t.Fatalf("history list on a fresh database: %v %v", l, err)
	}
	wantStatus(t, "history delete on an empty database", e.HistoryDelete(1), ErrNotFound)
	if err := e.HistoryClear(); err != nil {
		t.Fatalf("clear on an empty database: %v", err)
	}

	in := SavedAccount{DisplayName: "Alice ✓", Username: "alice", Domain: "sip.example.com:5061", AuthUsername: "alice-auth",
		OutboundProxy: "proxy.example.com", Transport: TransportTLS, SRTP: SRTPMandatory, RegExpirySec: 600, Enabled: false, SortOrder: 2}
	uuid, err := e.SavedAccountPut(in)
	if err != nil || len(uuid) != 36 || uuid != strings.ToLower(uuid) {
		t.Fatalf("put: %q %v", uuid, err)
	}
	second, err := e.SavedAccountPut(SavedAccount{UUID: "123E4567-E89B-42D3-A456-426614174000", Username: "zed", Domain: "z.example.org",
		Transport: TransportTCP, SRTP: SRTPOptional, SRTPAllowInsecureSignaling: true, Enabled: true, SortOrder: 1})
	if err != nil || second != "123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("put with an upper-case uuid must store lower case: %q %v", second, err)
	}
	list, err := e.SavedAccounts()
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	if list[0].UUID != second || list[1].UUID != uuid { // ordered by sort_order
		t.Errorf("order: %q, %q", list[0].UUID, list[1].UUID)
	}
	got := list[1]
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Errorf("timestamps missing: %+v", got)
	}
	want := in
	want.UUID, want.CreatedAt, want.UpdatedAt = uuid, got.CreatedAt, got.UpdatedAt
	if got != want {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, want)
	}
	if one, err := e.SavedAccountGet(0); err != nil || one != list[0] {
		t.Errorf("SavedAccountGet(0): %+v %v", one, err)
	}
	_, err = e.SavedAccountGet(2)
	wantStatus(t, "SavedAccountGet out of range", err, ErrNotFound)

	// Update keeps the creation time and does not duplicate.
	in.UUID, in.DisplayName = uuid, "Alice B"
	if u2, err := e.SavedAccountPut(in); err != nil || u2 != uuid {
		t.Fatalf("update: %q %v", u2, err)
	}
	list, _ = e.SavedAccounts()
	if len(list) != 2 || list[1].DisplayName != "Alice B" || !list[1].CreatedAt.Equal(got.CreatedAt) {
		t.Errorf("after update: %+v", list)
	}

	// Rules shared with dg_account_add, and our own array limits.
	_, err = e.SavedAccountPut(SavedAccount{Username: "u", Domain: "d", Transport: TransportUDP, SRTP: SRTPMandatory})
	wantStatus(t, "SRTP over UDP", err, ErrInvalidArg)
	_, err = e.SavedAccountPut(SavedAccount{Username: "", Domain: "d"})
	wantStatus(t, "empty username", err, ErrInvalidArg)
	if _, err := e.SavedAccountPut(SavedAccount{Username: strings.Repeat("u", 128), Domain: "d"}); err == nil || !strings.Contains(err.Error(), "username") {
		t.Errorf("128-byte username: %v", err)
	}
	wantStatus(t, "delete with bad syntax", e.SavedAccountDelete("zzz"), ErrInvalidArg)
	wantStatus(t, "delete unknown", e.SavedAccountDelete("00000000-0000-4000-8000-000000000000"), ErrNotFound)
	if err := e.SavedAccountDelete(uuid); err != nil {
		t.Fatal(err)
	}
	if err := e.SavedAccountDelete(strings.ToUpper(second)); err != nil {
		t.Fatalf("delete with an upper-case uuid: %v", err)
	}
	if n, _ := e.SavedAccountCount(); n != 0 {
		t.Errorf("count after deletes: %d", n)
	}
	for i := 0; i < MaxSavedAccounts; i++ {
		if _, err := e.SavedAccountPut(SavedAccount{Username: "u" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Domain: "d"}); err != nil {
			t.Fatalf("put %d: %v", i, err)
		}
	}
	_, err = e.SavedAccountPut(SavedAccount{Username: "one-too-many", Domain: "d"})
	wantStatus(t, "65th saved account", err, ErrLimit)
}

func TestCoreWithoutDatabaseRefusesPersistenceCalls(t *testing.T) {
	requireLib(t)
	cfg := testConfig(t, newRecorder())
	cfg.DBPath = ""
	e, err := Create(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Destroy() })
	_, err = e.SavedAccountPut(SavedAccount{Username: "u", Domain: "d"})
	wantStatus(t, "put", err, ErrInvalidState)
	_, err = e.SavedAccountCount()
	wantStatus(t, "count", err, ErrInvalidState)
	_, err = e.SavedAccounts()
	wantStatus(t, "list", err, ErrInvalidState)
	_, err = e.SavedAccountGet(0)
	wantStatus(t, "get", err, ErrInvalidState)
	wantStatus(t, "delete", e.SavedAccountDelete("00000000-0000-4000-8000-000000000000"), ErrInvalidState)
	_, err = e.HistoryCount()
	wantStatus(t, "history count", err, ErrInvalidState)
	_, err = e.HistoryGet(0)
	wantStatus(t, "history get", err, ErrInvalidState)
	_, err = e.History(0, 5)
	wantStatus(t, "history list", err, ErrInvalidState)
	wantStatus(t, "history delete", e.HistoryDelete(1), ErrInvalidState)
	wantStatus(t, "history clear", e.HistoryClear(), ErrInvalidState)
}

// selfSignedPEM writes a throw-away CA certificate (test data only) and returns its path.
func selfSignedPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "dgcore test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func freeLoopbackPort(t *testing.T) uint16 {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback port: " + err.Error())
	}
	defer l.Close()
	return uint16(l.Addr().(*net.TCPAddr).Port)
}

// Every field of dg_engine_config reaches the core: a valid combination creates an engine, an invalid
// value of each checked field is refused with the core's text.
func TestCoreEngineConfigFieldsReachTheCore(t *testing.T) {
	requireLib(t)
	ca := selfSignedPEM(t)
	bad := []struct {
		name string
		mod  func(*Config)
		want Status
		text string
	}{
		{"DNS host name", func(c *Config) { c.DNSServers = []string{"example.com"} }, ErrInvalidArg, "dns_servers"},
		{"DNS 5 servers", func(c *Config) {
			c.DNSServers = []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5"}
		}, ErrInvalidArg, "dns"},
		{"audio session mode 9", func(c *Config) { c.AudioSessionMode = 9 }, ErrInvalidArg, "audio_session_mode"},
		{"TLS file-only without a CA file", func(c *Config) { c.EnableTLS, c.TLSTrustMode = true, TLSTrustFileOnly }, ErrInvalidArg, "tls_ca_file"},
		{"TLS with an unreadable CA file", func(c *Config) {
			c.EnableTLS, c.TLSTrustMode, c.TLSCAFile = true, TLSTrustFileOnly, filepath.Join(t.TempDir(), "missing.pem")
		}, ErrInvalidArg, ""},
		{"NUL in a string", func(c *Config) { c.StunServer = "a\x00b" }, ErrInvalidArg, "stun_server"},
	}
	for _, b := range bad {
		cfg := testConfig(t, newRecorder())
		b.mod(&cfg)
		e, err := Create(cfg)
		if err == nil {
			_ = e.Destroy()
			t.Errorf("%s: Create succeeded", b.name)
			continue
		}
		var ce *Error
		if !errors.As(err, &ce) || ce.Status != b.want || !strings.Contains(ce.Message, b.text) {
			t.Errorf("%s: %v", b.name, err)
		}
		t.Logf("%s -> %v", b.name, err)
	}
	if st := Stats(); st.LiveEngines != 0 {
		t.Fatalf("a failed Create left %d engines registered", st.LiveEngines)
	}

	r := newRecorder()
	cfg := testConfig(t, r)
	cfg.UDPPort, cfg.TCPPort, cfg.TLSPort = freeLoopbackPort(t), freeLoopbackPort(t), freeLoopbackPort(t)
	cfg.EnableTLS, cfg.TLSTrustMode, cfg.TLSCAFile = true, TLSTrustFileOnly, ca
	cfg.DNSServers = []string{"127.0.0.1", "[::1]:5353"}
	cfg.AudioSessionMode = AudioSessionAppControlled
	cfg.NullAudio = true
	cfg.UserAgent = "dgcore-test/1"
	e, err := Create(cfg)
	if err != nil {
		t.Fatalf("full configuration: %v", err)
	}
	t.Cleanup(func() { _ = e.Destroy() })
	// APP_CONTROLLED with null audio: the call succeeds and has no effect (header).
	if err := e.AudioSessionSetActive(true); err != nil {
		t.Errorf("AudioSessionSetActive(true): %v", err)
	}
	if err := e.AudioSessionSetActive(false); err != nil {
		t.Errorf("AudioSessionSetActive(false): %v", err)
	}
	// A TLS account over the configured TLS transport is accepted (no connection: register_on_add is off).
	if id, err := e.AccountAdd(AccountConfig{Username: "tls", Domain: "127.0.0.1:1", Transport: TransportTLS, SRTP: SRTPMandatory}); err != nil || id <= 0 {
		t.Errorf("TLS account: %d %v", id, err)
	}
	// Explicit ports and TLS file-only trust did not need the network or a trust store.
	if err := e.NetworkChange(); err != nil {
		t.Errorf("NetworkChange: %v", err)
	}
}

// Deviation from the Rust binding (documented in ADR 0016): events that are still QUEUED inside dgcore when
// dg_engine_destroy returns are discarded; Rust's unbounded channel is drained by the pump. Events the
// consumer already holds are delivered. This test pins the behaviour with a handler that is stuck on the
// first event while the core emits more.
func TestDestroyDiscardsEventsStillQueuedUnlikeRustsChannel(t *testing.T) {
	requireLib(t)
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	var mu sync.Mutex
	delivered := 0
	cfg := Config{NullAudio: true, DBPath: filepath.Join(t.TempDir(), "d.db"), OnEvent: func(Event) {
		mu.Lock()
		delivered++
		first := delivered == 1
		mu.Unlock()
		if first {
			entered <- struct{}{}
			<-gate
		}
	}}
	before := Stats()
	e, err := Create(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.AccountAdd(AccountConfig{Username: "bob", Domain: "127.0.0.1:1", Transport: TransportTCP, RegisterOnAdd: true}); err != nil {
		t.Fatal(err)
	}
	<-entered
	deadline := time.Now().Add(10 * time.Second)
	for Stats().EventsFromCore-before.EventsFromCore < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond) // the second event is now queued behind the stuck handler
	}
	destroyed := make(chan error, 1)
	go func() { destroyed <- e.Destroy() }()
	for !e.dead.Load() && time.Now().Before(deadline.Add(10*time.Second)) {
		time.Sleep(5 * time.Millisecond) // dg_engine_destroy (about a second) has returned; Destroy now waits for the stuck handler
	}
	close(gate)
	if err := <-destroyed; err != nil {
		t.Fatal(err)
	}
	fromCore := Stats().EventsFromCore - before.EventsFromCore
	mu.Lock()
	defer mu.Unlock()
	t.Logf("core emitted %d events, consumer received %d", fromCore, delivered)
	if delivered != 1 || fromCore < 2 {
		t.Errorf("delivered %d of %d: queued leftovers must be discarded, the one in the handler completes", delivered, fromCore)
	}
}

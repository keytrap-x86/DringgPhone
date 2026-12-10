package dgcore

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"unsafe"
)

// Tests in this file need no core library.

// The registration table (bindings) must contain EXACTLY the functions the header declares: a function
// added to the header and forgotten in the binding fails here, and so does a stale entry. (The older
// TestHeaderContract only proves that names used in the sources exist in the header.)
func TestEveryHeaderFunctionIsBound(t *testing.T) {
	h := readHeader(t)
	decl := map[string]bool{}
	for _, d := range regexp.MustCompile(`DG_CALL\s+(dg_[a-z0-9_]+)\s*\(`).FindAllStringSubmatch(h, -1) {
		decl[d[1]] = true
	}
	for _, d := range declarationsWithoutCall(h) {
		t.Errorf("%s is declared without DG_CALL (the binding cannot see it)", d)
	}
	bound := map[string]bool{}
	for _, b := range bindings() {
		if bound[b.name] {
			t.Errorf("%s is registered twice", b.name)
		}
		bound[b.name] = true
		if b.fptr == nil {
			t.Errorf("%s has no function field", b.name)
		}
	}
	var missing, stale []string
	for n := range decl {
		if !bound[n] {
			missing = append(missing, n)
		}
	}
	for n := range bound {
		if !decl[n] {
			stale = append(stale, n)
		}
	}
	sort.Strings(missing)
	sort.Strings(stale)
	if len(missing) > 0 || len(stale) > 0 {
		t.Errorf("header functions not bound: %v; bound but not in the header: %v", missing, stale)
	}
	// bound == declared is asserted above (no missing, no stale); the count is only logged.
	t.Logf("header declares %d functions, %d are bound (39 with dg_call_get_audio_level; 38 when this test was written)", len(decl), len(bound))
}

var (
	declLineRE    = regexp.MustCompile(`(?m)^(?:DG_API\s+)?(?:const\s+)?[A-Za-z_][A-Za-z0-9_]*\s*\*?\s*(?:DG_CALL\s+)?(dg_[a-z0-9_]+)\s*\(`)
	declAPILineRE = regexp.MustCompile(`(?m)^\s*DG_API[^;{]*?\b(dg_[a-z0-9_]+)\s*\(`)
	declCallRE    = regexp.MustCompile(`DG_CALL\s+(dg_[a-z0-9_]+)\s*\(`)
)

// declarationsWithoutCall lists the dg_ functions the header text declares (a line that starts with DG_API,
// or with a return type and a dg_ name at column 0) WITHOUT the DG_CALL macro: the registration regexp
// would not see them and they would stay unbound.
func declarationsWithoutCall(h string) []string {
	with := map[string]bool{}
	for _, d := range declCallRE.FindAllStringSubmatch(h, -1) {
		with[d[1]] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, re := range []*regexp.Regexp{declLineRE, declAPILineRE} {
		for _, d := range re.FindAllStringSubmatch(h, -1) {
			if !with[d[1]] && !seen[d[1]] {
				seen[d[1]] = true
				out = append(out, d[1])
			}
		}
	}
	sort.Strings(out)
	return out
}

func TestDeclarationScanFindsAFunctionWithoutDGCall(t *testing.T) {
	h := "DG_API int DG_CALL dg_ok(void);\nDG_API int dg_bad1(void);\nint dg_bad2(int x);\nDG_API const char *dg_bad3(void);\n" +
		"typedef void (DG_CALL *dg_event_cb)(int);\n#define DG_API\n/* dg_in_comment(x) */\n"
	if got := declarationsWithoutCall(h); !reflect.DeepEqual(got, []string{"dg_bad1", "dg_bad2", "dg_bad3"}) {
		t.Errorf("got %v", got)
	}
}

// Every enum value and limit that the Go side mirrors is read from the header text, so a renumbered or
// added value fails here.
func TestHeaderEnumsAndLimitsMatchTheGoConstants(t *testing.T) {
	h := readHeader(t)
	vals := map[string]int64{}
	for _, m := range regexp.MustCompile(`\b(DG_[A-Z0-9_]+)\s*=\s*(-?\d+)`).FindAllStringSubmatch(h, -1) {
		v, _ := strconv.ParseInt(m[2], 10, 64)
		vals[m[1]] = v
	}
	for _, m := range regexp.MustCompile(`(?m)^#define\s+(DG_[A-Z0-9_]+)\s+\(?(-?\d+)\)?`).FindAllStringSubmatch(h, -1) {
		v, _ := strconv.ParseInt(m[2], 10, 64)
		vals[m[1]] = v
	}
	want := map[string]int64{
		"DG_OK": int64(OK), "DG_ERR_INVALID_ARG": int64(ErrInvalidArg), "DG_ERR_INVALID_STATE": int64(ErrInvalidState),
		"DG_ERR_NOT_FOUND": int64(ErrNotFound), "DG_ERR_ALREADY_EXISTS": int64(ErrAlreadyExists),
		"DG_ERR_ABI_MISMATCH": int64(ErrABIMismatch), "DG_ERR_SIP": int64(ErrSIP), "DG_ERR_MEDIA": int64(ErrMedia),
		"DG_ERR_STORAGE": int64(ErrStorage), "DG_ERR_LIMIT": int64(ErrLimit), "DG_ERR_INTERNAL": int64(ErrInternal),
		"DG_LOG_ERROR": int64(LogError), "DG_LOG_WARN": int64(LogWarn), "DG_LOG_INFO": int64(LogInfo),
		"DG_LOG_DEBUG": int64(LogDebug), "DG_LOG_TRACE": int64(LogTrace),
		"DG_TRANSPORT_UDP": int64(TransportUDP), "DG_TRANSPORT_TCP": int64(TransportTCP), "DG_TRANSPORT_TLS": int64(TransportTLS),
		"DG_SRTP_DISABLED": int64(SRTPDisabled), "DG_SRTP_OPTIONAL": int64(SRTPOptional), "DG_SRTP_MANDATORY": int64(SRTPMandatory),
		"DG_REG_NONE": int64(RegNone), "DG_REG_IN_PROGRESS": int64(RegInProgress), "DG_REG_REGISTERED": int64(RegRegistered),
		"DG_REG_FAILED":      int64(RegFailed),
		"DG_EVENT_REG_STATE": int64(EventRegState), "DG_EVENT_CALL_STATE": int64(EventCallState),
		"DG_EVENT_CALL_MEDIA": int64(EventCallMedia), "DG_EVENT_DTMF": int64(EventDTMF),
		"DG_EVENT_AUDIO_DEVICES_CHANGED": int64(EventAudioDevicesChged), "DG_EVENT_CALL_TRANSFER": int64(EventCallTransfer),
		"DG_EVENT_HISTORY_CHANGED": int64(EventHistoryChanged), "DG_EVENT_AUDIO_STATE": int64(EventAudioState),
		"DG_EVENT_PRESENCE":       int64(EventPresence),
		"DG_EVENT_CALL_RECORDING": int64(EventCallRecording),
		"DG_TLS_TRUST_SYSTEM": int64(TLSTrustSystem), "DG_TLS_TRUST_FILE_ONLY": int64(TLSTrustFileOnly),
		"DG_AUDIO_SESSION_AUTOMATIC": int64(AudioSessionAutomatic), "DG_AUDIO_SESSION_APP_CONTROLLED": int64(AudioSessionAppControlled),
		"DG_AVAILABILITY_AVAILABLE": int64(AvailabilityAvailable), "DG_AVAILABILITY_BUSY": int64(AvailabilityBusy),
		"DG_AVAILABILITY_AWAY": int64(AvailabilityAway), "DG_AVAILABILITY_DO_NOT_DISTURB": int64(AvailabilityDoNotDisturb),
		"DG_AUDIO_DEVICE_DEFAULT": int64(DeviceDefault), "DG_ABI_VERSION": ABIVersion, "DG_INVALID_ID": int64(InvalidID),
		"DG_CALL_IDLE": int64(CallIdle), "DG_CALL_DIALING": int64(CallDialing), "DG_CALL_INCOMING": int64(CallIncoming),
		"DG_CALL_RINGING": int64(CallRinging), "DG_CALL_CONNECTING": int64(CallConnecting), "DG_CALL_ACTIVE": int64(CallActive),
		"DG_CALL_ENDED": int64(CallEnded), "DG_DIR_OUTGOING": int64(DirOutgoing), "DG_DIR_INCOMING": int64(DirIncoming),
		"DG_MEDIA_NONE": int64(MediaNone), "DG_MEDIA_ACTIVE": int64(MediaActive), "DG_MEDIA_LOCAL_HOLD": int64(MediaLocalHold),
		"DG_MEDIA_REMOTE_HOLD": int64(MediaRemoteHold), "DG_MEDIA_ERROR": int64(MediaError),
		"DG_PRESENCE_UNKNOWN": int64(PresenceUnknown), "DG_PRESENCE_AVAILABLE": int64(PresenceAvailable),
		"DG_PRESENCE_BUSY": int64(PresenceBusy), "DG_PRESENCE_AWAY": int64(PresenceAway), "DG_PRESENCE_OFFLINE": int64(PresenceOffline),
		"DG_PRESENCE_RINGING": int64(PresenceRinging), "DG_PRESENCE_IN_CALL": int64(PresenceInCall),
		"DG_TRANSFER_NONE": int64(TransferNone), "DG_TRANSFER_REQUESTED": int64(TransferRequested),
		"DG_TRANSFER_ACCEPTED": int64(TransferAccepted), "DG_TRANSFER_PROGRESS": int64(TransferProgress),
		"DG_TRANSFER_SUCCEEDED": int64(TransferSucceeded), "DG_TRANSFER_FAILED": int64(TransferFailed),
		"DG_AUDIO_STATE_NONE": int64(AudioStateNone), "DG_AUDIO_STATE_OPENING": int64(AudioStateOpening),
		"DG_AUDIO_STATE_OPEN": int64(AudioStateOpen), "DG_AUDIO_STATE_FAILED": int64(AudioStateFailed),
		"DG_AUDIO_STATE_CLOSED": int64(AudioStateClosed), "DG_AUDIO_STATE_WAITING_FOR_SESSION": int64(AudioStateWaitingForSession),
		"DG_RECORDING_NONE": int64(RecordingNone), "DG_RECORDING_ACTIVE": int64(RecordingActive),
		"DG_RECORDING_STOPPED": int64(RecordingStopped), "DG_RECORDING_FAILED": int64(RecordingFailed),
		"DG_MAX_CALLS": MaxCalls, "DG_MAX_PRESENCE_SUBSCRIPTIONS": MaxPresenceSubscription,
		"DG_MAX_SAVED_ACCOUNTS": MaxSavedAccounts, "DG_HISTORY_MAX_ROWS": HistoryMaxRows, "DG_UUID_SIZE": UUIDSize,
	}
	// The other direction: every enumerator and numeric DG_* define of the header must be mirrored. A new
	// DG_ERR_*, event type, state or limit fails here until the Go side (and this table) know it.
	var unmirrored []string
	for name := range vals {
		if _, ok := want[name]; !ok {
			unmirrored = append(unmirrored, name)
		}
	}
	sort.Strings(unmirrored)
	if len(unmirrored) > 0 {
		t.Errorf("header constants without a Go mirror in this test: %v", unmirrored)
	}
	if len(vals) < 60 {
		t.Errorf("the header parse found only %d constants: the regexps no longer match", len(vals))
	}
	for name, got := range want {
		hv, ok := vals[name]
		if !ok {
			t.Errorf("%s not found in the header (regexp or rename?)", name)
			continue
		}
		if hv != got {
			t.Errorf("%s: header %d, Go constant %d", name, hv, got)
		}
	}
}

func TestSetFixedLimitsAreEnforcedNotTruncated(t *testing.T) {
	// Rust: fixed.rs exact_fit_without_nul_is_rejected_one_byte_less_fits, multibyte_values_are_never_cut,
	// rest_is_zeroed_and_empty_is_empty, embedded_nul_is_rejected.
	garbage := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = 0x7f
		}
		return b
	}
	a := garbage(8)
	var ce *Error
	if err := setFixed("op", a, "12345678", "f"); !errors.As(err, &ce) || ce.Status != ErrInvalidArg || !strings.Contains(ce.Message, "at most 7") {
		t.Fatalf("exact fit: %v", err)
	}
	if err := setFixed("op", a, "1234567", "f"); err != nil || fixedString(a) != "1234567" || a[7] != 0 {
		t.Fatalf("one byte less: %v %q", err, a)
	}
	b := garbage(8)
	_ = setFixed("op", b, "ab", "f")
	for _, c := range b[2:] {
		if c != 0 {
			t.Fatal("rest not zeroed")
		}
	}
	_ = setFixed("op", b, "", "f")
	if fixedString(b) != "" {
		t.Fatal("empty not empty")
	}
	m := garbage(8)
	if err := setFixed("op", m, "ééé!", "f"); err != nil || fixedString(m) != "ééé!" {
		t.Fatalf("multibyte: %v", err)
	}
	if err := setFixed("op", m, "éééé", "f"); err == nil || fixedString(m) != "ééé!" {
		t.Fatalf("a failed set must leave the old value: %v %q", err, m)
	}
	if err := setFixed("op", garbage(4), "😀", "f"); err == nil {
		t.Fatal("4-byte char needs 5 bytes")
	}
	if err := setFixed("op", garbage(5), "😀", "f"); err != nil {
		t.Fatal(err)
	}
	if err := setFixed("op", garbage(8), "a\x00b", "name"); err == nil || !strings.Contains(err.Error(), "name") || !strings.Contains(err.Error(), "NUL") {
		t.Fatalf("embedded NUL: %v", err)
	}
}

func TestFixedStringIsBoundedAndRepairsUTF8(t *testing.T) {
	if got := fixedString([]byte("abcd")); got != "abcd" {
		t.Fatal(got) // no terminator: stops at the array end
	}
	if got := fixedString([]byte{'x', 0, 'y', 0, 0}); got != "x" {
		t.Fatal(got)
	}
	got := fixedString([]byte{'o', 0xff, 'k', 0xc3, 0, 0})
	if got != "o�k�" || !utf8.ValidString(got) {
		t.Fatalf("%q", got)
	}
}

func TestSavedAccountToCLimitsAndRoundTrip(t *testing.T) {
	// Rust: storage.rs saved_account_round_trips_through_the_c_struct + saved_account_limits_are_enforced_not_truncated.
	a := SavedAccount{UUID: "123e4567-e89b-42d3-a456-426614174000", DisplayName: "Alice ✓", Username: "alice", Domain: "sip.example.com:5061",
		AuthUsername: "alice-auth", OutboundProxy: "proxy.example.com", Transport: TransportTLS, SRTP: SRTPMandatory,
		RegExpirySec: 600, Enabled: false, SortOrder: -3}
	c, err := a.toC()
	if err != nil {
		t.Fatal(err)
	}
	if got := savedFromC(&c); got != a {
		t.Fatalf("round trip: %+v != %+v", got, a)
	}
	c.Transport = 9
	if savedFromC(&c).Transport != Transport(9) {
		t.Fatal("unnamed transport value must survive")
	}
	ok := SavedAccount{Username: strings.Repeat("u", 127), Domain: strings.Repeat("d", 255)}
	if _, err := ok.toC(); err != nil {
		t.Fatalf("127/255 fit exactly: %v", err)
	}
	for _, row := range []struct {
		field string
		mod   func(*SavedAccount)
	}{
		{"username", func(a *SavedAccount) { a.Username = strings.Repeat("u", 128) }},
		{"domain", func(a *SavedAccount) { a.Domain = strings.Repeat("d", 256) }},
		{"outbound_proxy", func(a *SavedAccount) { a.OutboundProxy = strings.Repeat("p", 256) }},
		{"display_name", func(a *SavedAccount) { a.DisplayName = strings.Repeat("é", 64) }},
		{"uuid", func(a *SavedAccount) { a.UUID = strings.Repeat("x", 40) }},
		{"auth_username", func(a *SavedAccount) { a.AuthUsername = strings.Repeat("a", 128) }},
	} {
		x := SavedAccount{Username: "u", Domain: "d"}
		row.mod(&x)
		var ce *Error
		if _, err := x.toC(); !errors.As(err, &ce) || ce.Status != ErrInvalidArg || !strings.Contains(ce.Message, row.field) {
			t.Errorf("%s: %v", row.field, err)
		}
	}
	if _, err := (SavedAccount{Username: "u", Domain: "d", DisplayName: strings.Repeat("é", 63)}).toC(); err != nil {
		t.Errorf("126 bytes fit: %v", err)
	}
}

func TestHistoryEntryDecodesHostileArrays(t *testing.T) {
	// Rust: storage.rs history_entry_decodes_hostile_arrays.
	var c cHistoryEntry
	c.ID, c.DurationMs = 5, -1
	for i := range c.RemoteURI {
		c.RemoteURI[i] = 'a' // no terminator
	}
	c.RemoteDisplay[0] = 0xff
	h := historyFromC(&c)
	if len(h.RemoteURI) != 256 || h.RemoteDisplay != "�" || h.Duration != 0 || !h.StartedAt.IsZero() || h.AccountUUID != "" {
		t.Fatalf("%+v", h)
	}
	c.DurationMs, c.StartedAt = 3500, 1_700_000_000_123
	h = historyFromC(&c)
	if h.Duration != 3500*time.Millisecond || h.StartedAt.UnixMilli() != 1_700_000_000_123 {
		t.Fatalf("%+v", h)
	}
}

func TestReadFullDeviceGrowsTheBufferAndKeepsMatchingMetadata(t *testing.T) {
	// Rust: audio.rs full_name_survives_buffer_growth_and_comes_with_matching_metadata.
	expected := "Sortie audio de l’ordinateur distant — " + strings.Repeat("Écouteurs ", 40) + "USB"
	calls := 0
	dev, err := readFullDevice(0, func(d *cAudioDevice, name []byte, required *uint32) error {
		calls++
		*required = uint32(len(expected) + 1)
		if len(name) < int(*required) {
			d.ID = 99 // an unsuccessful read's metadata must not escape
			return &Error{Op: "x", Status: ErrLimit, Message: "buffer too small"}
		}
		d.ID, d.OutputChannels = 7, 2
		copy(name, expected)
		name[len(expected)] = 0
		return nil
	})
	if err != nil || calls != 2 || dev.ID != 7 || dev.OutputChannels != 2 || dev.Name != expected {
		t.Fatalf("calls=%d dev=%+v err=%v", calls, dev, err)
	}
	// A name whose size keeps changing gives up after 4 attempts.
	n := 0
	_, err = readFullDevice(0, func(d *cAudioDevice, name []byte, required *uint32) error {
		n++
		*required = uint32(len(name) + 100)
		return &Error{Op: "x", Status: ErrLimit}
	})
	var ce *Error
	if !errors.As(err, &ce) || ce.Status != ErrLimit || n != 4 {
		t.Fatalf("attempts=%d err=%v", n, err)
	}
	// Rust: a_disconnected_device_is_not_returned_with_a_stale_name.
	_, err = readFullDevice(0, func(*cAudioDevice, []byte, *uint32) error { return &Error{Op: "x", Status: ErrNotFound} })
	if !errors.As(err, &ce) || ce.Status != ErrNotFound {
		t.Fatalf("%v", err)
	}
}

func TestArgumentsWithNULAreRefusedBeforeTheCore(t *testing.T) {
	e := newEngine(Config{OnEvent: func(Event) {}}) // no core: the check must come first
	defer e.shutdownGo()
	for name, f := range map[string]func() error{
		"username": func() error { _, err := e.AccountAdd(AccountConfig{Username: "a\x00b", Domain: "d"}); return err },
		"password": func() error {
			_, err := e.AccountAdd(AccountConfig{Username: "a", Domain: "d", Password: "p\x00w"})
			return err
		},
		"push.prid": func() error {
			_, err := e.AccountAdd(AccountConfig{Username: "a", Domain: "d", Push: &PushParams{PRID: "x\x00"}})
			return err
		},
		"destination": func() error { _, err := e.CallMake(1, "6\x0000"); return err },
		"digits":      func() error { return e.CallSendDTMF(1, "1\x002") },
		"uuid":        func() error { return e.SavedAccountDelete("a\x00b") },
	} {
		var ce *Error
		err := f()
		if !errors.As(err, &ce) || ce.Status != ErrInvalidArg || !strings.Contains(ce.Message, name) || !strings.Contains(ce.Message, "NUL") {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(fmt.Sprint(err), "pw") {
			t.Errorf("%s: error text leaks the value: %v", name, err)
		}
	}
	if _, err := buildConfigForTest(Config{UserAgent: "x\x00y"}); err == nil {
		t.Error("NUL in user agent must be refused")
	}
}

func buildConfigForTest(c Config) (cEngineConfig, error) {
	cc, _, err := buildEngineConfig(c)
	return cc, err
}

// Parity: ENG-059.
func TestEngineConfigMarshalsEveryField(t *testing.T) {
	cfg := Config{UserAgent: "ua/1", LogLevel: LogWarn, NullAudio: true, DBPath: "/tmp/x.db", UDPPort: 5060, TCPPort: 5061, TLSPort: 5062,
		EnableTLS: true, TLSCAFile: "/tmp/ca.pem", TLSTrustMode: TLSTrustFileOnly, TLSInsecureSkipVerify: true, StunServer: "stun.example.org:3478",
		DNSServers: []string{"192.0.2.53", "[2001:db8::53]:5353"}, AudioSessionMode: AudioSessionAppControlled}
	cc, keep, err := buildEngineConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_ = keep
	if cc.StructSize != uint32(unsafe.Sizeof(cEngineConfig{})) || cc.ABIVersion != ABIVersion || cc.LogLevel != int32(LogWarn) ||
		cc.UDPPort != 5060 || cc.TCPPort != 5061 || cc.TLSPort != 5062 || cc.EnableTLS != 1 || cc.NullAudio != 1 ||
		cc.TLSInsecureSkipVerify != 1 || cc.TLSTrustMode != 1 || cc.AudioSessionMode != 1 || cc.Reserved0 != 0 {
		t.Fatalf("%+v", cc)
	}
	for name, got := range map[*byte]string{cc.UserAgent: "ua/1", cc.TLSCAFile: "/tmp/ca.pem", cc.StunServer: "stun.example.org:3478",
		cc.DNSServers: "192.0.2.53,[2001:db8::53]:5353", cc.DBPath: "/tmp/x.db"} {
		if goString(name) != got {
			t.Errorf("string field %q != %q", goString(name), got)
		}
	}
	empty, _, _ := buildEngineConfig(Config{})
	if empty.UserAgent != nil || empty.DNSServers != nil || empty.DBPath != nil || empty.TLSCAFile != nil || empty.StunServer != nil {
		t.Errorf("empty strings must be NULL: %+v", empty)
	}
}

func TestAccountConfigRedactsPushTokenAndPrintsNewFields(t *testing.T) {
	c := AccountConfig{Username: "bob", Domain: "d", Password: "pw-secret", UUID: "u", OutboundProxy: "proxy",
		Push: &PushParams{Provider: "apns", Param: "team.app.voip", PRID: "TOKEN-SECRET-0123"}}
	for _, f := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
		out := fmt.Sprintf(f, c)
		if strings.Contains(out, "pw-secret") || strings.Contains(out, "TOKEN-SECRET") {
			t.Errorf("%s leaks: %s", f, out)
		}
	}
	if s := c.String(); !strings.Contains(s, "apns") || !strings.Contains(s, "proxy") {
		t.Errorf("non-secret fields missing: %s", s)
	}
}

func TestErrorTextWorksBeforeTheLibraryIsLoaded(t *testing.T) {
	if got := (&Error{Op: "dg_x", Status: ErrNotFound, Message: "m"}).Error(); !strings.Contains(got, "dg_x") || !strings.Contains(got, "(3)") || !strings.Contains(got, "m") {
		t.Fatal(got)
	}
	if statusName(Status(777)) == "" {
		t.Fatal("unknown status must still have a name")
	}
}

// The byte copy of a password is zeroed after the call (best effort: the caller's Go string cannot be).
func TestSecretStrCopyIsZeroedByWipe(t *testing.T) {
	p, wipe, err := secretStr("op", "password", "s3cr3t-value")
	if err != nil || p == nil {
		t.Fatal(err)
	}
	view := unsafe.Slice(p, len("s3cr3t-value")+1)
	if string(view[:12]) != "s3cr3t-value" || view[12] != 0 {
		t.Fatalf("copy: %q", view)
	}
	wipe()
	for i, b := range view {
		if b != 0 {
			t.Fatalf("byte %d not zeroed: %q", i, view)
		}
	}
	if p, w, err := secretStr("op", "password", ""); p != nil || err != nil {
		t.Errorf("empty password is NULL: %v %v", p, err)
	} else {
		w() // no-op, must not panic
	}
	if _, _, err := secretStr("op", "password", "a\x00b"); err == nil || strings.Contains(err.Error(), "\x00") {
		t.Errorf("NUL: %v", err)
	}
}

// AccountAdd wipes the C copy even when the core call fails: AccountAdd on a destroyed engine returns
// ErrDestroyed after the copy was made; the wipe is deferred, so nothing observable remains (checked through
// the exported behaviour only: no panic, error type).
func TestAccountAddOnADestroyedEngineFailsCleanly(t *testing.T) {
	e := newEngine(Config{OnEvent: func(Event) {}})
	e.destroyed = true
	defer e.shutdownGo()
	if _, err := e.AccountAdd(AccountConfig{Username: "u", Domain: "d", Password: "pw"}); err != ErrDestroyed {
		t.Fatalf("%v", err)
	}
}

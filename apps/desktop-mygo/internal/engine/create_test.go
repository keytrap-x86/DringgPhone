package engine

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/dgcore"
)

func ce(status dgcore.Status, msg string) error {
	return &dgcore.Error{Op: "dg_engine_create", Status: status, Message: msg}
}

func devIdentity() platform.AppIdentity {
	return platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
}

func testOpts() Options { return NewOptions(devIdentity(), domain.Some("/base")) }

type seenCfg struct{ tls, db, skip bool }

// Rust: lib.rs::config_has_tls_with_system_trust_never_skip_verify_and_identity_database
// Parity: ENG-012, ENG-013, ENG-014, ENG-059.
func TestConfigHasTlsWithSystemTrustNeverSkipVerifyAndIdentityDatabase(t *testing.T) {
	c := testOpts().EngineConfig()
	if !c.EnableTLS || c.TLSInsecureSkipVerify {
		t.Errorf("TLS must be on and verified: %+v", c)
	}
	if c.TLSTrustMode != dgcore.TLSTrustSystem {
		t.Errorf("trust mode %d", c.TLSTrustMode)
	}
	if want := filepath.Join("/base", "DringgPhoneDesktop.dev", "dringg.sqlite"); c.DBPath != want {
		t.Errorf("db path %q, want %q", c.DBPath, want)
	}
	if runtime.GOOS != "windows" && len(c.DNSServers) != 0 {
		t.Errorf("macOS/Linux: the core discovers DNS servers, got %v", c.DNSServers)
	}
	o := testOpts()
	o.DataBaseDir = domain.None[string]()
	if o.EngineConfig().DBPath != "" || o.DatabasePath().IsSome() {
		t.Error("no base directory means no database")
	}
	// The rest of NewOptions (ENG-012): user agent, log level Warn, no extra CA, audio on.
	d := testOpts()
	if d.UserAgent != "DringgPhone-desktop/dev" || d.LogLevel != dgcore.LogWarn || d.ExtraCAFile.IsSome() || d.NullAudio {
		t.Errorf("defaults: %+v", d)
	}
	x := testOpts()
	x.ExtraCAFile, x.NullAudio, x.DNSServers = domain.Some("/ca.pem"), true, []string{"192.0.2.1"}
	if c := x.EngineConfig(); c.TLSCAFile != "/ca.pem" || !c.NullAudio || !reflect.DeepEqual(c.DNSServers, []string{"192.0.2.1"}) || c.TLSInsecureSkipVerify {
		t.Errorf("%+v", c)
	}
}

// Rust: lib.rs::tls_failure_falls_back_without_tls_and_keeps_the_reason
// Parity: ENG-008, ENG-070.
func TestTlsFailureFallsBackWithoutTlsAndKeepsTheReason(t *testing.T) {
	var seen []seenCfg
	mk := func(c dgcore.Config) (struct{}, error) {
		seen = append(seen, seenCfg{c.EnableTLS, c.DBPath != "", c.TLSInsecureSkipVerify})
		if c.EnableTLS {
			return struct{}{}, ce(dgcore.ErrInvalidState, "no system trust store")
		}
		return struct{}{}, nil
	}
	m, err := createWithFallbacks(i18n.Localizer{}, testOpts().EngineConfig(), mk)
	if err != nil {
		t.Fatal(err)
	}
	if m.tls != domain.TLSUnavailable("no system trust store") {
		t.Errorf("tls = %#v", m.tls)
	}
	if !m.persistence.IsEnabled() {
		t.Errorf("persistence = %#v", m.persistence)
	}
	if want := []seenCfg{{true, true, false}, {false, true, false}}; !reflect.DeepEqual(seen, want) {
		t.Errorf("attempts %v, want %v (never skip-verify)", seen, want)
	}
}

// Rust: lib.rs::storage_failure_falls_back_without_database
// Parity: ENG-007.
func TestStorageFailureFallsBackWithoutDatabase(t *testing.T) {
	mk := func(c dgcore.Config) (struct{}, error) {
		if c.DBPath != "" {
			return struct{}{}, ce(dgcore.ErrStorage, "file is not a database")
		}
		return struct{}{}, nil
	}
	m, err := createWithFallbacks(i18n.Localizer{}, testOpts().EngineConfig(), mk)
	if err != nil {
		t.Fatal(err)
	}
	if m.tls != domain.TLSAvailable() {
		t.Errorf("tls = %#v", m.tls)
	}
	// The path text uses the platform's separator, as in Rust's test.
	path := filepath.Join("/base", "DringgPhoneDesktop.dev", "dringg.sqlite")
	if want := domain.PersistenceUnavailable(path, "file is not a database"); m.persistence != want {
		t.Errorf("persistence = %#v, want %#v", m.persistence, want)
	}
}

// Rust: lib.rs::already_exists_is_not_masked
// Parity: ENG-076.
func TestAlreadyExistsIsNotMasked(t *testing.T) {
	mk := func(dgcore.Config) (struct{}, error) { return struct{}{}, ce(dgcore.ErrAlreadyExists, "") }
	_, err := createWithFallbacks(i18n.Localizer{}, testOpts().EngineConfig(), mk)
	if s, ok := statusOf(err); !ok || s != dgcore.ErrAlreadyExists {
		t.Fatalf("err = %v", err)
	}
}

// Parity: ENG-008, ENG-009, ENG-010, ENG-070.
func TestFallbackPolicyRowsBeyondTheRustTests(t *testing.T) {
	cfg := testOpts().EngineConfig()
	cfg.TLSCAFile = "/extra-ca.pem"
	cfg.TLSInsecureSkipVerify = true // never produced by Options, but the retry must clear it

	// ENG-008: AlreadyExists / Storage of the TLS attempt are returned, no second attempt.
	for _, st := range []dgcore.Status{dgcore.ErrAlreadyExists} {
		n := 0
		nodb := cfg
		nodb.DBPath = ""
		_, err := createWithFallbacks(i18n.Localizer{}, nodb, func(dgcore.Config) (int, error) { n++; return 0, ce(st, "x") })
		if err == nil || n != 1 {
			t.Errorf("status %d: attempts %d err %v", st, n, err)
		}
	}
	// The TLS retry drops the CA file and the skip flag.
	var second dgcore.Config
	calls := 0
	nodb := cfg
	nodb.DBPath = ""
	m, err := createWithFallbacks(i18n.Localizer{}, nodb, func(c dgcore.Config) (int, error) {
		calls++
		if calls == 2 {
			second = c
		}
		if c.EnableTLS {
			return 0, ce(dgcore.ErrMedia, "")
		}
		return 1, nil
	})
	if err != nil || second.EnableTLS || second.TLSCAFile != "" || second.TLSInsecureSkipVerify {
		t.Errorf("retry config %+v err %v", second, err)
	}
	// An empty message uses the name of the status (Rust: the Debug of the code).
	if m.tls != domain.TLSUnavailable("Media") || !m.persistence.IsDisabled() {
		t.Errorf("tls %#v persistence %#v", m.tls, m.persistence)
	}
	// ENG-010: errors of the second (no-TLS) attempt are returned as they are.
	_, err = createWithFallbacks(i18n.Localizer{}, nodb, func(c dgcore.Config) (int, error) {
		if c.EnableTLS {
			return 0, ce(dgcore.ErrInvalidState, "first")
		}
		return 0, ce(dgcore.ErrAlreadyExists, "second")
	})
	var d *dgcore.Error
	if !errors.As(err, &d) || d.Status != dgcore.ErrAlreadyExists || d.Message != "second" {
		t.Errorf("second attempt error: %v", err)
	}
	// Storage on the database attempt -> the whole TLS policy again without database; the second pass's
	// own Storage error is returned (no third pass).
	n := 0
	_, err = createWithFallbacks(i18n.Localizer{}, testOpts().EngineConfig(), func(dgcore.Config) (int, error) { n++; return 0, ce(dgcore.ErrStorage, "s") })
	if err == nil || n != 2 {
		t.Errorf("attempts %d err %v", n, err)
	}
	// ENG-009: TLS disabled in the configuration -> one attempt, localized reason.
	off := testOpts().EngineConfig()
	off.EnableTLS, off.DBPath = false, ""
	calls = 0
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	m2, err := createWithFallbacks(fr, off, func(c dgcore.Config) (int, error) { calls++; return 0, nil })
	if err != nil || calls != 1 || !m2.tls.IsUnavailable() || m2.tls.Reason() != fr.T(i18n.TlsDisabledInConfiguration) || m2.tls.Reason() == "" {
		t.Errorf("tls-off: calls %d %#v %v", calls, m2.tls, err)
	}
	if en, _ := createWithFallbacks(i18n.Localizer{}, off, func(dgcore.Config) (int, error) { return 0, nil }); en.tls.Reason() == m2.tls.Reason() {
		t.Error("the TLS-disabled reason must be localized")
	}
	// A non-binding error (not a dg_* status) is treated like any other TLS failure and keeps its text.
	m3, err := createWithFallbacks(i18n.Localizer{}, nodb, func(c dgcore.Config) (int, error) {
		if c.EnableTLS {
			return 0, errors.New("boom")
		}
		return 0, nil
	})
	if err != nil || m3.tls != domain.TLSUnavailable("boom") {
		t.Errorf("%#v %v", m3.tls, err)
	}
}

// Parity: ENG-006.
func TestAlreadyExistsIsRetriedForFiveSecondsThenReported(t *testing.T) {
	cfg := testOpts().EngineConfig()
	cfg.DBPath = ""
	clock := time.Unix(1000, 0)
	var slept []time.Duration
	now := func() time.Time { return clock }
	sleep := func(d time.Duration) { slept = append(slept, d); clock = clock.Add(d) }

	n := 0
	m, err := createRetrying(i18n.Localizer{}, cfg, func(dgcore.Config) (int, error) {
		n++
		if n <= 3 {
			return 0, ce(dgcore.ErrAlreadyExists, "an engine already exists")
		}
		return 7, nil
	}, now, sleep)
	if err != nil || m.engine != 7 || len(slept) != 3 || slept[0] != 50*time.Millisecond {
		t.Fatalf("n=%d slept=%v err=%v", n, slept, err)
	}

	slept = nil
	_, err = createRetrying(i18n.Localizer{}, cfg, func(dgcore.Config) (int, error) { return 0, ce(dgcore.ErrAlreadyExists, "x") }, now, sleep)
	if s, _ := statusOf(err); s != dgcore.ErrAlreadyExists {
		t.Fatalf("err = %v", err)
	}
	var total time.Duration
	for _, d := range slept {
		total += d
	}
	if total < 5*time.Second || total > 5*time.Second+100*time.Millisecond || len(slept) != 100 {
		t.Errorf("retried for %v in %d sleeps, want 5 s in 100", total, len(slept))
	}

	// Any other error is not retried.
	slept = nil
	_, err = createRetrying(i18n.Localizer{}, cfg, func(dgcore.Config) (int, error) { return 0, ce(dgcore.ErrInvalidArg, "x") }, now, sleep)
	if err == nil || len(slept) != 0 {
		t.Errorf("slept %v err %v", slept, err)
	}
}

// Parity: ENG-006.
func TestCreateFailureIsAPresentableStartEngineError(t *testing.T) {
	opts := testOpts()
	opts.DataBaseDir = domain.None[string]()
	_, err := createWith(opts, hooks{now: time.Now, sleep: func(time.Duration) {}, load: func(string) error { return dgcore.ErrNotLoaded }, config: func(c dgcore.Config) dgcore.Config { return c }})
	var se *StartError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v", err)
	}
	if se.Presentable.Title != domain.FailedTitle(opts.Loc, i18n.ActionStartEngine) || !strings.Contains(se.Presentable.Title, "failed") || se.Engine.Kind != domain.ErrOther || !strings.Contains(se.Presentable.Detail, "not loaded") {
		t.Errorf("%+v", se)
	}
	var ee domain.EngineError
	if !errors.As(err, &ee) || ee != se.Engine {
		t.Errorf("errors.As must reach the EngineError: %v", ee)
	}
	if code, ok := se.Presentable.Code.Get(); !ok || code != domain.ErrOther {
		t.Errorf("code %v", se.Presentable.Code)
	}
}

// Parity: ENG-019.
func TestPrepareDataDirCreatesTheFolderWithMode0700(t *testing.T) {
	base := t.TempDir()
	db := filepath.Join(base, "nested", "dir", "dringg.sqlite")
	prepareDataDir(db)
	st, err := os.Stat(filepath.Dir(db))
	if err != nil || !st.IsDir() {
		t.Fatalf("%v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
	if _, err := os.Stat(db); err == nil {
		t.Error("the database file is created by the core, not by the adapter")
	}
	prepareDataDir(filepath.Join(base, "nested", "dir", "again.sqlite")) // existing folder: no error, no panic
}

// The Windows trust bundle logic (windows_trust.rs) runs on every OS with an injected root source; only
// reading the Windows store is Windows-only.
// Parity: ENG-016, ENG-017, ENG-018.
func TestTrustBundleIsWrittenAndSwitchesToFileOnly(t *testing.T) {
	dir := t.TempDir()
	cfg := dgcore.Config{DBPath: filepath.Join(dir, "dringg.sqlite"), EnableTLS: true}
	der := make([]byte, 100)
	for i := range der {
		der[i] = byte(i)
	}
	extraPath := filepath.Join(t.TempDir(), "extra.pem")
	if err := os.WriteFile(extraPath, []byte("-----BEGIN CERTIFICATE-----\nEXTRA\n-----END CERTIFICATE-----"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.TLSCAFile = extraPath
	out := configureWith(cfg, func() [][]byte { return [][]byte{der, der[:3]} })
	dest := filepath.Join(dir, "tls-windows-roots.pem")
	if out.TLSCAFile != dest || out.TLSTrustMode != dgcore.TLSTrustFileOnly {
		t.Fatalf("config: %+v", out)
	}
	b, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	want := "-----BEGIN CERTIFICATE-----\n" +
		"AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8gISIjJCUmJygpKissLS4v\n" + // 48 bytes -> 64 chars
		"MDEyMzQ1Njc4OTo7PD0+P0BBQkNERUZHSElKS0xNTk9QUVJTVFVWV1hZWltcXV5f\n" + // 48 bytes
		"YGFiYw==\n" + // 4 bytes
		"-----END CERTIFICATE-----\n" +
		"-----BEGIN CERTIFICATE-----\nAAEC\n-----END CERTIFICATE-----\n" +
		"-----BEGIN CERTIFICATE-----\nEXTRA\n-----END CERTIFICATE-----\n"
	if string(b) != want {
		t.Errorf("bundle:\n%s\nwant:\n%s", b, want)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tls-windows-roots-*")); len(left) != 0 {
		t.Errorf("temporary file left: %v", left)
	}
	// A second run replaces the bundle.
	out2 := configureWith(dgcore.Config{DBPath: cfg.DBPath}, func() [][]byte { return [][]byte{der[:3]} })
	b2, _ := os.ReadFile(dest)
	if out2.TLSCAFile != dest || string(b2) != "-----BEGIN CERTIFICATE-----\nAAEC\n-----END CERTIFICATE-----\n" {
		t.Errorf("replace: %q", b2)
	}
}

// Parity: ENG-016, ENG-018.
func TestTrustBundleLeavesSystemTrustWhenInputsAreUnusable(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "dringg.sqlite")
	one := func() [][]byte { return [][]byte{{1, 2, 3}} }
	big := make([]byte, 5*1024*1024)
	cases := []struct {
		name  string
		cfg   dgcore.Config
		roots func() [][]byte
	}{
		{"no database path", dgcore.Config{}, one},
		{"no certificates", dgcore.Config{DBPath: db}, func() [][]byte { return nil }},
		{"4097 certificates", dgcore.Config{DBPath: db}, func() [][]byte { return make([][]byte, 4097) }},
		{"one certificate of 65537 bytes", dgcore.Config{DBPath: db}, func() [][]byte { return [][]byte{make([]byte, 65537)} }},
		{"bundle above 4 MiB", dgcore.Config{DBPath: db}, func() [][]byte {
			c := make([][]byte, 0, 80)
			for i := 0; i < 80; i++ {
				c = append(c, make([]byte, 65536))
			}
			return c
		}},
		{"unreadable extra CA", dgcore.Config{DBPath: db, TLSCAFile: filepath.Join(dir, "missing.pem")}, one},
	}
	for _, c := range cases {
		if got := configureWith(c.cfg, c.roots); !reflect.DeepEqual(got, c.cfg) {
			t.Errorf("%s: config changed: %+v", c.name, got)
		}
	}
	bigFile := filepath.Join(dir, "big.pem")
	_ = os.WriteFile(bigFile, big[:1024*1024+1], 0o600)
	badFile := filepath.Join(dir, "bad.pem")
	_ = os.WriteFile(badFile, []byte{0xff, 0xfe, 'a'}, 0o600)
	for name, f := range map[string]string{"extra CA above 1 MiB": bigFile, "extra CA not UTF-8": badFile} {
		cfg := dgcore.Config{DBPath: db, TLSCAFile: f}
		if got := configureWith(cfg, one); !reflect.DeepEqual(got, cfg) {
			t.Errorf("%s: config changed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tls-windows-roots.pem")); err == nil {
		t.Error("no bundle may be written for unusable input")
	}
	// An I/O failure (the destination is a directory that cannot be replaced) removes the temporary file
	// and keeps the system trust.
	blocker := filepath.Join(dir, "tls-windows-roots.pem")
	if err := os.MkdirAll(filepath.Join(blocker, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := dgcore.Config{DBPath: db}
	if got := configureWith(cfg, one); !reflect.DeepEqual(got, cfg) {
		t.Errorf("I/O failure changed the config: %+v", got)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tls-windows-roots-*")); len(left) != 0 {
		t.Errorf("temporary file left after the failure: %v", left)
	}
}

func TestConfigureTrustIsTheIdentityOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reads the real ROOT store")
	}
	cfg := testOpts().EngineConfig()
	if got := configureTrust(cfg); !reflect.DeepEqual(got, cfg) {
		t.Errorf("changed: %+v", got)
	}
}

func testCert(t *testing.T, cn string, notBefore, notAfter time.Time, eku []x509.ExtKeyUsage) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: notBefore, NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, ExtKeyUsage: eku}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// The root filter of rustls-native-certs on Windows: time-valid and usable for server authentication,
// where "usable" is CAPI's CertGetEnhancedKeyUsage answer (certificate extension AND store-entry property).
func TestFilterRootsKeepsTimeValidServerAuthRootsOnly(t *testing.T) {
	now := time.Now()
	h := time.Hour
	all := enhancedUsage{AllUses: true}
	srv := enhancedUsage{OIDs: []string{serverAuthOID}}
	valid := testCert(t, "valid-serverauth", now.Add(-h), now.Add(h), nil)
	expired := testCert(t, "expired", now.Add(-3*h), now.Add(-h), nil)
	future := testCert(t, "future", now.Add(h), now.Add(3*h), nil)
	atEdge := testCert(t, "just-valid", now.Add(-h), now.Add(h), nil)
	entries := []rootEntry{
		{valid, srv},
		{valid, enhancedUsage{OIDs: []string{"1.3.6.1.5.5.7.3.2"}}}, // client auth only
		{valid, all}, // no restriction
		{valid, enhancedUsage{OIDs: []string{"1.3.6.1.5.5.7.3.3", "1.3.6.1.5.5.7.3.1"}}}, // serverAuth among others
		{valid, enhancedUsage{}},                            // empty list: none
		{valid, enhancedUsage{Failed: true}},                // query failed
		{valid, enhancedUsage{AllUses: true, Failed: true}}, // failure wins
		{expired, srv}, {future, all}, {[]byte("not a certificate"), all}, {nil, all},
		{atEdge, enhancedUsage{OIDs: []string{"1.3.6.1.5.5.7.3.1.1"}}}, // a longer OID is not serverAuth
	}
	got := filterRoots(entries, now)
	if len(got) != 3 {
		t.Fatalf("kept %d certificates, want 3 (indexes 0, 2, 3)", len(got))
	}
	if len(filterRoots(nil, now)) != 0 {
		t.Error("nil in, nothing out")
	}
}

// The decision of rustls-native-certs / schannel as a table: the usage of an entry whose store property was
// restricted by an administrator ("Enable only the following purposes") arrives here as a restricted OID list
// even though the certificate's own extension allows serverAuth, and must be excluded.
func TestServerAuthAllowedTable(t *testing.T) {
	for _, c := range []struct {
		name string
		u    enhancedUsage
		want bool
	}{
		{"no restriction anywhere (CRYPT_E_NOT_FOUND)", classifyUsage(nil, cryptENotFound), true},
		{"property disables the root for server auth: only code signing left", classifyUsage([]string{"1.3.6.1.5.5.7.3.3"}, 0), false},
		{"property leaves serverAuth", classifyUsage([]string{"1.3.6.1.5.5.7.3.1"}, 0), true},
		{"empty list, success: nothing allowed", classifyUsage(nil, 0), false},
		{"empty list, another error: query failed", classifyUsage(nil, 5), false},
		{"count > 0 ignores a stale last error", classifyUsage([]string{serverAuthOID}, cryptENotFound), true},
		{"count > 0 without serverAuth ignores a stale NOT_FOUND", classifyUsage([]string{"1.2.3"}, cryptENotFound), false},
		{"anyExtendedKeyUsage is not serverAuth (as in Rust)", classifyUsage([]string{"2.5.29.37.0"}, 0), false},
		{"zero value", enhancedUsage{}, false},
	} {
		if got := serverAuthAllowed(c.u); got != c.want {
			t.Errorf("%s: %+v -> %v, want %v", c.name, c.u, got, c.want)
		}
	}
	if u := classifyUsage(nil, cryptENotFound); !u.AllUses || u.Failed || len(u.OIDs) != 0 {
		t.Errorf("%+v", u)
	}
	if !classifyUsage(nil, 7).Failed {
		t.Error("an unexpected last error with no usage is a failure")
	}
}

// One rename replaces an existing bundle; the temporary file never survives, also when the rename fails.
// Parity: ENG-018.
func TestTrustBundleReplacementIsASingleRenameAndFailureCleansUp(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, trustBundleName)
	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeBundle(dir, dest, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest); string(b) != "new" {
		t.Errorf("bundle %q", b)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, trustTempPrefix+"*")); len(matches) != 0 {
		t.Errorf("temporary files still there: %v", matches)
	}
	// Failure: the destination is a non-empty directory, so the rename fails; configureWith removes the temp file
	// and keeps the system trust.
	db := filepath.Join(t.TempDir(), "dringg.sqlite")
	bad := filepath.Join(filepath.Dir(db), trustBundleName)
	if err := os.MkdirAll(filepath.Join(bad, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := dgcore.Config{DBPath: db}
	out := configureWith(cfg, func() [][]byte { return [][]byte{{1, 2, 3}} })
	if !reflect.DeepEqual(out, cfg) {
		t.Errorf("config changed on failure: %+v", out)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(db), trustTempPrefix+"*")); len(left) != 0 {
		t.Errorf("temporary file left after a failed rename: %v", left)
	}
}

// The User-Agent carries the app's own version; anything that is not a version gives the default.
func TestUserAgentForCarriesTheAppVersion(t *testing.T) {
	for in, want := range map[string]string{
		"0.3.0": "DringgPhone-desktop/0.3.0", "1.2.3-rc.1+build5": "DringgPhone-desktop/1.2.3-rc.1+build5",
		"": "DringgPhone-desktop/dev", "0.3.0\r\nVia: x": "DringgPhone-desktop/dev", "0.3 0": "DringgPhone-desktop/dev",
	} {
		if got := UserAgentFor(in); got != want {
			t.Errorf("UserAgentFor(%q) = %q, want %q", in, got, want)
		}
	}
}

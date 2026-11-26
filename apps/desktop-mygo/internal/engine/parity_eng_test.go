package engine

// Small, faithful tests added by the parity traceability pass for rows that had no test of their own. None of them
// creates a real engine, so nothing reads a trust store or a database.

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
)

// ENG-011: the engine configuration is exactly: TLS on, system trust, no verification bypass, the extra CA file, the
// user agent, the log level, null audio, the identity's database path and the DNS list; every other field is default.
func TestEngineConfigIsExactlyTheDocumentedFields(t *testing.T) {
	o := testOpts()
	o.UserAgent, o.LogLevel, o.NullAudio = "UA/9", dgcore.LogDebug, true
	o.ExtraCAFile, o.DNSServers = domain.Some("/ca.pem"), []string{"192.0.2.1"}
	want := dgcore.Config{
		UserAgent: "UA/9", LogLevel: dgcore.LogDebug, EnableTLS: true, TLSTrustMode: dgcore.TLSTrustSystem, TLSCAFile: "/ca.pem",
		TLSInsecureSkipVerify: false, NullAudio: true, DNSServers: []string{"192.0.2.1"},
		DBPath: filepath.Join("/base", "DringgPhoneDesktop.dev", "dringg.sqlite"),
	}
	if got := o.EngineConfig(); !reflect.DeepEqual(got, want) {
		t.Errorf("engine config:\n got %+v\nwant %+v", got, want)
	}
}

// ENG-005: Create prepares the database's folder (mode 0700) before the engine is created, creates the engine with TLS
// first, and does not touch the file system when there is no base directory.
func TestCreatePreparesTheDataFolderBeforeTheCoreIsCalled(t *testing.T) {
	type attempt struct {
		tls     bool
		dirMode os.FileMode
		dirOK   bool
	}
	run := func(opts Options) []attempt {
		var seen []attempt
		h := hooks{now: time.Now, sleep: func(time.Duration) {}, load: func(string) error { return nil },
			config: func(c dgcore.Config) dgcore.Config { return c },
			create: func(c dgcore.Config) (*dgcore.Engine, error) {
				a := attempt{tls: c.EnableTLS}
				if c.DBPath != "" {
					if st, err := os.Stat(filepath.Dir(c.DBPath)); err == nil && st.IsDir() {
						a.dirOK, a.dirMode = true, st.Mode().Perm()
					}
				}
				seen = append(seen, a)
				return nil, ce(dgcore.ErrInternal, "stub: no real engine")
			}}
		if _, err := createWith(opts, h); err == nil {
			t.Fatal("the stub fails: Create must report it")
		}
		return seen
	}
	base := t.TempDir()
	seen := run(NewOptions(devIdentity(), domain.Some(base)))
	if len(seen) != 2 || !seen[0].tls || seen[1].tls {
		t.Fatalf("attempts %+v: TLS first, then the fallback without it", seen)
	}
	for _, a := range seen {
		if !a.dirOK || (runtime.GOOS != "windows" && a.dirMode != 0o700) {
			t.Errorf("the data folder must exist with mode 0700 when the core is called: %+v", a)
		}
	}
	entries, _ := os.ReadDir(base)
	if len(entries) != 1 || !entries[0].IsDir() {
		t.Errorf("only the identity's folder may be created: %v", entries)
	}
	if seen := run(NewOptions(devIdentity(), domain.None[string]())); len(seen) != 2 || seen[0].dirOK {
		t.Errorf("without a base directory there is no database folder: %+v", seen)
	}
}

// ENG-048: a saved row from the core: an unparsable uuid leaves the uuid absent, and a timestamp before the epoch (or
// never set) is absent while a later one is converted to milliseconds.
func TestSavedRowTimestampsAndUuidFromTheCore(t *testing.T) {
	b := dgcore.SavedAccount{Username: "u", Domain: "d", UUID: "not-a-uuid",
		CreatedAt: time.UnixMilli(-5), UpdatedAt: time.UnixMilli(1_700_000_000_123)}
	got := savedFromBinding(b)
	if got.UUID.IsSome() || got.CreatedAt.IsSome() || got.UpdatedAt != domain.Some(domain.Timestamp(1_700_000_000_123)) {
		t.Errorf("%+v", got)
	}
	if never := savedFromBinding(dgcore.SavedAccount{}); never.CreatedAt.IsSome() || never.UpdatedAt.IsSome() {
		t.Errorf("unset timestamps must be absent: %+v", never)
	}
}

// ENG-072: the optional observer sees every mapped event, after the sink applied it, in order.
func TestObserverSeesEachEventAfterTheSink(t *testing.T) {
	pump := NewPump(nil)
	var mu sync.Mutex
	var order []string
	var sunk, observed []domain.Event
	pump.Start(Sink{Resync: noResync,
		Event: func(e domain.Event) bool {
			mu.Lock()
			order, sunk = append(order, "event"), append(sunk, e)
			mu.Unlock()
			return true
		},
		Observer: func(e domain.Event) {
			mu.Lock()
			order, observed = append(order, "observer"), append(observed, e)
			mu.Unlock()
		}})
	pump.put(reg(1, dgcore.RegInProgress, 0, ""))
	pump.put(reg(1, dgcore.RegRegistered, 200, "OK"))
	pump.finish()
	if !pump.Join(5 * time.Second) {
		t.Fatal("pump did not end")
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"event", "observer", "event", "observer"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order %v, want %v", order, want)
	}
	if len(sunk) != 2 || !reflect.DeepEqual(sunk, observed) {
		t.Errorf("sink saw %v, observer saw %v", sunk, observed)
	}
}

// ENG-020: the TLS and persistence statuses are the values decided at creation; reading them never calls the core (this
// engine has no core behind it: a call would be a nil dereference).
func TestStatusesAreDecidedAtCreationAndNeverCallTheCore(t *testing.T) {
	c := &CoreEngine{tls: domain.TLSUnavailable("why"), persistence: domain.PersistenceUnavailable("/p/dringg.sqlite", "r")}
	if c.TLSStatus() != domain.TLSUnavailable("why") || c.PersistenceStatus() != domain.PersistenceUnavailable("/p/dringg.sqlite", "r") {
		t.Errorf("%#v %#v", c.TLSStatus(), c.PersistenceStatus())
	}
	d := &CoreEngine{tls: domain.TLSAvailable(), persistence: domain.PersistenceDisabled()}
	if !d.TLSStatus().IsAvailable() || !d.PersistenceStatus().IsDisabled() {
		t.Errorf("%#v %#v", d.TLSStatus(), d.PersistenceStatus())
	}
}

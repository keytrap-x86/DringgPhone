package engine

import (
	"errors"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
)

// recordingHooks are createWith hooks whose "core" is a stub that records every configuration it is given and fails
// (or succeeds with no engine): no library is loaded and no trust store of the operating system can be read.
type recordingHooks struct {
	mu   sync.Mutex
	cfgs []dgcore.Config
	err  error
}

func (r *recordingHooks) hooks(release bool) hooks {
	return hooks{
		now: time.Now, sleep: func(time.Duration) {}, load: func(string) error { return nil },
		config: func(c dgcore.Config) dgcore.Config { return c }, release: release,
		create: func(c dgcore.Config) (*dgcore.Engine, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.cfgs = append(r.cfgs, c)
			if c.EnableTLS {
				return nil, r.err // only the TLS attempts fail: the fallback without TLS succeeds
			}
			return nil, nil
		},
	}
}

func (r *recordingHooks) seen() []dgcore.Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]dgcore.Config(nil), r.cfgs...)
}

func TestTrustOffCreatesTheEngineWithTLSDisabledAndNoAnchor(t *testing.T) {
	opts := testOpts()
	opts.DataBaseDir = domain.None[string]()
	opts.Trust = TrustOff
	opts.ExtraCAFile = domain.Some("/ca.pem") // must not reach the core: TLS is off
	rec := &recordingHooks{}
	created, err := createWith(opts, rec.hooks(false))
	if err != nil {
		t.Fatal(err)
	}
	cfgs := rec.seen()
	if len(cfgs) != 1 {
		t.Fatalf("%d creations, want exactly 1", len(cfgs))
	}
	if c := cfgs[0]; c.EnableTLS || c.TLSCAFile != "" || c.TLSInsecureSkipVerify {
		t.Errorf("TrustOff must disable TLS (and send no CA file, no bypass): %+v", c)
	}
	if st := created.Client.TLSStatus(); !st.IsUnavailable() {
		t.Errorf("TLSStatus with TrustOff = %#v, want unavailable (disabled in the configuration)", st)
	}
}

func TestTrustModesTLSStatusAndConfig(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mode       TrustMode
		ca         string
		release    bool
		wantTLS    bool
		wantFile   bool
		wantCA     string
		wantStatus string
	}{
		{"system (default)", TrustSystem, "", false, true, false, "", "available"},
		{"system with an extra CA", TrustSystem, "/ca.pem", false, true, false, "/ca.pem", "available"},
		{"file only", TrustFileOnly, "/ca.pem", false, true, true, "/ca.pem", "available"},
		{"off in a development build", TrustOff, "", false, false, false, "", "unavailable"},
		{"off is ignored by a release build", TrustOff, "", true, true, false, "", "available"},
		{"off with a CA file is ignored by a release build", TrustOff, "/ca.pem", true, true, false, "/ca.pem", "available"},
		{"an unknown mode is the system trust", TrustMode(99), "", false, true, false, "", "available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := testOpts()
			opts.DataBaseDir = domain.None[string]()
			opts.Trust, opts.ExtraCAFile = tc.mode, domain.None[string]()
			if tc.ca != "" {
				opts.ExtraCAFile = domain.Some(tc.ca)
			}
			c := opts.engineConfigFor(tc.release)
			if c.EnableTLS != tc.wantTLS || (c.TLSTrustMode == dgcore.TLSTrustFileOnly) != tc.wantFile || c.TLSCAFile != tc.wantCA || c.TLSInsecureSkipVerify {
				t.Errorf("config %+v", c)
			}
			// the fallback policy's verdict, with a stub that accepts every configuration
			m, err := createWithFallbacks(opts.Loc, c, func(dgcore.Config) (int, error) { return 1, nil })
			if err != nil {
				t.Fatal(err)
			}
			if got := map[bool]string{true: "available", false: "unavailable"}[m.tls.IsAvailable()]; got != tc.wantStatus {
				t.Errorf("TLSStatus %#v, want %s", m.tls, tc.wantStatus)
			}
		})
	}
}

func TestTrustFileOnlyNeedsACAFileAndNeverFallsBackToTheSystem(t *testing.T) {
	opts := testOpts()
	opts.DataBaseDir = domain.None[string]()
	opts.Trust = TrustFileOnly
	rec := &recordingHooks{}
	if _, err := createWith(opts, rec.hooks(false)); err == nil || len(rec.seen()) != 0 {
		t.Fatalf("FileOnly without a CA file must fail before the core is asked: err %v, creations %d", err, len(rec.seen()))
	}
	var se *StartError
	if _, err := createWith(opts, rec.hooks(false)); !errors.As(err, &se) {
		t.Errorf("not a StartError: %v", err)
	}
	opts.ExtraCAFile = domain.Some("/ca.pem")
	rec.err = &dgcore.Error{Op: "dg_engine_create", Status: dgcore.ErrInvalidArg, Message: "bad ca"}
	if _, err := createWith(opts, rec.hooks(false)); err != nil {
		t.Fatalf("the TLS fallback creates the engine without TLS: %v", err)
	}
	// first attempt: file-only trust; fallback: TLS off. Never a system-trust attempt.
	cfgs := rec.seen()
	if len(cfgs) != 2 || !cfgs[0].EnableTLS || cfgs[0].TLSTrustMode != dgcore.TLSTrustFileOnly || cfgs[1].EnableTLS {
		t.Errorf("attempts %+v", cfgs)
	}
}

func TestTrustSystemIsTheDefaultAndStaysUnchanged(t *testing.T) {
	opts := testOpts()
	opts.DataBaseDir = domain.None[string]()
	rec := &recordingHooks{}
	created, err := createWith(opts, rec.hooks(false))
	if err != nil {
		t.Fatal(err)
	}
	cfgs := rec.seen()
	if len(cfgs) != 1 || !cfgs[0].EnableTLS || cfgs[0].TLSTrustMode != dgcore.TLSTrustSystem {
		t.Errorf("default config %+v", cfgs)
	}
	if !created.Client.TLSStatus().IsAvailable() {
		t.Errorf("TLSStatus %#v", created.Client.TLSStatus())
	}
}

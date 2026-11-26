package engine

import (
	"errors"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/dgcore"
)

// Created is a created engine plus its event pump (Rust `CreatedEngine { client, events }`): hand the sink to
// Pump.Start once the consumer (the store) exists.
type Created struct {
	Client *CoreEngine
	Pump   *Pump
}

// StartError is the failure of Create: the mapped engine error and the same in a form the UI shows
// (domain.FailedTitle with i18n.ActionStartEngine). Rust returns the PresentableError only.
type StartError struct {
	Engine      domain.EngineError
	Presentable domain.PresentableError
}

func (e *StartError) Error() string { return e.Presentable.Title + ": " + e.Engine.Error() }

// Unwrap returns the EngineError, so errors.As finds it.
func (e *StartError) Unwrap() error { return e.Engine }

// alreadyExistsWindow is how long Create retries an AlreadyExists answer (a previous engine of this process
// that is still being destroyed), polling every alreadyExistsPoll.
const (
	alreadyExistsWindow = 5 * time.Second
	alreadyExistsPoll   = 50 * time.Millisecond
)

// Create builds the engine as the macOS EngineSetup does: TLS on with the system trust store (Options.Trust chooses
// another mode: TrustFileOnly reads only the extra CA file, TrustOff disables TLS so that no trust store is read; see
// [TrustMode]); when TLS setup
// fails the engine is created WITHOUT TLS and the reason is kept (TlsStatus unavailable; verification is never
// switched off); the database lives at Identity.DatabasePath; when it cannot be opened the engine runs without
// it (PersistenceStatus unavailable). It loads the core library first (dgcore.Load, library path
// Options.LibraryPath or dgcore.DefaultPath).
//
// BLOCKING (about a second: never on the UI goroutine). AlreadyExists right after a previous engine was
// destroyed is retried for up to 5 s.
//
// The returned pump has no sink yet: events wait until Pump.Start.
func Create(opts Options) (*Created, error) {
	return createWith(opts, hooks{now: time.Now, sleep: time.Sleep, load: loadLibrary, config: func(c dgcore.Config) dgcore.Config { return c },
		create: dgcore.Create, release: platform.ReleaseBuild})
}

// hooks are the seams of createWith (clock, sleeping, library loading and a final adjustment of the binding
// configuration); Create uses the real ones. Tests drive the real core through them, e.g. with TLS off so
// that no operating-system trust store is read.
type hooks struct {
	now    func() time.Time
	sleep  func(time.Duration)
	load   func(string) error
	config func(dgcore.Config) dgcore.Config
	// create makes the core engine from the final configuration (nil: dgcore.Create). A test stub records the
	// configurations the core would have been given.
	create func(dgcore.Config) (*dgcore.Engine, error)
	// release is platform.ReleaseBuild in Create: a release build ignores TrustOff (see TrustMode).
	release bool
}

// loadLibrary is dgcore.Load (a seam for tests).
func loadLibrary(path string) error { return dgcore.Load(path) }

func createWith(opts Options, h hooks) (*Created, error) {
	fail := func(err error) (*Created, error) {
		mapped := MapError(err)
		return nil, &StartError{Engine: mapped, Presentable: domain.PresentableErrorFromEngine(opts.Loc, mapped, i18n.ActionStartEngine)}
	}
	if err := h.load(opts.LibraryPath); err != nil {
		return fail(err)
	}
	mode := opts.Trust.Effective(h.release)
	if mode == TrustFileOnly && opts.ExtraCAFile.UnwrapOr("") == "" {
		return fail(&dgcore.Error{Op: "dg_engine_create", Status: dgcore.ErrInvalidArg, Message: "config.tls_ca_file is required with TrustFileOnly"})
	}
	cfg := opts.engineConfigFor(h.release)
	if mode == TrustSystem {
		// Only the system trust is ever turned into a bundle (Windows reads the ROOT store there): TrustOff and
		// TrustFileOnly never read an operating-system store.
		cfg = configureTrust(cfg)
	}
	cfg = h.config(cfg)
	build := h.create
	if build == nil {
		build = dgcore.Create
	}
	if cfg.DBPath != "" {
		prepareDataDir(cfg.DBPath)
	}
	pump := NewPump(opts.OnError)
	mk := func(c dgcore.Config) (*dgcore.Engine, error) {
		c.OnEvent, c.OnLog, c.OnError = pump.put, opts.OnLog, opts.OnError
		return build(c)
	}
	m, err := createRetrying(opts.Loc, cfg, mk, h.now, h.sleep)
	if err != nil {
		return fail(err)
	}
	return &Created{Client: &CoreEngine{eng: m.engine, src: m.engine, offUI: opts.AssertOffUI, pump: pump, tls: m.tls, persistence: m.persistence}, Pump: pump}, nil
}

// made is one successful creation with the decisions the fallback policy took.
type made[E any] struct {
	engine      E
	tls         domain.TlsStatus
	persistence domain.PersistenceStatus
}

// statusOf is the dg_status of an error that came from a dg_* call.
func statusOf(err error) (dgcore.Status, bool) {
	var ce *dgcore.Error
	if errors.As(err, &ce) {
		return ce.Status, true
	}
	return 0, false
}

func hasStatus(err error, set ...dgcore.Status) bool {
	s, ok := statusOf(err)
	if !ok {
		return false
	}
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

// reason is the text of a binding error: the core's message, else the name of its code (Rust: the Debug of
// the error code), else the error's own text.
func reason(err error) string {
	var ce *dgcore.Error
	if errors.As(err, &ce) {
		if ce.Message == "" {
			return domain.ErrorKindFromRaw(int32(ce.Status)).String()
		}
		return ce.Message
	}
	return err.Error()
}

// createRetrying is Create's loop around createWithFallbacks: AlreadyExists is retried every 50 ms until 5 s
// after the call started (clock and sleep injected).
func createRetrying[E any](loc i18n.Localizer, cfg dgcore.Config, mk func(dgcore.Config) (E, error),
	now func() time.Time, sleep func(time.Duration)) (made[E], error) {
	deadline := now().Add(alreadyExistsWindow)
	for {
		m, err := createWithFallbacks(loc, cfg, mk)
		if err == nil {
			return m, nil
		}
		if hasStatus(err, dgcore.ErrAlreadyExists) && now().Before(deadline) {
			sleep(alreadyExistsPoll)
			continue
		}
		return m, err
	}
}

// createWithFallbacks is the fallback policy, generic over the factory so it is testable without a core:
// database first (a Storage error => again without database), within that TLS first (any error except
// AlreadyExists/Storage => again without TLS). The second (no-TLS) attempt's errors, including
// AlreadyExists and Storage, are returned as they are.
func createWithFallbacks[E any](loc i18n.Localizer, cfg dgcore.Config, mk func(dgcore.Config) (E, error)) (made[E], error) {
	withTLS := func(c dgcore.Config, p domain.PersistenceStatus) (made[E], error) {
		if !c.EnableTLS {
			e, err := mk(c)
			if err != nil {
				return made[E]{}, err
			}
			return made[E]{e, domain.TLSUnavailable(loc.T(i18n.TlsDisabledInConfiguration)), p}, nil
		}
		e, err := mk(c)
		if err == nil {
			return made[E]{e, domain.TLSAvailable(), p}, nil
		}
		if hasStatus(err, dgcore.ErrAlreadyExists, dgcore.ErrStorage) {
			return made[E]{}, err
		}
		f := c
		f.EnableTLS, f.TLSCAFile, f.TLSInsecureSkipVerify = false, "", false
		e2, err2 := mk(f)
		if err2 != nil {
			return made[E]{}, err2
		}
		return made[E]{e2, domain.TLSUnavailable(reason(err)), p}, nil
	}
	if cfg.DBPath == "" {
		return withTLS(cfg, domain.PersistenceDisabled())
	}
	path := cfg.DBPath
	m, err := withTLS(cfg, domain.PersistenceEnabled(path))
	if err != nil && hasStatus(err, dgcore.ErrStorage) {
		c := cfg
		c.DBPath = ""
		return withTLS(c, domain.PersistenceUnavailable(path, reason(err)))
	}
	return m, err
}

package intents_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	. "dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/wiring"
)

const rawLeak = "dial unix /Users/someone/.secret/sock: raw-detail"

// plainErrEngine fails SetRegistered with an error that is not a domain.EngineError.
type plainErrEngine struct{ *engine.FakeEngine }

func (plainErrEngine) SetRegistered(domain.AccountID, bool) error { return errors.New(rawLeak) }

// plainErrSecrets fails reads with an error that is not a platform.SecretStoreError once armed.
type plainErrSecrets struct {
	*platform.InMemorySecretStore
	armed bool
}

func (s *plainErrSecrets) Password(id domain.UUID) (domain.Option[domain.Secret], error) {
	if s.armed {
		return domain.NoSecret(), errors.New(rawLeak)
	}
	return s.InMemorySecretStore.Password(id)
}

func fallbackStore(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore) *Store {
	s := wiring.NewStore(wiring.Config{Engine: eng, Clock: platform.NewManualClock(domain.TimestampFromSecs(1)), Secrets: secrets,
		Prefs: platform.NewInMemoryPreferences(), Identity: platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test")), Loc: loc})
	s.Start()
	return s
}

// new: a foreign (non-EngineError, non-SecretStoreError) failure shows the generic localised message, never its text.
func TestForeignErrorsShowTheGenericMessageInEnglishAndFrench(t *testing.T) {
	for _, loc := range []i18n.Localizer{{}, i18n.NewLocalizer(i18n.LanguageFor("fr"))} {
		generic := loc.T(i18n.ErrEngineGeneric)
		s := fallbackStore(loc, plainErrEngine{engine.NewFakeEngine()}, platform.NewInMemorySecretStore())
		err := s.SetRegistered(true, 1)
		p, ok := Presentable(err)
		assertTrue(t, ok, "presentable")
		assertTrue(t, strings.Contains(p.Detail, generic), p.Detail)
		assertTrue(t, !strings.Contains(p.Detail, "raw-detail") && !strings.Contains(p.Title, "raw-detail"), p.Detail)

		secrets := &plainErrSecrets{InMemorySecretStore: platform.NewInMemorySecretStore()}
		s = fallbackStore(loc, engine.NewFakeEngine(), secrets)
		acc := storedAcc(1, "u")
		if err := s.SaveAccount(acc, domain.SomeSecret("pw")); err != nil {
			t.Fatal(err)
		}
		secrets.armed = true
		err = s.RefreshAccountRouteIfIdle(acc.ID)
		p, ok = Presentable(err)
		assertTrue(t, ok, "secret failure is presentable")
		assertTrue(t, p.Detail == generic, p.Detail)
		assertTrue(t, !strings.Contains(p.Detail, "raw-detail"), p.Detail)
	}
	assertTrue(t, i18n.NewLocalizer(i18n.LanguageFor("fr")).T(i18n.ErrEngineGeneric) != (i18n.Localizer{}).T(i18n.ErrEngineGeneric), "FR differs from EN")
}

// reentrantEngine reads the store's meta from inside TLSStatus and PersistenceStatus.
type reentrantEngine struct {
	*engine.FakeEngine
	probe func()
}

func (e reentrantEngine) TLSStatus() domain.TlsStatus {
	e.probe()
	return e.FakeEngine.TLSStatus()
}

func (e reentrantEngine) PersistenceStatus() domain.PersistenceStatus {
	e.probe()
	return e.FakeEngine.PersistenceStatus()
}

// new: Start reads the engine capabilities before it takes the meta lock (no engine call runs under it).
func TestStartDoesNotHoldTheMetaLockDuringEngineCalls(t *testing.T) {
	var s *Store
	done := make(chan struct{})
	eng := reentrantEngine{FakeEngine: engine.NewFakeEngine(), probe: func() { _ = s.Meta() }}
	s = wiring.NewStore(wiring.Config{Engine: eng, Clock: platform.NewManualClock(domain.TimestampFromSecs(1)), Secrets: platform.NewInMemorySecretStore(),
		Prefs: platform.NewInMemoryPreferences(), Identity: platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test"))})
	go func() { s.Start(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Start deadlocked: an engine call ran under the meta lock")
	}
}

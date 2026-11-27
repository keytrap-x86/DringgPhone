package secrets

import (
	"errors"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestSystemRefusesProductionInADevelopmentBuild(t *testing.T) {
	if platform.ReleaseBuild {
		t.Skip("release build")
	}
	called := false
	factory := func() Backend { called = true; return NewMemoryBackend() }
	for _, id := range []string{
		platform.ProductionAppID,
		"Org.Dringg.Phone.Desktop",
		"ORG.DRINGG.PHONE.DESKTOP",
		platform.MyGoProductionAppID,
		"ORG.DRINGG.PHONE.MYGO",
	} {
		ident := platform.NewAppIdentity(domain.Some(id))
		if _, err := systemWith(ident, false, Options{}, factory); !errors.Is(err, ErrProductionIdentity) {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := System(ident); !errors.Is(err, ErrProductionIdentity) {
			t.Errorf("System(%q): %v", id, err)
		}
	}
	if _, err := System(platform.DefaultAppIdentity()); !errors.Is(err, ErrProductionIdentity) {
		t.Errorf("default identity: %v", err)
	}
	if called {
		t.Fatal("a backend was built for a refused identity")
	}
}

func TestSystemAcceptsDevelopmentIdentities(t *testing.T) {
	for name, id := range map[string]platform.AppIdentity{
		"rust dev":  platform.DevAppIdentity(),
		"mygo dev":  platform.MyGoDevIdentity(),
		"unbundled": platform.AppIdentity{},
		"suffixed":  platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev2")),
	} {
		// Never makes a call: building the real Store does not touch the OS credential store.
		s, err := System(id)
		if err != nil || s == nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if s.URL(domain.UUIDFromUint64(1)) == "" {
			t.Errorf("%s: no URL", name)
		}
		s.Close()
	}
}

func TestMyGoReleaseCredentialsRequireReleaseBuild(t *testing.T) {
	for _, raw := range []string{platform.MyGoReleaseAppID, "ORG.DRINGG.PHONE.MYGO", "Org.Dringg.Phone.MyGo"} {
		identity := platform.NewAppIdentity(domain.Some(raw))
		called := false
		factory := func() Backend { called = true; return NewMemoryBackend() }
		if _, err := systemWith(identity, false, Options{}, factory); !errors.Is(err, ErrProductionIdentity) {
			t.Errorf("development accepted release credentials for %q: %v", raw, err)
		}
		if called {
			t.Fatal("development created a credential backend for the release identity")
		}
		store, err := systemWith(identity, true, Options{}, factory)
		if err != nil || store == nil || !called {
			t.Fatalf("release rejected its own isolated credential identity %q: %v", raw, err)
		}
		store.Close()
	}
}

func TestSystemReleaseBuildAllowsProduction(t *testing.T) {
	// Only fake backends are built: verify separate production service names.
	for _, id := range []platform.AppIdentity{platform.ProductionIdentity(), platform.MyGoProductionIdentity()} {
		t.Run(id.AppID(), func(t *testing.T) {
			mem := NewMemoryBackend()
			s, err := systemWith(id, true, Options{}, func() Backend { return mem })
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SetPassword(domain.NewSecret("p"), acct1); err != nil {
				t.Fatal(err)
			}
			if got := s.URL(acct1); got != id.CredentialService()+"/00000000-0000-0000-0000-000000000abc" {
				t.Fatalf("%q", got)
			}
			if mem.Count() != 1 {
				t.Fatal("not stored")
			}
		})
	}
}

func TestUnavailableBackend(t *testing.T) {
	s := NewStore(platform.DevAppIdentity(), UnavailableBackend("nothing here"), Options{})
	defer s.Close()
	_, err := s.Password(acct1)
	se, ok := platform.AsSecretStoreError(err)
	if !ok || se.Operation != "open" || se.Message != "nothing here" {
		t.Fatalf("%v", err)
	}
	if s.SetPassword(domain.NewSecret("x"), acct1) == nil || s.DeletePassword(acct1) == nil {
		t.Fatal("must fail")
	}
}

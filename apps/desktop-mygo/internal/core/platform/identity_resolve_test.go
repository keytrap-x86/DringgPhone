package platform

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// Rust: app/identity.rs::debug_builds_and_overrides_never_default_to_production
func TestResolveIdentityRustTest(t *testing.T) {
	none := domain.None[string]()
	if ResolveIdentity(none, false).AppID() != DevAppID {
		t.Error("debug")
	}
	if !ResolveIdentity(none, true).IsProduction() {
		t.Error("release without override is production")
	}
	if ResolveIdentity(domain.Some(DevAppID), true).AppID() != DevAppID {
		t.Error("override")
	}
	if ResolveIdentity(domain.Some(""), true).IsProduction() {
		t.Error("blank override")
	}
	if ResolveIdentity(domain.Some("org.dringg.phone.desktop.dev"), true).DataFolderName() != "DringgPhoneDesktop.dev" {
		t.Error("folder")
	}
}

func TestResolveIdentityTable(t *testing.T) {
	for _, c := range []struct {
		name     string
		override domain.Option[string]
		release  bool
		appID    string
	}{
		{"none dev", domain.None[string](), false, DevAppID},
		{"none release", domain.None[string](), true, ProductionAppID},
		{"empty dev", domain.Some(""), false, UnbundledAppID},
		{"empty release", domain.Some(""), true, UnbundledAppID},
		{"blank release", domain.Some("  "), true, UnbundledAppID},
		{"dots release", domain.Some("..."), true, UnbundledAppID},
		{"explicit production", domain.Some(ProductionAppID), false, ProductionAppID},
		{"mygo dev", domain.Some(MyGoDevAppID), true, MyGoDevAppID},
		{"custom", domain.Some("x.y"), true, "x.y"},
	} {
		if got := ResolveIdentity(c.override, c.release).AppID(); got != c.appID {
			t.Errorf("%s: %q, want %q", c.name, got, c.appID)
		}
	}
}

func TestResolveIdentityFromEnvironment(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if got := ResolveIdentityFromEnvironment(env(nil), false).AppID(); got != DevAppID {
		t.Error("unset dev", got)
	}
	if !ResolveIdentityFromEnvironment(env(nil), true).IsProduction() {
		t.Error("unset release")
	}
	empty := ResolveIdentityFromEnvironment(env(map[string]string{AppIDEnv: ""}), true)
	if empty.IsProduction() || empty != (AppIdentity{}) {
		t.Error("set but empty is unbundled")
	}
	if got := ResolveIdentityFromEnvironment(env(map[string]string{AppIDEnv: "a.b", "OTHER": "x"}), true).AppID(); got != "a.b" {
		t.Error(got)
	}
	for _, release := range []bool{false, true} {
		bad := ResolveIdentityFromEnvironment(env(map[string]string{AppIDEnv: "org.dringg.phone.desktop\xff\xfe"}), release)
		if bad.IsProduction() || strings.ContainsRune(bad.AppID(), 0xFFFD) || bad.AppID() != "org.dringg.phone.desktop__" {
			t.Errorf("invalid UTF-8: %q", bad.AppID())
		}
		if ResolveIdentityFromEnvironment(env(map[string]string{AppIDEnv: "\xff"}), release).IsProduction() {
			t.Error("invalid byte")
		}
	}
}

func TestDefaultBuildIsNeverProduction(t *testing.T) {
	if ReleaseBuild {
		t.Skip("release build")
	}
	if ResolveIdentity(domain.None[string](), ReleaseBuild).IsProduction() {
		t.Fatal("a default build without override resolved to production")
	}
	if ResolveIdentityFromEnvironment(func(string) (string, bool) { return "", false }, ReleaseBuild).AppID() != DevAppID {
		t.Error("dev id")
	}
}

func TestMyGoDevIdentityIsDisjoint(t *testing.T) {
	my := MyGoDevIdentity()
	if my.AppID() != MyGoDevAppID {
		t.Fatal(my.AppID())
	}
	for name, other := range map[string]AppIdentity{"production": ProductionIdentity(), "desktop dev": DevAppIdentity(), "unbundled": AppIdentity{}} {
		if my.DataFolderName() == other.DataFolderName() || winNorm(my.DataFolderName()) == winNorm(other.DataFolderName()) {
			t.Errorf("%s: same folder", name)
		}
		if my.CredentialService() == other.CredentialService() {
			t.Errorf("%s: same credential service", name)
		}
		if my.PrefKey("") == other.PrefKey("") || strings.HasPrefix(my.PrefKey("x"), other.PrefKey("")) || strings.HasPrefix(other.PrefKey("x"), my.PrefKey("")) {
			t.Errorf("%s: preference prefixes overlap", name)
		}
	}
	if my.IsProduction() {
		t.Error("production")
	}
}

func TestMyGoReleaseIdentityIsDisjoint(t *testing.T) {
	release := MyGoReleaseIdentity()
	if release.AppID() != MyGoReleaseAppID {
		t.Fatal(release.AppID())
	}
	if MyGoReleaseAppID != MyGoProductionAppID || release != MyGoProductionIdentity() || !release.IsProduction() {
		t.Fatal("release and production aliases must identify the same production build")
	}
	for name, other := range map[string]AppIdentity{
		"MyGo development": MyGoDevIdentity(),
		"Rust production":  ProductionIdentity(),
		"Rust development": DevAppIdentity(),
		"native macOS":     NewAppIdentity(domain.Some("org.dringg.phone")),
		"unbundled":        {},
	} {
		if winNorm(release.DataFolderName()) == winNorm(other.DataFolderName()) {
			t.Errorf("%s: release shares storage", name)
		}
		if strings.EqualFold(release.CredentialService(), other.CredentialService()) {
			t.Errorf("%s: release shares credential service", name)
		}
		if strings.EqualFold(release.PrefKey("appearance"), other.PrefKey("appearance")) {
			t.Errorf("%s: release shares preference key", name)
		}
	}
}

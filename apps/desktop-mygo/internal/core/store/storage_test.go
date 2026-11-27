package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

func row(n uint64, name string) domain.SavedAccount {
	s := domain.NewSavedAccount(name, "pbx")
	s.UUID = domain.Some(domain.UUIDFromUint64(n))
	s.SortOrder = int32(n)
	return s
}

func uid(n uint64) domain.UUID { return domain.UUIDFromUint64(n) }

func run(eng *engine.FakeEngine, secrets *platform.InMemorySecretStore, prefs *platform.InMemoryPreferences) AccountLoad {
	return LoadAccounts(i18n.Localizer{}, eng, secrets, PasswordHints{Prefs: prefs, Identity: platform.ProductionIdentity()})
}

func pw(a LoadedAccount) (string, bool) {
	s, ok := a.Password.Get()
	return s.Reveal(), ok
}

// Rust: storage/mod.rs::secret_store_is_the_truth_for_passwords
// Parity: CORE-620, CORE-624, CORE-625, CORE-626.
func TestSecretStoreIsTheTruthForPasswords(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{row(1, "a"), row(2, "b"), row(3, "c")})
	secrets := platform.NewInMemorySecretStore()
	if err := secrets.SetPassword(domain.NewSecret("pw-a"), uid(1)); err != nil {
		t.Fatal(err)
	}
	prefs := platform.NewInMemoryPreferences()
	PasswordHints{Prefs: prefs, Identity: platform.ProductionIdentity()}.Set(uid(2), true) // saved but the item is gone
	l := run(eng, secrets, prefs)
	if m, ok := l.Mode.Get(); !ok || m != StorageCore {
		t.Fatalf("mode = %v", l.Mode)
	}
	if len(l.Accounts) != 3 {
		t.Fatal("3 accounts")
	}
	a, b, c := l.Accounts[0], l.Accounts[1], l.Accounts[2]
	if v, ok := pw(a); !ok || v != "pw-a" || !a.Settings.HasPassword || a.PasswordRequired {
		t.Errorf("a = %v", a)
	}
	if _, ok := pw(b); ok || !b.Settings.HasPassword || !b.PasswordRequired {
		t.Errorf("b must be password required: %v", b)
	}
	if _, ok := pw(c); ok || c.Settings.HasPassword || c.PasswordRequired {
		t.Errorf("c must be a no password account: %v", c)
	}
	if len(l.Errors) != 0 || len(l.Issues) != 0 {
		t.Fatal("no errors or issues expected")
	}
}

// Rust: storage/mod.rs::unreadable_secret_store_surfaces_error_and_requires_password
// Parity: CORE-627.
func TestUnreadableSecretStoreSurfacesErrorAndRequiresPassword(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{row(1, "a")})
	secrets := platform.NewInMemorySecretStore()
	secrets.SetFailingOp("read", "denied")
	l := run(eng, secrets, platform.NewInMemoryPreferences())
	if !l.Accounts[0].PasswordRequired {
		t.Fatal("password required expected")
	}
	if len(l.Errors) != 1 {
		t.Fatalf("errors = %d", len(l.Errors))
	}
	if !strings.Contains(l.Errors[0].Detail, "denied") {
		t.Fatalf("detail = %q", l.Errors[0].Detail)
	}
}

// Rust: storage/mod.rs::unreadable_database_list_is_reported_not_silent
// Parity: CORE-621, CORE-630.
func TestUnreadableDatabaseListIsReportedNotSilent(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.FailOp("savedAccounts", domain.Some(domain.EngineErrorFromStatus(8, "disk I/O error")))
	l := run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	if len(l.Accounts) != 0 {
		t.Fatal("no accounts expected")
	}
	if l.Issues[0].Kind != IssueLoadFailed {
		t.Fatalf("kind = %v", l.Issues[0].Kind)
	}
	if !strings.Contains(l.Issues[0].Detail, "disk I/O error") {
		t.Fatalf("detail = %q", l.Issues[0].Detail)
	}
}

// Rust: storage/mod.rs::without_database_the_list_is_session_only
// Parity: CORE-620, CORE-630.
func TestWithoutDatabaseTheListIsSessionOnly(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SetPersistence(domain.PersistenceDisabled())
	l := run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	if m, _ := l.Mode.Get(); !l.Mode.IsSome() || m != StorageSessionOnly || len(l.Issues) != 0 || len(l.Accounts) != 0 {
		t.Fatalf("disabled: %+v", l)
	}
	eng.SetPersistence(domain.PersistenceUnavailable("/x/dringg.sqlite", "file is not a database"))
	l = run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	if m, _ := l.Mode.Get(); m != StorageSessionOnly {
		t.Fatal("mode")
	}
	if l.Issues[0].Kind != IssueDatabaseUnavailable {
		t.Fatal("kind")
	}
	if p, _ := l.Issues[0].Path.Get(); p != "/x/dringg.sqlite" {
		t.Fatalf("path = %q", p)
	}
	if !strings.Contains(l.Issues[0].Detail, "file is not a database") {
		t.Fatalf("detail = %q", l.Issues[0].Detail)
	}
}

// Rust: storage/mod.rs::rows_without_uuid_are_skipped_and_debug_hides_the_password
// Parity: CORE-622, CORE-628.
func TestRowsWithoutUuidAreSkippedAndDebugHidesThePassword(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{domain.NewSavedAccount("nouuid", "pbx"), row(1, "a")})
	secrets := platform.NewInMemorySecretStore()
	if err := secrets.SetPassword(domain.NewSecret("hunter2"), uid(1)); err != nil {
		t.Fatal(err)
	}
	l := run(eng, secrets, platform.NewInMemoryPreferences())
	if len(l.Accounts) != 1 {
		t.Fatalf("accounts = %d", len(l.Accounts))
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		if s := fmt.Sprintf(verb, l); strings.Contains(s, "hunter2") {
			t.Fatalf("%s leaks the password: %s", verb, s)
		}
		if s := fmt.Sprintf(verb, l.Accounts[0]); strings.Contains(s, "hunter2") {
			t.Fatalf("%s leaks the password: %s", verb, s)
		}
	}
	if v, _ := pw(l.Accounts[0]); v != "hunter2" {
		t.Fatal("the password itself must still be there")
	}
}

// Rust: storage/mod.rs::password_hints_round_trip_per_identity
// Parity: CORE-623.
func TestPasswordHintsRoundTripPerIdentity(t *testing.T) {
	prefs := platform.NewInMemoryPreferences()
	prod := platform.ProductionIdentity()
	dev := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	PasswordHints{Prefs: prefs, Identity: prod}.Set(uid(1), true)
	if !(PasswordHints{Prefs: prefs, Identity: prod}).Get(uid(1)) {
		t.Fatal("prod hint")
	}
	if (PasswordHints{Prefs: prefs, Identity: dev}).Get(uid(1)) {
		t.Fatal("dev must not see the prod hint")
	}
	PasswordHints{Prefs: prefs, Identity: prod}.Set(uid(1), false)
	if !prefs.IsEmpty() {
		t.Fatal("prefs must be empty after clearing")
	}
}

// Rust: secret_store.rs::bridge_round_trips_and_keys_by_identity (naming assertions only: the channel bridge and the UI
// thread guard belong to the OS backend, which this package does not implement)
func TestBridgeRoundTripsAndKeysByIdentity(t *testing.T) {
	dev := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	a := uid(0xabc)
	if got := CredentialURL(dev, a); got != "org.dringg.phone.desktop.dev.sip/00000000-0000-0000-0000-000000000abc" {
		t.Fatalf("url = %q", got)
	}
	if strings.Contains(platform.ProductionIdentity().CredentialService(), ".dev") {
		t.Fatal("production service")
	}
}

// new (no Rust test)
// Parity: CORE-623.
func TestHintKeyFormatAndStrictness(t *testing.T) {
	prefs := platform.NewInMemoryPreferences()
	id := platform.ProductionIdentity()
	h := PasswordHints{Prefs: prefs, Identity: id}
	h.Set(uid(7), true)
	key := "org.dringg.phone.desktop.pref.hasPassword.00000000-0000-0000-0000-000000000007"
	if v, ok := prefs.GetString(key).Get(); !ok || v != "true" {
		t.Fatalf("key/value: %v", prefs.GetString(key))
	}
	if prefs.Len() != 1 {
		t.Fatal("exactly one key")
	}
	for _, v := range []string{"false", "yes", "1", "TRUE", ""} {
		prefs.SetString(key, v)
		if h.Get(uid(7)) {
			t.Errorf("value %q must read as no hint", v)
		}
	}
}

// new (no Rust test)
func TestPasswordsNeverReachPreferencesOrTheDatabaseRows(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{row(1, "a"), row(2, "b")})
	secrets := platform.NewInMemorySecretStore()
	_ = secrets.SetPassword(domain.NewSecret("top-secret"), uid(1))
	prefs := platform.NewInMemoryPreferences()
	l := run(eng, secrets, prefs)
	if !prefs.IsEmpty() {
		t.Fatal("loading must not write preferences")
	}
	if secrets.Count() != 1 || len(eng.Saved()) != 2 {
		t.Fatal("loading must not write the secret store or the database")
	}
	if strings.Contains(fmt.Sprintf("%+v", eng.Saved()), "top-secret") {
		t.Fatal("password in a saved row")
	}
	_ = l
}

// new (no Rust test)
// Parity: CORE-620, CORE-622.
func TestRowOrderFollowsTheEngineAndUnknownPersistenceIsSessionOnly(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{row(3, "c"), row(1, "a"), row(2, "b")})
	l := run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	var names []string
	for _, a := range l.Accounts {
		names = append(names, a.Settings.Username)
	}
	if strings.Join(names, ",") != "a,b,c" {
		t.Fatalf("names = %v", names) // the fake sorts by SortOrder; the loader keeps whatever order it is given
	}
	eng.SetPersistence(domain.PersistenceUnknown())
	l = run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	if m, _ := l.Mode.Get(); m != StorageSessionOnly || len(l.Issues) != 0 {
		t.Fatalf("unknown: %+v", l)
	}
}

// new (no Rust test)
// Parity: CORE-621.
func TestLoadFailureKeepsCoreModeAndNonEngineErrorsAreWrapped(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.FailOp("savedAccounts", domain.Some(domain.EngineErrorFromStatus(8, "disk I/O error")))
	l := run(eng, platform.NewInMemorySecretStore(), platform.NewInMemoryPreferences())
	if m, _ := l.Mode.Get(); m != StorageCore {
		t.Fatal("mode stays Core when the list cannot be read")
	}
	if l.Issues[0].Title != "Saved accounts could not be read" || l.Issues[0].Path.IsSome() {
		t.Fatalf("issue = %+v", l.Issues[0])
	}
	want := domain.PresentableErrorFromEngine(i18n.Localizer{}, domain.EngineErrorFromStatus(8, "disk I/O error"), i18n.ActionReadSavedAccounts).Detail
	if l.Issues[0].Detail != want {
		t.Fatalf("detail = %q want %q", l.Issues[0].Detail, want)
	}
	// An error that is not an EngineError still produces an issue.
	l = LoadAccounts(i18n.Localizer{}, failingList{engine.NewFakeEngine()}, platform.NewInMemorySecretStore(),
		PasswordHints{Prefs: platform.NewInMemoryPreferences(), Identity: platform.ProductionIdentity()})
	// A foreign (non-EngineError) failure shows the generic localised text, never its raw text.
	if len(l.Issues) != 1 || strings.Contains(l.Issues[0].Detail, "boom") || !strings.Contains(l.Issues[0].Detail, i18n.Localizer{}.T(i18n.ErrEngineGeneric)) {
		t.Fatalf("issues = %+v", l.Issues)
	}
}

type failingList struct{ *engine.FakeEngine }

func (failingList) SavedAccounts() ([]domain.SavedAccount, error) { return nil, errors.New("boom") }

// new (no Rust test)
func TestSecretErrorTitleAndFrenchText(t *testing.T) {
	eng := engine.NewFakeEngine()
	eng.SeedSaved([]domain.SavedAccount{row(1, "a")})
	secrets := platform.NewInMemorySecretStore()
	secrets.SetFailingOp("read", "denied")
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	l := LoadAccounts(fr, eng, secrets, PasswordHints{Prefs: platform.NewInMemoryPreferences(), Identity: platform.ProductionIdentity()})
	wantTitle := domain.FailedTitle(fr, i18n.ActionReadSavedPassword)
	if l.Errors[0].Title != wantTitle || wantTitle == domain.FailedTitle(i18n.Localizer{}, i18n.ActionReadSavedPassword) {
		t.Fatalf("title = %q", l.Errors[0].Title)
	}
	if !l.Accounts[0].Settings.HasPassword {
		t.Fatal("an unreadable store means a password is assumed")
	}
}

// new (no Rust test)
func TestCredentialNaming(t *testing.T) {
	prod := platform.ProductionIdentity()
	if got := CredentialURL(prod, uid(1)); got != "org.dringg.phone.desktop.sip/00000000-0000-0000-0000-000000000001" {
		t.Fatalf("url = %q", got)
	}
	if got := CredentialUsername(uid(1)); got != "00000000-0000-0000-0000-000000000001" {
		t.Fatalf("username = %q", got)
	}
	var u domain.UUID
	for i := range u {
		u[i] = 0xAB
	}
	if CredentialUsername(u) != "abababab-abab-abab-abab-abababababab" {
		t.Fatal("lowercase hyphenated")
	}
}

type plainSecrets struct{ *platform.InMemorySecretStore }

func (plainSecrets) Password(domain.UUID) (domain.Option[domain.Secret], error) {
	return domain.NoSecret(), errors.New("raw /secret/path detail")
}

// new: a foreign secret-store failure shows the generic localised text (EN and FR), never the raw text.
func TestForeignSecretStoreErrorShowsTheGenericText(t *testing.T) {
	for _, loc := range []i18n.Localizer{{}, i18n.NewLocalizer(i18n.LanguageFor("fr"))} {
		eng := engine.NewFakeEngine()
		eng.SeedSaved([]domain.SavedAccount{row(1, "a")})
		l := LoadAccounts(loc, eng, plainSecrets{platform.NewInMemorySecretStore()},
			PasswordHints{Prefs: platform.NewInMemoryPreferences(), Identity: platform.ProductionIdentity()})
		if len(l.Errors) != 1 || l.Errors[0].Detail != loc.T(i18n.ErrEngineGeneric) || strings.Contains(l.Errors[0].Detail, "raw") {
			t.Fatalf("errors = %+v", l.Errors)
		}
		if !l.Accounts[0].PasswordRequired {
			t.Fatal("password required")
		}
	}
}

// new: the zero AccountStorageMode is SessionOnly: an unset mode never writes to the database.
// Parity: CORE-628, CORE-629.
func TestZeroStorageModeIsSessionOnly(t *testing.T) {
	var m AccountStorageMode
	if m != StorageSessionOnly || m.String() != "SessionOnly" || StorageCore == m {
		t.Fatalf("zero mode = %v", m)
	}
	var l AccountLoad
	if l.Mode.UnwrapOr(m) != StorageSessionOnly {
		t.Fatal("an absent mode is SessionOnly")
	}
}

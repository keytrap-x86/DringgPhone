package platform

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// Rust: platform/app_identity.rs::production_identity_names
// Parity: CORE-086, CORE-087, CORE-089.
func TestProductionIdentityNames(t *testing.T) {
	id := ProductionIdentity()
	if !id.IsProduction() {
		t.Error("is_production")
	}
	if DefaultAppIdentity() != id {
		t.Error("default")
	}
	if id.AppID() != "org.dringg.phone.desktop" {
		t.Error(id.AppID())
	}
	if id.CredentialService() != "org.dringg.phone.desktop.sip" {
		t.Error(id.CredentialService())
	}
	if id.DataFolderName() != "DringgPhoneDesktop" {
		t.Error(id.DataFolderName())
	}
	if id.LogSubsystem() != "org.dringg.phone.desktop" {
		t.Error(id.LogSubsystem())
	}
	base := filepath.FromSlash("/tmp/base")
	if id.DataDirectory(base) != filepath.FromSlash("/tmp/base/DringgPhoneDesktop") {
		t.Error(id.DataDirectory(base))
	}
	if id.DatabasePath(base) != filepath.FromSlash("/tmp/base/DringgPhoneDesktop/dringg.sqlite") {
		t.Error(id.DatabasePath(base))
	}
}

// Rust: platform/app_identity.rs::dev_identity_is_disjoint_from_production
// Parity: CORE-086, CORE-089.
func TestDevIdentityIsDisjointFromProduction(t *testing.T) {
	prod := ProductionIdentity()
	dev := NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	if dev.DataFolderName() != "DringgPhoneDesktop.dev" {
		t.Error(dev.DataFolderName())
	}
	if dev.CredentialService() != "org.dringg.phone.desktop.dev.sip" {
		t.Error(dev.CredentialService())
	}
	if dev.CredentialService() == prod.CredentialService() || dev.DataFolderName() == prod.DataFolderName() || dev.PrefKey("x") == prod.PrefKey("x") {
		t.Error("not disjoint")
	}
	base := filepath.FromSlash("/tmp/base")
	// Path::starts_with is component-wise: the dev directory must not be inside the production one.
	prodDir, devDir := prod.DataDirectory(base), dev.DataDirectory(base)
	if strings.HasPrefix(devDir+string(filepath.Separator), prodDir+string(filepath.Separator)) {
		t.Error("not nested inside production data")
	}
	if dev.DatabasePath(base) == prod.DatabasePath(base) {
		t.Error("same database")
	}
	if dev.DatabasePath(base) != filepath.FromSlash("/tmp/base/DringgPhoneDesktop.dev/dringg.sqlite") {
		t.Error(dev.DatabasePath(base))
	}
}

// Rust: platform/app_identity.rs::macos_app_id_is_not_the_desktop_production_id
// Parity: CORE-086.
func TestMacosAppIdIsNotTheDesktopProductionId(t *testing.T) {
	mac := NewAppIdentity(domain.Some("org.dringg.phone"))
	if mac.IsProduction() {
		t.Error("is production")
	}
	if mac.CredentialService() == ProductionIdentity().CredentialService() {
		t.Error("same service")
	}
	if mac.DataFolderName() == "DringgPhone" {
		t.Error("data folder")
	}
}

// Rust: platform/app_identity.rs::missing_or_hostile_ids_never_fall_back_to_production
// Parity: CORE-085.
func TestMissingOrHostileIdsNeverFallBackToProduction(t *testing.T) {
	if NewAppIdentity(domain.None[string]()).AppID() != UnbundledAppID {
		t.Error("none")
	}
	if NewAppIdentity(domain.Some("  ")).AppID() != UnbundledAppID {
		t.Error("blank")
	}
	if NewAppIdentity(domain.None[string]()).IsProduction() {
		t.Error("none is production")
	}
	evil := NewAppIdentity(domain.Some("../../x/y z"))
	if strings.Contains(evil.DataFolderName(), "/") {
		t.Error("slash")
	}
	if evil.IsProduction() {
		t.Error("evil is production")
	}
	if strings.Contains(NewAppIdentity(domain.Some("org.dringg.phone.desktop/../x")).DataFolderName(), "/") {
		t.Error("slash 2")
	}
	if !NewAppIdentity(domain.Some("org.dringg.phone.desktop\n")).IsProduction() {
		t.Error("trimmed, still production")
	}
	if len(NewAppIdentity(domain.Some(strings.Repeat("a", 500))).AppID()) > 120 {
		t.Error("too long")
	}
	// Non-ASCII is replaced, never passed through.
	for _, r := range NewAppIdentity(domain.Some("org.dringg.\u202Ex")).AppID() {
		if r >= 0x80 {
			t.Error("non-ASCII passed through")
		}
	}
}

// Rust: platform/app_identity.rs::preference_keys_are_namespaced
// Parity: CORE-088.
func TestPreferenceKeysAreNamespaced(t *testing.T) {
	dev := NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	if dev.PrefKey("appearance") != "org.dringg.phone.desktop.dev.pref.appearance" {
		t.Error(dev.PrefKey("appearance"))
	}
}

// Rust: platform/secret_store.rs::round_trip_and_errors_are_surfaced
// Parity: CORE-092, CORE-093.
func TestRoundTripAndErrorsAreSurfaced(t *testing.T) {
	s := NewInMemorySecretStore()
	a := domain.UUIDFromUint64(1)
	if got, err := s.Password(a); err != nil || got.IsSome() {
		t.Fatalf("empty: %v %v", got, err)
	}
	if err := s.SetPassword(domain.NewSecret("first"), a); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPassword(domain.NewSecret("second"), a); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Password(a); !domain.SecretOptionEqual(got, domain.SomeSecret("second")) {
		t.Errorf("got %v", got)
	}
	if err := s.DeletePassword(a); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Password(a); err != nil || got.IsSome() {
		t.Fatalf("deleted: %v %v", got, err)
	}
	if err := s.DeletePassword(a); err != nil {
		t.Fatal(err)
	}
	s.SetFailure(domain.Some(SecretStoreError{Operation: "read", Status: domain.Some(int64(-25293)), Message: "denied"}))
	_, err := s.Password(a)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "second") {
		t.Error("error mentions the secret")
	}
}

// new (no Rust test): CORE-093/CORE-094 error text per operation and failure injection scopes.
func TestSecretStoreErrorTextAndFailureScopes(t *testing.T) {
	cases := map[string]string{
		"read":   "credential store read failed: m",
		"write":  "credential store write failed: m",
		"delete": "credential store delete failed: m",
		"other":  "credential store other failed: m",
	}
	for op, want := range cases {
		if got := (SecretStoreError{Operation: op, Message: "m"}).Error(); got != want {
			t.Errorf("%s: %q", op, got)
		}
	}
	s := NewInMemorySecretStore()
	u := domain.UUIDFromUint64(2)
	s.SetFailingOp("write", "disk")
	var se SecretStoreError
	if err := s.SetPassword(domain.NewSecret("x"), u); !errors.As(err, &se) || se.Status != domain.Some(int64(-1)) || se.Message != "disk" {
		t.Errorf("write failure: %v", err)
	}
	if _, err := s.Password(u); err != nil {
		t.Error("only writes fail")
	}
	s.ClearFailingOp()
	if err := s.SetPassword(domain.NewSecret("x"), u); err != nil || !s.Contains(u) || s.Count() != 1 {
		t.Error("after clear")
	}
	s.SetFailure(domain.Some(SecretStoreError{Operation: "delete", Message: "all"}))
	if _, err := s.Password(u); err == nil {
		t.Error("global failure applies to every operation")
	}
	s.SetFailure(domain.None[SecretStoreError]())
	if _, err := s.Password(u); err != nil {
		t.Error("cleared")
	}
	_ = s.SetPassword(domain.NewSecret("hunter2"), u)
	if got := fmt.Sprintf("%v %+v %#v %s", s, s, s, s); strings.Contains(got, "hunter2") {
		t.Errorf("store prints its items: %s", got)
	}
}

// new (no Rust test): CORE-090/CORE-091 preferences.
func TestPreferencesBoolsAndDefaults(t *testing.T) {
	p := NewInMemoryPreferences()
	if !p.IsEmpty() || GetBool(p, "k").IsSome() {
		t.Error("missing key")
	}
	SetBool(p, "k", true)
	if p.GetString("k") != domain.Some("true") || GetBool(p, "k") != domain.Some(true) {
		t.Error("true")
	}
	SetBool(p, "k", false)
	if p.GetString("k") != domain.Some("false") || GetBool(p, "k") != domain.Some(false) {
		t.Error("false")
	}
	p.SetString("k", "True")
	if GetBool(p, "k").IsSome() {
		t.Error("only exact true/false")
	}
	if err := p.TrySetString("d", "v"); err == nil || err.Error() != "Durable preferences unavailable" || p.GetString("d").IsSome() {
		t.Errorf("default try_set_string: %v", err)
	}
	if p.Len() != 1 {
		t.Error("len")
	}
	p.Remove("k")
	if !p.IsEmpty() {
		t.Error("remove")
	}
}

// new (no Rust test): CORE-099 network snapshot.
func TestNetworkPathSnapshotDefaults(t *testing.T) {
	s := NewNetworkPathSnapshot(true)
	if s.Status() != NetworkOnline || s.Primary.IsSome() || len(s.InterfaceNames) != 0 || !s.SupportsIPv4 || !s.SupportsIPv6 {
		t.Errorf("%+v", s)
	}
	s.Satisfied = false
	s.InterfaceNames["en1"] = struct{}{}
	s.InterfaceNames["en0"] = struct{}{}
	if s.Status() != NetworkOffline || !reflect.DeepEqual(s.SortedInterfaceNames(), []string{"en0", "en1"}) {
		t.Error("offline / sorted names")
	}
	a, b := NewNetworkPathSnapshot(true), NewNetworkPathSnapshot(true)
	if !a.Equal(b) || !a.Equal(NetworkPathSnapshot{Satisfied: true, SupportsIPv4: true, SupportsIPv6: true}) {
		t.Error("equal snapshots")
	}
	b.InterfaceNames["en0"] = struct{}{}
	if a.Equal(b) {
		t.Error("names differ")
	}
	var zero NetworkStatus
	if zero != NetworkOnline {
		t.Error("zero is Online")
	}
}

// new (no Rust test): the fake sources deliver to the registered callback until stopped.
func TestFakeSources(t *testing.T) {
	var path atomic.Int32
	n := NewFakeNetworkPathSource()
	n.Emit(NewNetworkPathSnapshot(true)) // nobody listens: no-op
	n.Start(func(s NetworkPathSnapshot) { path.Add(1) })
	n.Emit(NewNetworkPathSnapshot(false))
	if !n.IsStarted() || path.Load() != 1 {
		t.Error("network start")
	}
	n.Stop()
	n.Emit(NewNetworkPathSnapshot(false))
	if n.IsStarted() || path.Load() != 1 {
		t.Error("network stop")
	}
	var wake, hw atomic.Int32
	w := NewFakeWakeSource()
	w.Start(func() { wake.Add(1) })
	w.Fire()
	w.Stop()
	w.Fire()
	h := NewFakeAudioHardwareSource()
	h.Start(func() { hw.Add(1) })
	h.Fire()
	if !h.IsStarted() {
		t.Error("hw started")
	}
	h.Stop()
	h.Fire()
	if wake.Load() != 1 || hw.Load() != 1 || w.IsStarted() || h.IsStarted() {
		t.Error("wake/hw")
	}
}

// new (no Rust test): CORE-100/CORE-101 ids and clocks.
func TestSequentialIDsAndClocks(t *testing.T) {
	var ids SequentialIDs
	if ids.NewUUID() != domain.UUIDFromUint64(0xA000_0001) || ids.NewUUID() != domain.UUIDFromUint64(0xA000_0002) {
		t.Error("sequential ids")
	}
	c := NewManualClock(domain.TimestampFromSecs(10))
	c.AdvanceSecs(5)
	if c.Now() != domain.TimestampFromSecs(15) || c.UTCOffsetMinutes(0) != 0 {
		t.Error("manual clock")
	}
	c.SetUTCOffsetMinutes(-90)
	c.Set(domain.TimestampFromSecs(1))
	if c.Now() != 1000 || c.UTCOffsetMinutes(0) != -90 {
		t.Error("manual clock set")
	}
	var sc SystemClock
	if sc.Now() <= 0 || sc.UTCOffsetMinutes(0) != 0 {
		t.Error("system clock")
	}
}

// new (no Rust test): CORE-095/CORE-097/CORE-098 notifier.
func TestFakeNotifier(t *testing.T) {
	if IncomingID(7) != "incoming.7" || MissedID(7) != "missed.7" {
		t.Error("ids")
	}
	if (NotificationContent{Kind: NotificationIncomingCall}).Category() != "org.dringg.call.incoming" ||
		(NotificationContent{Kind: NotificationMissedCall}).Category() != "org.dringg.call.missed" {
		t.Error("categories")
	}
	n := NewFakeNotifier()
	if n.Authorization() != AuthNotDetermined {
		t.Error("default status")
	}
	if n.RequestAuthorization() != AuthAuthorized || n.AuthRequests() != 1 || n.Authorization() != AuthAuthorized {
		t.Error("default grant")
	}
	n2 := NewFakeNotifier()
	n2.SetGrant(AuthDenied)
	if n2.RequestAuthorization() != AuthDenied {
		t.Error("configured grant")
	}
	n2.SetStatus(AuthAuthorized)
	if n2.RequestAuthorization() != AuthAuthorized || n2.AuthRequests() != 2 {
		t.Error("an established status is kept")
	}
	n.Post(NotificationContent{Identifier: IncomingID(1)})
	n.Post(NotificationContent{Identifier: MissedID(2)})
	n.Remove([]string{IncomingID(1)})
	if !reflect.DeepEqual(n.Live(), []string{"missed.2"}) || len(n.Posted()) != 2 || !reflect.DeepEqual(n.Removed(), []string{"incoming.1"}) {
		t.Error("live/posted/removed")
	}
	if AnswerAction(3) == DeclineAction(3) || AnswerAction(3) != AnswerAction(3) || OpenAction().Kind != ActionOpen {
		t.Error("actions")
	}
}

package platform

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// winNorm simulates what Windows does to a path component: trailing dots and spaces are dropped and the comparison
// is case-insensitive.
func winNorm(s string) string { return strings.ToLower(strings.TrimRight(s, ". ")) }

var windowsReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CLOCK$": true}

func isReservedDeviceName(component string) bool {
	base := strings.ToUpper(component)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i] // "CON.txt" is reserved too
	}
	base = strings.TrimRight(base, " ")
	if windowsReserved[base] {
		return true
	}
	for _, p := range []string{"COM", "LPT"} {
		if len(base) == 4 && strings.HasPrefix(base, p) && base[3] >= '0' && base[3] <= '9' {
			return true
		}
	}
	return false
}

func TestZeroAppIdentityIsTheUnbundledIdentityNeverProduction(t *testing.T) {
	var zero AppIdentity
	un := NewAppIdentity(domain.None[string]())
	if zero != un || zero != NewAppIdentity(domain.Some(UnbundledAppID)) || zero != NewAppIdentity(domain.Some("  ")) {
		t.Error("the zero value is the unbundled identity")
	}
	if zero.IsProduction() || zero.AppID() != UnbundledAppID {
		t.Error(zero.AppID())
	}
	for name, got := range map[string]string{
		"folder": zero.DataFolderName(), "service": zero.CredentialService(), "log": zero.LogSubsystem(), "pref": zero.PrefKey("x"),
		"dir": zero.DataDirectory("/b"), "db": zero.DatabasePath("/b"),
	} {
		if strings.HasSuffix(got, ".") || strings.HasSuffix(got, " ") || strings.Contains(got, "..") {
			t.Errorf("%s %q", name, got)
		}
	}
	if zero.DataFolderName() != un.DataFolderName() || zero.CredentialService() != un.CredentialService() || zero.PrefKey("k") != un.PrefKey("k") {
		t.Error("accessors differ from NewAppIdentity(\"\")")
	}
	if zero.DataFolderName() == ProductionIdentity().DataFolderName() || winNorm(zero.DataFolderName()) == winNorm("DringgPhoneDesktop") {
		t.Error("zero value reaches the production folder")
	}
	if zero.CredentialService() == ProductionIdentity().CredentialService() {
		t.Error("zero value shares the credential service")
	}
}

func TestExistingIdsMapAsBefore(t *testing.T) {
	for id, want := range map[string]string{
		ProductionAppID:                "DringgPhoneDesktop",
		"org.dringg.phone.desktop.dev": "DringgPhoneDesktop.dev",
		"org.dringg.phone.mygo.dev":    "DringgPhoneDesktop.org.dringg.phone.mygo.dev",
		"org.dringg.phone":             "DringgPhoneDesktop.org.dringg.phone",
		UnbundledAppID:                 "DringgPhoneDesktop.unbundled",
	} {
		if got := NewAppIdentity(domain.Some(id)).DataFolderName(); got != want {
			t.Errorf("%s -> %s, want %s", id, got, want)
		}
	}
}

func TestHostileIdsNeverAliasAnotherFolder(t *testing.T) {
	valid := []string{
		ProductionAppID, "org.dringg.phone.desktop.dev", "org.dringg.phone.mygo.dev", "org.dringg.phone", UnbundledAppID, "",
		"org.dringg.phone.desktop.staging", "org.dringg.phone.desktop.dev2", "app.one", "app.two",
	}
	hostile := []string{
		".", "..", "...", " . ", "org.dringg.phone.desktop.", "org.dringg.phone.desktop..", "org.dringg.phone.desktop.dev.",
		"org.dringg.phone.desktop. ", "org.dringg.phone.desktop.dev. ", "org.dringg.phone.desktop.dev . ", "org.dringg.phone.desktop. . ",
		"org.dringg.phone.desktop.dev...", "org.dringg.phone.desktop\\dev", "org.dringg.phone.desktop/dev", "org.dringg.phone.desktop:dev",
		"..\\..\\x", "../../x", "C:\\Windows", "\\\\server\\share", "/etc/passwd", "org.dringg.phone.desktop.dev:stream",
		"CON", "NUL", "COM1", "con", "LPT1", "org.dringg.phone.desktop.CON", "org.dringg.phone.desktop.NUL", "org.dringg.phone.desktop.COM1",
		"org.dringg.phone.desktop.NUL.", "AUX.txt", "org.dringg.phone.desktop.\x00dev", "org.dringg.phone.desktop.dev\u202e",
		strings.Repeat(".", 300), strings.Repeat("a", 119) + ".", strings.Repeat("a", 200) + "...",
	}
	prodFolder := ProductionIdentity().DataFolderName()
	base := filepath.Join(filepath.FromSlash("/tmp"), "base")
	type entry struct{ id, appID, folder string }
	var all []entry
	check := func(raw string, isHostile bool) {
		id := NewAppIdentity(domain.Some(raw))
		folder := id.DataFolderName()
		label := fmt.Sprintf("id %q -> folder %q", raw, folder)
		if raw != ProductionAppID && id.IsProduction() {
			t.Errorf("%s: is production", label)
		}
		if raw != ProductionAppID && (folder == prodFolder || winNorm(folder) == winNorm(prodFolder)) {
			t.Errorf("%s: aliases the production folder", label)
		}
		for what, name := range map[string]string{"folder": folder, "app id": id.AppID(), "service": id.CredentialService(), "log": id.LogSubsystem(), "pref key": id.PrefKey("x")} {
			if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || name == "" {
				t.Errorf("%s: %s %q ends with '.' or space", label, what, name)
			}
		}
		if strings.ContainsAny(folder, `/\:`+"\x00") || strings.ContainsFunc(folder, func(r rune) bool { return r < 0x20 || r >= 0x80 }) {
			t.Errorf("%s: unsafe characters", label)
		}
		if isReservedDeviceName(folder) {
			t.Errorf("%s: reserved device name", label)
		}
		if !strings.HasPrefix(folder, "DringgPhoneDesktop") {
			t.Errorf("%s: folder must start with the fixed prefix", label)
		}
		dir := id.DataDirectory(base)
		if filepath.Dir(dir) != base || filepath.Base(dir) != folder {
			t.Errorf("%s: directory %q is not a direct child of the base", label, dir)
		}
		if rel, err := filepath.Rel(base, id.DatabasePath(base)); err != nil || strings.HasPrefix(rel, "..") || strings.Count(rel, string(filepath.Separator)) != 1 {
			t.Errorf("%s: database path escapes: %q %v", label, rel, err)
		}
		all = append(all, entry{raw, id.AppID(), folder})
	}
	for _, id := range valid {
		check(id, false)
	}
	for _, id := range hostile {
		check(id, true)
	}
	// Distinct identities never share a folder, also after Windows normalisation. Equal effective ids are the same
	// identity (for example "." and the unbundled id).
	for i, a := range all {
		for _, b := range all[i+1:] {
			if a.appID == b.appID || strings.EqualFold(a.appID, b.appID) {
				continue // the same identity (all-dots ids are the unbundled one); letter case is documented as not folded
			}
			if strings.EqualFold(strings.TrimPrefix(a.appID, ProductionAppID+"."), b.appID) || strings.EqualFold(strings.TrimPrefix(b.appID, ProductionAppID+"."), a.appID) {
				continue // documented limitation inherited from Rust: `org.dringg.phone.desktop.X` and `X` share a folder
			}
			if winNorm(a.folder) == winNorm(b.folder) {
				t.Errorf("ids %q and %q (app ids %q, %q) share the folder %q", a.id, b.id, a.appID, b.appID, a.folder)
			}
		}
	}
	// The all-dots ids are the unbundled identity.
	for _, raw := range []string{".", "..", "...", " . ", strings.Repeat(".", 300)} {
		if NewAppIdentity(domain.Some(raw)) != (AppIdentity{}) {
			t.Errorf("%q should be the unbundled identity", raw)
		}
	}
	// Trailing dots are replaced, not trimmed: the id keeps its distinction.
	if got := NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev.")).DataFolderName(); got != "DringgPhoneDesktop.dev_" {
		t.Error(got)
	}
	if got := NewAppIdentity(domain.Some("org.dringg.phone.desktop.")).DataFolderName(); got != "DringgPhoneDesktop.org.dringg.phone.desktop_" {
		t.Error(got)
	}
	if got := NewAppIdentity(domain.Some("org.dringg.phone.desktop.CON")).DataFolderName(); got != "DringgPhoneDesktop.CON" {
		t.Error(got)
	}
	if got := NewAppIdentity(domain.Some("CON")).DataFolderName(); got != "DringgPhoneDesktop.CON" {
		t.Error(got)
	}
}

func TestSecretStoreErrorValueAndPointerForms(t *testing.T) {
	want := SecretStoreError{Operation: "write", Status: domain.Some(int64(-25299)), Message: "duplicate"}
	var ptr error = &want
	forms := map[string]error{
		"value": want, "pointer": ptr, "wrapped value": fmt.Errorf("x: %w", want), "wrapped pointer": fmt.Errorf("x: %w", ptr),
		"joined": errors.Join(errors.New("a"), ptr),
	}
	for name, err := range forms {
		var v SecretStoreError
		if !errors.As(err, &v) || v != want {
			t.Errorf("%s: value target %+v", name, v)
		}
		var p *SecretStoreError
		if !errors.As(err, &p) || p == nil || *p != want {
			t.Errorf("%s: pointer target", name)
		}
		if got, ok := AsSecretStoreError(err); !ok || got != want {
			t.Errorf("%s: helper", name)
		}
		if got, _ := AsSecretStoreError(err); got.Error() != want.Error() {
			t.Error("localized text differs")
		}
	}
	if _, ok := AsSecretStoreError(errors.New("x")); ok {
		t.Error("foreign error")
	}
	if _, ok := AsSecretStoreError(nil); ok {
		t.Error("nil")
	}
}

func TestOutOfRangeEnumsAreExplicit(t *testing.T) {
	if NetworkStatus(7).String() != "NetworkStatus(7)" || NetworkStatus(-1).String() == "Online" {
		t.Error(NetworkStatus(7).String())
	}
	if NetworkOnline.String() != "Online" || NetworkOffline.String() != "Offline" {
		t.Error("known values")
	}
	if (NotificationContent{Kind: NotificationKind(9)}).Category() != "" || (NotificationContent{Kind: NotificationKind(-1)}).Category() != "" {
		t.Error("an unknown kind must not be an incoming-call notification")
	}
	if (NotificationContent{Kind: NotificationIncomingCall}).Category() != IncomingCategory || (NotificationContent{}).Category() != IncomingCategory ||
		(NotificationContent{Kind: NotificationMissedCall}).Category() != MissedCategory {
		t.Error("known kinds")
	}
}

const storeSecret = "hunter2-Pa55"

type storeHolder struct {
	store     InMemorySecretStore
	Store     InMemorySecretStore
	ptr       *InMemorySecretStore
	Ptr       *InMemorySecretStore
	byValueAs any
}

func TestInMemorySecretStoreNeverShowsPasswords(t *testing.T) {
	u1, u2 := domain.UUIDFromRandomBytes([16]byte{1}), domain.UUIDFromRandomBytes([16]byte{2})
	fill := func(s *InMemorySecretStore) *InMemorySecretStore {
		if err := s.SetPassword(domain.NewSecret(storeSecret), u1); err != nil {
			t.Fatal(err)
		}
		_ = s.SetPassword(domain.NewSecret(storeSecret+"-2"), u2)
		return s
	}
	h := &storeHolder{}
	fill(&h.store)
	fill(&h.Store)
	h.ptr, h.Ptr = fill(NewInMemorySecretStore()), fill(NewInMemorySecretStore())
	h.byValueAs = h.Ptr
	check := func(what, out string) {
		t.Helper()
		for _, f := range []string{storeSecret, hex.EncodeToString([]byte(storeSecret)), "hunter2"} {
			if strings.Contains(out, f) {
				t.Errorf("%s leaks %q: %s", what, f, out)
			}
		}
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
		check("holder "+verb, fmt.Sprintf(verb, h))
		check("slice "+verb, fmt.Sprintf(verb, []*storeHolder{h}))
		check("ptr "+verb, fmt.Sprintf(verb, h.ptr))
		check("map "+verb, fmt.Sprintf(verb, map[string]*InMemorySecretStore{"a": h.Ptr}))
	}
	for name, v := range map[string]any{"store": h.Ptr, "holder": h, "slice": []any{h.Ptr, h}} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		check(name+" json", string(b))
	}
	for _, mk := range []func(*bytes.Buffer) *slog.Logger{
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) },
		func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) },
	} {
		var buf bytes.Buffer
		mk(&buf).Info("m", "store", h.Ptr, "holder", h, "any", slog.AnyValue(h.ptr))
		check("slog", buf.String())
	}
	// The functionality is unchanged.
	if got, _ := h.Ptr.Password(u1); !domain.SecretOptionEqual(got, domain.SomeSecret(storeSecret)) {
		t.Error("password round trip")
	}
	if !h.Ptr.Contains(u2) || h.Ptr.Count() != 2 {
		t.Error("contains/count")
	}
}

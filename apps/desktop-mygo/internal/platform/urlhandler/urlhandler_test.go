package urlhandler

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/links"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

func ident(id string) platform.AppIdentity { return platform.NewAppIdentity(domain.Some(id)) }

var en = i18n.NewLocalizer(nil)

// Rust: url_handler.rs::status_from_owners
func TestStatusFromOwners(t *testing.T) {
	S, P, T := links.SchemeSip, links.SchemeSips, links.SchemeTel
	if s := StatusFromOwners([]SchemeOwner{{S, OwnerUs}, {P, OwnerUs}, {T, OwnerUs}}); s.Kind != Registered {
		t.Error(s)
	}
	if s := StatusFromOwners([]SchemeOwner{{S, OwnerNobody}, {P, OwnerNobody}, {T, OwnerNobody}}); s.Kind != NotRegistered {
		t.Error(s)
	}
	partly := StatusFromOwners([]SchemeOwner{{S, OwnerUs}, {P, OwnerNobody}, {T, OwnerOtherApp}})
	if !partly.Equal(Status{Kind: Partly, OtherApp: []links.Scheme{T}, Unset: []links.Scheme{P}}) {
		t.Error(partly)
	}
	if txt, _ := partly.Text(en); txt != "tel: links open in another app; sips: links open in no app." {
		t.Error(txt)
	}
	if txt, _ := (Status{Kind: Registered}).Text(en); txt != "sip:, sips: and tel: links open in Dringg Phone." {
		t.Error(txt)
	}
	if _, ok := (Status{Kind: Unsupported}).Text(en); ok {
		t.Error("unsupported has no row")
	}
}

// Rust: url_handler.rs::linux_registration_round_trip
func TestLinuxRegistrationRoundTrip(t *testing.T) {
	base := t.TempDir()
	data, config := filepath.Join(base, "data"), filepath.Join(base, "config")
	os.MkdirAll(config, 0o755)
	os.WriteFile(filepath.Join(config, "mimeapps.list"), []byte("[Default Applications]\nx-scheme-handler/tel=other.desktop;\ntext/html=firefox.desktop;\n"), 0o644)
	r := New(Config{GOOS: "linux", Identity: ident("org.dringg.phone.desktop.dev"), Exe: "/usr/bin/dringg-desktop", DataHome: data, ConfigHome: config})
	want := Status{Kind: Partly, OtherApp: []links.Scheme{links.SchemeTel}, Unset: []links.Scheme{links.SchemeSip, links.SchemeSips}}
	if s := r.Status(); !s.Equal(want) {
		t.Fatalf("%+v", s)
	}
	s, err := r.Register()
	if err != nil || s.Kind != Registered {
		t.Fatalf("%+v %v", s, err)
	}
	e, _ := os.ReadFile(filepath.Join(data, "applications/org.dringg.phone.desktop.dev.desktop"))
	if !strings.Contains(string(e), "Exec=/usr/bin/dringg-desktop %u\n") {
		t.Error(string(e))
	}
	l, _ := os.ReadFile(filepath.Join(config, "mimeapps.list"))
	if !strings.Contains(string(l), "text/html=firefox.desktop;") {
		t.Error(string(l))
	}
	if err := r.Unregister(); err != nil {
		t.Fatal(err)
	}
	if s := r.Status(); s.Kind != NotRegistered {
		t.Errorf("after unregister %+v", s)
	}
}

// new (no Rust test): PLAT-055/049: our default without our desktop file is not "Us"; a foreign launcher is never overwritten.
func TestLinuxStatusNeedsTheDesktopFile(t *testing.T) {
	base := t.TempDir()
	cfg := Config{GOOS: "linux", Identity: ident(platform.MyGoDevAppID), Exe: "/usr/bin/x", DataHome: filepath.Join(base, "d"), ConfigHome: filepath.Join(base, "c")}
	os.MkdirAll(cfg.ConfigHome, 0o755)
	ours := "org.dringg.phone.mygo.dev.desktop"
	os.WriteFile(filepath.Join(cfg.ConfigHome, "mimeapps.list"), []byte("[Default Applications]\nx-scheme-handler/sip="+ours+";\nx-scheme-handler/sips="+ours+";\nx-scheme-handler/tel="+ours+";\n"), 0o644)
	if s := New(cfg).Status(); s.Kind != NotRegistered {
		t.Errorf("%+v", s)
	}
	p := filepath.Join(cfg.DataHome, "applications", ours)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("[Desktop Entry]\nName=foreign\n"), 0o644)
	if _, err := New(cfg).Register(); err == nil {
		t.Error("foreign overwritten")
	}
	if b, _ := os.ReadFile(p); !strings.Contains(string(b), "foreign") {
		t.Error("changed")
	}
	cfg.DataHome = ""
	if _, err := New(cfg).Register(); err == nil {
		t.Error("no data home accepted")
	}
}

func winCfg(id platform.AppIdentity, reg winreg.Registry) Config {
	return Config{GOOS: "windows", Identity: id, Exe: `C:\Apps\dringg.exe`, Registry: reg}
}

// new (no Rust test): Windows status and registration over the in-memory registry (PLAT-059..065).
func TestWindowsRegistrationAndStatus(t *testing.T) {
	reg := &winreg.Memory{}
	prod := New(winCfg(platform.ProductionIdentity(), reg))
	if s := prod.Status(); s.Kind != NotRegistered {
		t.Errorf("%+v", s)
	}
	s, err := prod.Register()
	if err != nil || s.Kind != Registered {
		t.Fatalf("%+v %v", s, err)
	}
	if got := prod.SystemSettingsURI(); got != "ms-settings:defaultapps" {
		t.Error(got)
	}
	if len(reg.Log) != 22 {
		t.Errorf("%d writes", len(reg.Log))
	}
	// the user's choice wins: Skype for tel
	reg.WriteString(winreg.UserChoiceKey(links.SchemeTel), "ProgId", "Skype.tel")
	if s := prod.Status(); !s.Equal(Status{Kind: Partly, OtherApp: []links.Scheme{links.SchemeTel}}) {
		t.Errorf("%+v", s)
	}
	// the app itself is chosen (case-insensitive)
	reg.WriteString(winreg.UserChoiceKey(links.SchemeTel), "ProgId", "dringgphonedesktop.calllink")
	if s := prod.Status(); s.Kind != Registered {
		t.Errorf("%+v", s)
	}
	// write failure stops with an error
	bad := &winreg.Memory{FailWrites: errors.New("denied")}
	if _, err := New(winCfg(platform.ProductionIdentity(), bad)).Register(); err == nil || len(bad.Log) != 0 {
		t.Error(err)
	}
}

// new (no Rust test): PLAT-062 deviation: a development identity never writes the shared scheme classes; production never
// replaces another app's command.
func TestWindowsSchemeClassesAreNeverTakenFromAnotherApp(t *testing.T) {
	reg := &winreg.Memory{}
	reg.WriteString(winreg.SchemeCommandKey(links.SchemeTel), "", `"C:\Skype\skype.exe" "%1"`)
	reg.Log = nil
	dev := New(winCfg(ident(platform.MyGoDevAppID), reg))
	if _, err := dev.Register(); err != nil {
		t.Fatal(err)
	}
	if len(reg.Log) != 10 {
		t.Errorf("%d writes", len(reg.Log))
	}
	// every key the dev identity wrote carries the dev data folder, or is the shared RegisteredApplications parent
	for _, l := range reg.Log {
		if !strings.Contains(l, "org.dringg.phone.mygo.dev") && !strings.HasPrefix(l, `write Software\RegisteredApplications`) {
			t.Errorf("unexpected key %s", l)
		}
	}
	if c, _ := reg.ReadString(winreg.SchemeCommandKey(links.SchemeTel), ""); !strings.Contains(c, "skype") {
		t.Error("tel command replaced")
	}
	prod := New(winCfg(platform.ProductionIdentity(), reg))
	if _, err := prod.Register(); err != nil {
		t.Fatal(err)
	}
	if c, _ := reg.ReadString(winreg.SchemeCommandKey(links.SchemeTel), ""); !strings.Contains(c, "skype") {
		t.Error("production replaced another app's tel command")
	}
	if c, _ := reg.ReadString(winreg.SchemeCommandKey(links.SchemeSip), ""); c != winreg.OpenCommand(`C:\Apps\dringg.exe`) {
		t.Errorf("sip: %q", c)
	}
}

type fakeHost struct {
	registered map[string]bool
	calls      []string
	fail       string
}

func (f *fakeHost) RegisterURLScheme(s string) error {
	f.calls = append(f.calls, "register "+s)
	if s == f.fail {
		return errors.New("the app does not declare the URL scheme")
	}
	f.registered[s] = true
	return nil
}
func (f *fakeHost) IsURLSchemeRegistered(s string) bool { return f.registered[s] }

// new (no Rust test): macOS goes through the injected MyGo host only (never a real call here).
func TestMacOSUsesTheHost(t *testing.T) {
	h := &fakeHost{registered: map[string]bool{}}
	r := New(Config{GOOS: "darwin", Host: h})
	if r.Status().Kind != NotRegistered {
		t.Error("status")
	}
	s, err := r.Register()
	if err != nil || s.Kind != Registered || len(h.calls) != 3 {
		t.Fatalf("%+v %v %v", s, err, h.calls)
	}
	h2 := &fakeHost{registered: map[string]bool{}, fail: "sips"}
	s, err = New(Config{GOOS: "darwin", Host: h2}).Register()
	if err == nil || !strings.Contains(err.Error(), "sips") || len(h2.calls) != 2 || s.Kind != Partly {
		t.Errorf("%+v %v %v", s, err, h2.calls)
	}
	if err := r.Unregister(); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
	if New(Config{GOOS: "darwin"}).Status().Kind != Unsupported {
		t.Error("no host")
	}
}

// new (no Rust test): other systems: Unsupported, nothing written; the fake counts registrations.
func TestUnsupportedOSAndFake(t *testing.T) {
	r := New(Config{GOOS: "plan9"})
	if r.Status().Kind != Unsupported {
		t.Error("status")
	}
	if _, err := r.Register(); !errors.Is(err, ErrUnsupported) {
		t.Error(err)
	}
	f := NewFake(Status{Kind: NotRegistered})
	if s, _ := f.Register(); s.Kind != Registered || f.Registrations() != 1 {
		t.Error("fake")
	}
}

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
// Parity rows: PLAT-056, PLAT-057.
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
// Parity rows: PLAT-048, PLAT-055.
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
	if !strings.Contains(string(e), "Exec=/usr/bin/dringg-desktop --open-link %u\n") {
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

// new (no Rust test): our default without our desktop file is not "Us"; a foreign launcher is never overwritten.
// Parity rows: PLAT-055.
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

// new (no Rust test): Windows status and registration over the in-memory registry.
// Parity rows: PLAT-063, PLAT-065.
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
	if len(reg.Log) != 25 {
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

// new (no Rust test): parity-gaps D7 deviation: a development identity never writes the shared scheme classes; production never
// replaces another app's command.
func TestWindowsSchemeClassesAreNeverTakenFromAnotherApp(t *testing.T) {
	reg := &winreg.Memory{}
	reg.WriteString(winreg.SchemeCommandKey(links.SchemeTel), "", `"C:\Skype\skype.exe" "%1"`)
	reg.Log = nil
	dev := New(winCfg(ident(platform.MyGoDevAppID), reg))
	if _, err := dev.Register(); err != nil {
		t.Fatal(err)
	}
	if len(reg.Log) != 10 { // ProgID values only: the shared scheme classes are never written by a development identity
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
	if c, _ := reg.ReadString(winreg.SchemeCommandKey(links.SchemeSip), ""); c != winreg.OpenCommand(`C:\Apps\dringg.exe`) || c != `"C:\Apps\dringg.exe" --open-link "%1"` {
		t.Errorf("sip: %q", c)
	}
}

// new (F10): a class that exists with only a key default or DelegateExecute (no command value) is another app's: not overwritten.
func TestWindowsForeignClassWithoutCommandIsNotOverwritten(t *testing.T) {
	reg := &winreg.Memory{}
	reg.WriteString(winreg.SchemeClassKey(links.SchemeTel), "", "URL:Teams tel")                                // key default only
	reg.WriteString(winreg.SchemeClassKey(links.SchemeSips)+`\shell\open\command`, "DelegateExecute", "{GUID}") // DelegateExecute, empty default
	reg.Log = nil
	if _, err := New(winCfg(platform.ProductionIdentity(), reg)).Register(); err != nil {
		t.Fatal(err)
	}
	for _, l := range reg.Log {
		if strings.HasPrefix(l, `write Software\Classes\tel`) || strings.HasPrefix(l, `write Software\Classes\sips`) {
			t.Errorf("foreign class written: %s", l)
		}
	}
	if v, _ := reg.ReadString(winreg.SchemeClassKey(links.SchemeTel), ""); v != "URL:Teams tel" {
		t.Errorf("default replaced: %q", v)
	}
	if _, ok := reg.ReadString(winreg.SchemeCommandKey(links.SchemeSips), ""); ok {
		t.Error("a command was written under a DelegateExecute class")
	}
	// a class that does not exist at all is written, marker included
	if v, ok := reg.ReadString(winreg.SchemeClassKey(links.SchemeSip), winreg.OwnerValueName); !ok || v != "org.dringg.phone.desktop" {
		t.Errorf("marker %q %v", v, ok)
	}
}

// new (F10): a previous self-install at ANOTHER executable path is ours (by marker) and is updated; a marker of another
// identity or a foreign command is not.
// Parity rows: PLAT-063.
func TestWindowsPreviousSelfInstallIsRecognisedAndUpdated(t *testing.T) {
	reg := &winreg.Memory{}
	old := `C:\Old\dringg.exe`
	prod := platform.ProductionIdentity()
	first := New(Config{GOOS: "windows", Identity: prod, Exe: old, Registry: reg})
	if s, err := first.Register(); err != nil || s.Kind != Registered {
		t.Fatalf("%+v %v", s, err)
	}
	moved := New(Config{GOOS: "windows", Identity: prod, Exe: `C:\New\dringg.exe`, Registry: reg})
	if s := moved.Status(); s.Kind != Registered { // recognised before it is updated (marker, not command equality)
		t.Errorf("status of the moved install: %+v", s)
	}
	reg.Log = nil
	if s, err := moved.Register(); err != nil || s.Kind != Registered {
		t.Fatalf("%+v %v", s, err)
	}
	for _, s := range links.AllSchemes {
		if c, _ := reg.ReadString(winreg.SchemeCommandKey(s), ""); c != `"C:\New\dringg.exe" --open-link "%1"` {
			t.Errorf("%s: %q", s, c)
		}
	}
	// the Rust app's own registration (no marker, its exact command) is ours as well
	rust := &winreg.Memory{}
	for _, s := range links.AllSchemes {
		rust.WriteString(winreg.SchemeCommandKey(s), "", winreg.LegacyOpenCommand(`C:\Rust\d.exe`))
	}
	if _, err := New(Config{GOOS: "windows", Identity: prod, Exe: `C:\Rust\d.exe`, Registry: rust}).Register(); err != nil {
		t.Fatal(err)
	}
	if c, _ := rust.ReadString(winreg.SchemeCommandKey(links.SchemeTel), ""); c != `"C:\Rust\d.exe" --open-link "%1"` {
		t.Errorf("legacy not updated: %q", c)
	}
	// the Rust app installed from ANOTHER path (no marker anywhere): recognised through the ProgID command it wrote, then updated
	old2 := &winreg.Memory{}
	for _, v := range winreg.URLHandlerValues(prod, `C:\Old\rust.exe`) {
		if v.Name != winreg.OwnerValueName {
			old2.WriteString(v.Key, v.Name, strings.ReplaceAll(v.Data, ` --open-link`, ``)) // the Rust command: "<exe>" "%1"
		}
	}
	if c, _ := old2.ReadString(winreg.SchemeCommandKey(links.SchemeSip), ""); c != `"C:\Old\rust.exe" "%1"` {
		t.Fatalf("setup: %q", c)
	}
	newer := New(Config{GOOS: "windows", Identity: prod, Exe: `C:\New\dringg.exe`, Registry: old2})
	if s := newer.Status(); s.Kind != Registered {
		t.Errorf("status before the update: %+v", s)
	}
	if _, err := newer.Register(); err != nil {
		t.Fatal(err)
	}
	for _, sc := range links.AllSchemes {
		if c, _ := old2.ReadString(winreg.SchemeCommandKey(sc), ""); c != `"C:\New\dringg.exe" --open-link "%1"` {
			t.Errorf("%s of the earlier install not updated: %q", sc, c)
		}
		if m, _ := old2.ReadString(winreg.SchemeClassKey(sc), winreg.OwnerValueName); m != "org.dringg.phone.desktop" {
			t.Errorf("%s: marker %q", sc, m)
		}
	}
	// a foreign class is still foreign next to such an install
	old2.WriteString(winreg.SchemeCommandKey(links.SchemeTel), "", `"C:\Skype\skype.exe" "%1"`)
	old2.WriteString(winreg.SchemeClassKey(links.SchemeTel), winreg.OwnerValueName, "")
	if _, err := New(Config{GOOS: "windows", Identity: prod, Exe: `C:\Newer\dringg.exe`, Registry: old2}).Register(); err != nil {
		t.Fatal(err)
	}
	if c, _ := old2.ReadString(winreg.SchemeCommandKey(links.SchemeTel), ""); !strings.Contains(c, "skype") {
		t.Errorf("foreign class replaced: %q", c)
	}
	// the same class marked by ANOTHER identity is left alone
	other := &winreg.Memory{}
	other.WriteString(winreg.SchemeClassKey(links.SchemeTel), winreg.OwnerValueName, "org.dringg.phone.desktop.dev")
	other.WriteString(winreg.SchemeCommandKey(links.SchemeTel), "", `"C:\Dev\d.exe" --open-link "%1"`)
	if _, err := New(winCfg(prod, other)).Register(); err != nil {
		t.Fatal(err)
	}
	if c, _ := other.ReadString(winreg.SchemeCommandKey(links.SchemeTel), ""); c != `"C:\Dev\d.exe" --open-link "%1"` {
		t.Errorf("another identity's class replaced: %q", c)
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
	r := New(Config{GOOS: "darwin", Host: h, Identity: platform.ProductionIdentity()})
	if r.Status().Kind != NotRegistered {
		t.Error("status")
	}
	s, err := r.Register()
	if err != nil || s.Kind != Registered || len(h.calls) != 3 {
		t.Fatalf("%+v %v %v", s, err, h.calls)
	}
	h2 := &fakeHost{registered: map[string]bool{}, fail: "sips"}
	s, err = New(Config{GOOS: "darwin", Host: h2, Identity: platform.ProductionIdentity()}).Register()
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

// new (macOS review): a development identity never changes the system-wide default handler unless asked explicitly.
func TestMacOSRefusesADevelopmentIdentity(t *testing.T) {
	for _, id := range []platform.AppIdentity{ident(platform.MyGoDevAppID), ident("org.dringg.phone.desktop.dev")} {
		h := &fakeHost{registered: map[string]bool{}}
		s, err := New(Config{GOOS: "darwin", Host: h, Identity: id}).Register()
		if !errors.Is(err, ErrDevelopmentIdentity) || len(h.calls) != 0 || s.Kind != NotRegistered {
			t.Errorf("%s: %+v %v %v", id.AppID(), s, err, h.calls)
		}
		h = &fakeHost{registered: map[string]bool{}}
		s, err = New(Config{GOOS: "darwin", Host: h, Identity: id, AllowDevelopmentDefault: true}).Register()
		if err != nil || s.Kind != Registered || len(h.calls) != 3 {
			t.Errorf("%s allowed: %+v %v %v", id.AppID(), s, err, h.calls)
		}
	}
	// the zero identity is not production either: the guard does not fail open
	hz := &fakeHost{registered: map[string]bool{}}
	if _, err := New(Config{GOOS: "darwin", Host: hz}).Register(); !errors.Is(err, ErrDevelopmentIdentity) || len(hz.calls) != 0 {
		t.Errorf("zero identity: %v %v", err, hz.calls)
	}
	// Status is read-only and allowed for any identity
	h := &fakeHost{registered: map[string]bool{"sip": true, "sips": true, "tel": true}}
	if New(Config{GOOS: "darwin", Host: h, Identity: ident(platform.MyGoDevAppID)}).Status().Kind != Registered {
		t.Error("status")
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

// new (F9): the registered command strings per OS and identity, exactly (run with -v to print them).
func TestRegisteredCommandStrings(t *testing.T) {
	const exeWin, exeUnix = `C:\Program Files\Dringg Phone\dringg-desktop.exe`, "/opt/Dringg Phone/dringg-desktop"
	for _, c := range []struct {
		name           string
		id             platform.AppIdentity
		wantWin, wantX string
	}{
		{"development (" + platform.MyGoDevAppID + ")", ident(platform.MyGoDevAppID),
			`"C:\Program Files\Dringg Phone\dringg-desktop.exe" --open-link "%1"`, `Exec="/opt/Dringg Phone/dringg-desktop" --open-link %u`},
		{"production", platform.ProductionIdentity(),
			`"C:\Program Files\Dringg Phone\dringg-desktop.exe" --open-link "%1"`, `Exec="/opt/Dringg Phone/dringg-desktop" --open-link %u`},
	} {
		reg := &winreg.Memory{}
		if _, err := New(Config{GOOS: "windows", Identity: c.id, Exe: exeWin, Registry: reg}).Register(); err != nil {
			t.Fatal(err)
		}
		win, _ := reg.ReadString(winreg.ProgIDCommandKey(c.id), "")
		base := t.TempDir()
		h := New(Config{GOOS: "linux", Identity: c.id, Exe: exeUnix, DataHome: filepath.Join(base, "d"), ConfigHome: filepath.Join(base, "c")})
		if _, err := h.Register(); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(base, "d", "applications", c.id.AppID()+".desktop"))
		var exec string
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "Exec=") {
				exec = l
			}
		}
		t.Logf("%s\n  Windows shell\\open\\command (ProgID %s): %s\n  Windows Software\\Classes\\<scheme> (production only): %v\n  Linux: %s", c.name, winreg.ProgID(c.id), win,
			c.id.IsProduction(), exec)
		if win != c.wantWin || exec != c.wantX {
			t.Errorf("%s: %q %q", c.name, win, exec)
		}
	}
}

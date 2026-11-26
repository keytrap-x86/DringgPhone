package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

func ident(id string) platform.AppIdentity { return platform.NewAppIdentity(domain.Some(id)) }

func linuxAutostart(dir string, id platform.AppIdentity) Autostart {
	return New(Config{GOOS: "linux", Identity: id, Exe: "/opt/Dringg Phone/dringg-desktop", ConfigHome: dir})
}

// Rust: autostart.rs::linux_autostart_file_round_trip
// Parity rows: PLAT-069, PLAT-083, PLAT-203.
func TestLinuxAutostartFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a := linuxAutostart(dir, ident("org.dringg.phone.desktop.dev"))
	if a.State() != Disabled {
		t.Fatal("initial")
	}
	if err := a.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if a.State() != Enabled {
		t.Fatal("enabled")
	}
	path := filepath.Join(dir, "autostart/org.dringg.phone.desktop.dev.desktop")
	b, _ := os.ReadFile(path)
	text := string(b)
	if !strings.Contains(text, "Exec=\"/opt/Dringg Phone/dringg-desktop\" --start-in-tray\n") {
		t.Error(text)
	}
	os.WriteFile(path, []byte(text+"Hidden=true\n"), 0o644)
	if a.State() != Disabled {
		t.Error("Hidden=true counts as off")
	}
	if err := a.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("file left")
	}
	foreign := "[Desktop Entry]\nExec=someone-else\n"
	os.WriteFile(path, []byte(foreign), 0o644)
	if err := a.SetEnabled(false); !errors.Is(err, ErrForeignFile) {
		t.Errorf("a foreign file is never removed: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != foreign {
		t.Error("foreign file changed")
	}
}

// new (no Rust test): parity-gaps D7, asymmetry 1: one rule for state, enable and disable; the foreign file is never touched.
func TestLinuxForeignFileIsNeverReadAsOursOverwrittenOrRemoved(t *testing.T) {
	dir := t.TempDir()
	a := linuxAutostart(dir, ident(platform.MyGoDevAppID))
	path := filepath.Join(dir, "autostart", "org.dringg.phone.mygo.dev.desktop")
	os.MkdirAll(filepath.Dir(path), 0o755)
	const foreign = "[Desktop Entry]\nExec=someone-else\n"
	os.WriteFile(path, []byte(foreign), 0o644)
	if a.State() != Disabled {
		t.Error("a foreign file must not read as Enabled")
	}
	if err := a.SetEnabled(true); !errors.Is(err, ErrForeignFile) {
		t.Errorf("enable over a foreign file: %v", err)
	}
	if err := a.SetEnabled(false); !errors.Is(err, ErrForeignFile) {
		t.Errorf("disable of a foreign file: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != foreign {
		t.Error("foreign file changed")
	}
	// the marker of ANOTHER identity is foreign too (the production app's file at the same name cannot exist, but the check is by id)
	os.WriteFile(path, []byte("[Desktop Entry]\nX-Dringg-AppId=org.dringg.phone.desktop\n"), 0o644)
	if err := a.SetEnabled(true); !errors.Is(err, ErrForeignFile) {
		t.Errorf("other identity's marker: %v", err)
	}
}

// new (no Rust test): idempotent enable/disable, our own Hidden=true file is re-enabled, missing config home, bad exe.
// Parity rows: PLAT-073.
func TestLinuxIdempotenceAndErrors(t *testing.T) {
	dir := t.TempDir()
	a := linuxAutostart(dir, ident(platform.MyGoDevAppID))
	for i := 0; i < 3; i++ {
		if err := a.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if err := a.SetEnabled(true); err != nil || a.State() != Enabled {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "autostart"))
	if len(entries) != 1 {
		t.Errorf("%d files", len(entries))
	}
	path := filepath.Join(dir, "autostart", "org.dringg.phone.mygo.dev.desktop")
	b, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(string(b)+"Hidden=true\n"), 0o644) // the desktop's own settings turned our entry off
	if a.State() != Disabled {
		t.Fatal("hidden")
	}
	if err := a.SetEnabled(true); err != nil || a.State() != Enabled {
		t.Errorf("re-enable of our own hidden file: %v", err)
	}
	if err := New(Config{GOOS: "linux", Identity: ident(platform.MyGoDevAppID), Exe: "/x"}).SetEnabled(true); !errors.Is(err, ErrNoConfigHome) {
		t.Error(err)
	}
	if New(Config{GOOS: "linux", Identity: ident(platform.MyGoDevAppID)}).State() != Disabled {
		t.Error("no config home reads Disabled")
	}
	bad := New(Config{GOOS: "linux", Identity: ident(platform.MyGoDevAppID), Exe: "relative\nX=1", ConfigHome: t.TempDir()})
	if bad.SetEnabled(true) == nil {
		t.Error("bad exe accepted")
	}
	// a directory at our path: unreadable as a file -> an error, nothing removed
	d2 := t.TempDir()
	os.MkdirAll(filepath.Join(d2, "autostart", "org.dringg.phone.mygo.dev.desktop"), 0o755)
	if err := linuxAutostart(d2, ident(platform.MyGoDevAppID)).SetEnabled(false); err == nil {
		t.Error("directory at the path")
	}
}

func winAutostart(reg winreg.Registry, id platform.AppIdentity) Autostart {
	return New(Config{GOOS: "windows", Identity: id, Exe: `C:\Program Files\Dringg Phone\dringg-desktop.exe`, Registry: reg})
}

// new (no Rust test): Windows state machine over the in-memory registry. The real registry is compile-checked only.
// Parity rows: PLAT-074, PLAT-075, PLAT-076, PLAT-077, PLAT-083.
func TestWindowsAutostartStateMachine(t *testing.T) {
	reg := &winreg.Memory{}
	a := winAutostart(reg, ident(platform.MyGoDevAppID))
	name := "Dringg Phone (org.dringg.phone.mygo.dev)"
	if a.State() != Disabled {
		t.Fatal("initial")
	}
	if err := a.SetEnabled(false); err != nil { // missing value: success
		t.Fatal(err)
	}
	reg.SetBinary(winreg.StartupApprovedRunKey, name, []byte{3, 0, 0})
	if err := a.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	v, ok := reg.ReadString(winreg.RunKey, name)
	if !ok || v != `"C:\Program Files\Dringg Phone\dringg-desktop.exe" "--start-in-tray"` {
		t.Errorf("%q", v)
	}
	if a.State() != Enabled {
		t.Error("enable must clear the Task Manager flag")
	}
	if _, ok := reg.ReadBinary(winreg.StartupApprovedRunKey, name); ok {
		t.Error("flag left")
	}
	reg.SetBinary(winreg.StartupApprovedRunKey, name, []byte{3})
	if a.State() != DisabledInSystemSettings {
		t.Error("task manager off")
	}
	reg.SetBinary(winreg.StartupApprovedRunKey, name, []byte{2})
	if a.State() != Enabled {
		t.Error("even first byte is on")
	}
	reg.SetBinary(winreg.StartupApprovedRunKey, name, []byte{3})
	if err := a.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if a.State() != Disabled {
		t.Error("disabled")
	}
	if _, ok := reg.ReadBinary(winreg.StartupApprovedRunKey, name); !ok {
		t.Error("disable leaves the StartupApproved value as it is")
	}
	// only the dev value name was ever written
	for _, l := range reg.Log {
		if !strings.HasSuffix(l, `\`+name) {
			t.Errorf("unexpected write %s", l)
		}
	}
	bad := &winreg.Memory{FailWrites: errors.New("denied")}
	if winAutostart(bad, ident(platform.MyGoDevAppID)).SetEnabled(true) == nil {
		t.Error("write error swallowed")
	}
}

// new (no Rust test): the production Run value is never touched by the development identity.
func TestWindowsDevIdentityLeavesProductionValueAlone(t *testing.T) {
	reg := &winreg.Memory{}
	reg.WriteString(winreg.RunKey, "Dringg Phone", `"C:\prod.exe" "--start-in-tray"`)
	reg.WriteString(winreg.RunKey, "Dringg Phone (org.dringg.phone.desktop.dev)", "rust-dev")
	a := winAutostart(reg, ident(platform.MyGoDevAppID))
	if a.State() != Disabled {
		t.Error("dev must not see the production value as its own")
	}
	a.SetEnabled(true)
	a.SetEnabled(false)
	if v, _ := reg.ReadString(winreg.RunKey, "Dringg Phone"); v != `"C:\prod.exe" "--start-in-tray"` {
		t.Error("production value changed")
	}
	if v, _ := reg.ReadString(winreg.RunKey, "Dringg Phone (org.dringg.phone.desktop.dev)"); v != "rust-dev" {
		t.Error("Rust dev value changed")
	}
}

// new (no Rust test): macOS and other systems are Unsupported and never touch anything.
// Parity rows: PLAT-080.
func TestMacOSIsUnsupported(t *testing.T) {
	for _, goos := range []string{"darwin", "freebsd"} {
		a := New(Config{GOOS: goos, Identity: ident(platform.MyGoDevAppID), Exe: "/x", ConfigHome: t.TempDir(), Registry: &winreg.Memory{}})
		if a.State() != Unsupported || !errors.Is(a.SetEnabled(true), ErrUnsupported) {
			t.Error(goos)
		}
	}
	if Unsupported.IsOn() || !Enabled.IsOn() || Disabled.IsOn() || DisabledInSystemSettings.IsOn() {
		t.Error("IsOn")
	}
}

// new (no Rust test): fake and captions.
// Parity rows: PLAT-081, PLAT-082.
func TestFakeAndCaptions(t *testing.T) {
	f := NewFake(Disabled)
	f.SetEnabled(true)
	f.SetEnabled(false)
	if w := f.Writes(); len(w) != 2 || !w[0] || w[1] || f.State() != Disabled {
		t.Error(w)
	}
	en := i18n.NewLocalizer(nil)
	if c, ok := Enabled.Caption(en); !ok || !strings.Contains(c, "tray") {
		t.Error(c)
	}
	if c, ok := DisabledInSystemSettings.Caption(en); !ok || !strings.Contains(c, "Task Manager") {
		t.Error(c)
	}
	if _, ok := Unsupported.Caption(en); ok {
		t.Error("unsupported has no caption")
	}
}

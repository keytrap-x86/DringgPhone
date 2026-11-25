// Package autostart starts the app at login, in the tray (`--start-in-tray`). Port of `autostart.rs`, implemented natively
// on Linux and Windows because MyGo's `SetOpenAtLogin` cannot do what the app needs:
//
//   - it passes its own fixed argument (`--mygo-opened-at-login`), not `--start-in-tray`;
//   - its state is a bool (no "turned off in Task Manager" state);
//   - its Linux entry has no owner marker and its disable removes `<id>.desktop` unconditionally;
//   - its Windows value is named by the identifier, not by the display name.
//
// | OS      | What                                                                                        | Status |
// | Linux   | `$XDG_CONFIG_HOME/autostart/<app id>.desktop` with owner marker                              | unit-tested (temp dirs) |
// | Windows | HKCU `...\Run` value "Dringg Phone[ (id)]" = `"<exe>" "--start-in-tray"`; Task Manager's flag | unit-tested (Memory registry); real registry compile-checked only |
// | macOS   | UNSUPPORTED, like the Rust app (it must not touch the owner's login items). MyGo's `SetOpenAtLogin`
//
//	(SMAppService, needs an app bundle) is available if the product later wants it, not used here.
//
// Written ONLY when the user flips the toggle in Settings; never at startup. State() reads the real state each time.
//
// Both methods read or write files / the registry: call them from a worker goroutine, never the UI thread.
package autostart

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/desktopfile"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// StartInTrayFlag is the argument the autostart entry passes.
const StartInTrayFlag = desktopfile.StartInTrayFlag

// State of the autostart setting.
type State int

const (
	Enabled State = iota + 1
	Disabled
	// DisabledInSystemSettings (Windows): the Run value exists but Task Manager > Startup apps has it turned off.
	DisabledInSystemSettings
	// Unsupported: not offered on this OS (the row is not shown).
	Unsupported
)

// IsOn: whether the switch shows "on".
func (s State) IsOn() bool { return s == Enabled }

// Caption is the explanation under the switch (ok false: no row).
func (s State) Caption(loc i18n.Localizer) (string, bool) {
	switch s {
	case Enabled, Disabled:
		return loc.T(i18n.AutostartCaption), true
	case DisabledInSystemSettings:
		return loc.T(i18n.AutostartDisabledInSystem), true
	}
	return "", false
}

var (
	// ErrUnsupported: no autostart on this OS.
	ErrUnsupported = errors.New("start at login is not supported on this operating system")
	// ErrForeignFile: the autostart file at our name was not written by this app; it is left as it is.
	ErrForeignFile = desktopfile.ErrForeignFile
	// ErrNoConfigHome: no XDG config folder.
	ErrNoConfigHome = desktopfile.ErrNoXDGConfig
)

// Autostart is the real or fake start-at-login switch.
type Autostart interface {
	State() State
	SetEnabled(on bool) error
}

// Config feeds the autostart of one OS.
type Config struct {
	GOOS     string // runtime.GOOS
	Identity platform.AppIdentity
	Exe      string
	// Linux: desktopfile.XDGConfigHome ("" = unavailable).
	ConfigHome string
	// Windows: winreg.NewSystem() (winreg.Memory in tests).
	Registry winreg.Registry
}

// New returns the autostart of cfg.GOOS; macOS and any other OS are Unsupported.
func New(cfg Config) Autostart {
	switch cfg.GOOS {
	case "linux":
		return &linux{cfg: cfg}
	case "windows":
		return &windows{cfg: cfg}
	}
	return unsupported{}
}

type unsupported struct{}

func (unsupported) State() State          { return Unsupported }
func (unsupported) SetEnabled(bool) error { return ErrUnsupported }

// ---- Linux ----

type linux struct{ cfg Config }

func (l *linux) path() (string, error) {
	if l.cfg.ConfigHome == "" {
		return "", ErrNoConfigHome
	}
	return filepath.Join(l.cfg.ConfigHome, "autostart", desktopfile.DesktopFileName(l.cfg.Identity)), nil
}

// State: Enabled when our file exists and is neither `Hidden=true` nor `X-GNOME-Autostart-enabled=false`.
//
// DEVIATION (PLAT-070, asymmetry 1): Rust read a FOREIGN file at our path as Enabled while disabling refused to delete it.
// Here the owner marker counts for the state too: a file without our marker is Disabled (it is not our setting), enabling
// refuses to overwrite it and disabling refuses to remove it. One rule everywhere: a file we did not write is never read as
// ours, replaced or removed.
func (l *linux) State() State {
	p, err := l.path()
	if err != nil {
		return Disabled
	}
	b, err := os.ReadFile(p)
	if err != nil || !desktopfile.Owned(string(b), l.cfg.Identity) || !desktopfile.AutostartActive(string(b)) {
		return Disabled
	}
	return Enabled
}

func (l *linux) SetEnabled(on bool) error {
	p, err := l.path()
	if err != nil {
		return err
	}
	b, rerr := os.ReadFile(p)
	switch {
	case rerr == nil:
		if !desktopfile.Owned(string(b), l.cfg.Identity) {
			return fmt.Errorf("%s: %w", p, ErrForeignFile)
		}
	case !errors.Is(rerr, fs.ErrNotExist):
		return fmt.Errorf("cannot read %s: %w", p, rerr)
	}
	if !on {
		if rerr != nil { // missing: nothing to remove
			return nil
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("cannot remove %s: %w", p, err)
		}
		return nil
	}
	if err := desktopfile.ValidateExe(l.cfg.Exe); err != nil {
		return err
	}
	entry := desktopfile.AutostartEntry(l.cfg.Identity, l.cfg.Exe)
	if rerr == nil && string(b) == entry {
		return nil // idempotent
	}
	return desktopfile.WriteAtomic(p, []byte(entry), 0o644)
}

// ---- Windows ----

type windows struct{ cfg Config }

// State (PLAT-074): Disabled without our Run value; DisabledInSystemSettings when Task Manager turned it off; else Enabled.
// The Run value's data is not compared with the running exe (PLAT-078, kept).
func (w *windows) State() State {
	r := w.cfg.Registry
	if r == nil {
		return Unsupported
	}
	name := winreg.RunValueName(w.cfg.Identity)
	if _, ok := r.ReadString(winreg.RunKey, name); !ok {
		return Disabled
	}
	data, _ := r.ReadBinary(winreg.StartupApprovedRunKey, name)
	if enabled, known := winreg.StartupApproved(data); known && !enabled {
		return DisabledInSystemSettings
	}
	return Enabled
}

// SetEnabled: on writes the Run value, then clears a stale Task Manager "off" flag (PLAT-076); off deletes only the Run
// value (PLAT-077). Deleting a missing value succeeds (PLAT-079).
func (w *windows) SetEnabled(on bool) error {
	r := w.cfg.Registry
	if r == nil {
		return ErrUnsupported
	}
	v := winreg.AutostartValue(w.cfg.Identity, w.cfg.Exe)
	if !on {
		return r.DeleteValue(v.Key, v.Name)
	}
	if w.cfg.Exe == "" {
		return errors.New("executable path is empty")
	}
	if err := r.WriteString(v.Key, v.Name, v.Data); err != nil {
		return fmt.Errorf("cannot write %s: %w", v.Key, err)
	}
	return r.DeleteValue(winreg.StartupApprovedRunKey, v.Name)
}

// ---- Fake ----

// Fake is an in-memory Autostart for tests and previews.
type Fake struct {
	mu     sync.Mutex
	state  State
	writes []bool
}

func NewFake(s State) *Fake { return &Fake{state: s} }

func (f *Fake) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *Fake) SetEnabled(on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, on)
	f.state = Disabled
	if on {
		f.state = Enabled
	}
	return nil
}

// Writes is every SetEnabled argument, in order.
func (f *Fake) Writes() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.writes...)
}

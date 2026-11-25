package desktopfile

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"dringgphone/desktop/internal/core/platform"
)

// ErrForeignFile: a file at one of our names does not carry our owner marker. It is never overwritten or removed.
var ErrForeignFile = errors.New("the file belongs to another application")

// Handler is the Linux launcher / call-link handler of one identity: `<DataHome>/applications/<id>.desktop`, the icon
// below `<DataHome>/icons/hicolor`, and the defaults in `<ConfigHome>/mimeapps.list`. DataHome and ConfigHome come from
// XDGDataHome / XDGConfigHome; an empty one makes the operations that need it fail (Rust `None`).
type Handler struct {
	Identity   platform.AppIdentity
	Exe        string
	DataHome   string
	ConfigHome string
}

// DesktopPath is `<data home>/applications/<id>.desktop`.
func (h Handler) DesktopPath() (string, error) {
	if h.DataHome == "" {
		return "", ErrNoXDGData
	}
	return filepath.Join(h.DataHome, "applications", DesktopFileName(h.Identity)), nil
}

// MimeappsPath is `<config home>/mimeapps.list`.
func (h Handler) MimeappsPath() (string, error) {
	if h.ConfigHome == "" {
		return "", ErrNoXDGConfig
	}
	return filepath.Join(h.ConfigHome, "mimeapps.list"), nil
}

// readOwned reads path: (text, true, nil) for our file, (_, false, nil) when missing, ErrForeignFile for a file without
// our marker, another error when it cannot be read.
func (h Handler) readOwned(path string) (string, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("cannot read %s: %w", path, err)
	}
	if !Owned(string(b), h.Identity) {
		return "", false, fmt.Errorf("%s: %w", path, ErrForeignFile)
	}
	return string(b), true, nil
}

// Installed reports whether our desktop file exists (PLAT-055: a regular file; the owner marker is not required for the
// status, as in Rust).
func (h Handler) Installed() bool {
	p, err := h.DesktopPath()
	if err != nil {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// mimeappsText reads mimeapps.list: "" when it does not exist.
func (h Handler) mimeappsText() (string, string, error) {
	p, err := h.MimeappsPath()
	if err != nil {
		return "", "", err
	}
	// A dotfile manager often makes mimeapps.list a symlink: write through it, never replace it.
	target := p
	if r, err := filepath.EvalSymlinks(p); err == nil {
		target = r
	}
	b, err := os.ReadFile(target)
	if errors.Is(err, fs.ErrNotExist) {
		return target, "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("cannot read %s: %w", p, err)
	}
	return target, string(b), nil
}

// Default is the first desktop id mimeapps.list lists for mime ("" when none or unreadable).
func (h Handler) Default(mime string) string {
	_, text, err := h.mimeappsText()
	if err != nil {
		return ""
	}
	v, _ := MimeappsDefault(text, mime)
	return v
}

// Register writes the launcher entry and makes it the default of the three schemes in mimeapps.list; other lines are kept.
//
// DEVIATION (PLAT-049, asymmetry 2): Rust overwrote `<id>.desktop` without checking the owner marker, while Install
// refused a foreign file. Register applies the SAME owner check as Install: a file without our marker is never
// overwritten (ErrForeignFile). Also, an unreadable mimeapps.list is an error (Rust treated it as empty and would have
// replaced the user's list by ours).
func (h Handler) Register() error {
	if err := ValidateExe(h.Exe); err != nil {
		return err
	}
	desktop, err := h.DesktopPath()
	if err != nil {
		return err
	}
	if _, err := h.MimeappsPath(); err != nil {
		return err
	}
	if _, _, err := h.readOwned(desktop); err != nil {
		return err
	}
	if err := WriteAtomic(desktop, []byte(HandlerEntry(h.Identity, h.Exe)), 0o644); err != nil {
		return err
	}
	target, old, err := h.mimeappsText()
	if err != nil {
		return err
	}
	nu := MimeappsWithDefaults(old, SchemeMimes(), DesktopFileName(h.Identity))
	if nu == old {
		return nil
	}
	return WriteAtomic(target, []byte(nu), 0o644)
}

// Unregister (NEW, no Rust equivalent) removes our desktop file and our entries from the defaults of the three schemes;
// defaults of other applications, other files and our icon are left alone. A desktop file without our marker is
// not removed (ErrForeignFile) and the defaults are then not touched either. Missing files are not an error.
func (h Handler) Unregister() error {
	desktop, err := h.DesktopPath()
	if err != nil {
		return err
	}
	if _, err := h.MimeappsPath(); err != nil {
		return err
	}
	_, owned, err := h.readOwned(desktop)
	if err != nil {
		return err
	}
	if owned {
		if err := os.Remove(desktop); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("cannot remove %s: %w", desktop, err)
		}
	}
	target, old, err := h.mimeappsText()
	if err != nil {
		return err
	}
	if old == "" {
		return nil
	}
	nu := MimeappsWithoutDefaults(old, SchemeMimes(), DesktopFileName(h.Identity))
	if nu == old {
		return nil
	}
	return WriteAtomic(target, []byte(nu), 0o644)
}

// Install is `linux_desktop::install`: the launcher and the icon of an unpackaged build, for the window's app id. Called
// only when OS integration is enabled. icon are the PNG bytes of the 256x256 icon (nil: no icon is written; Rust embedded
// them from `assets/icons/app-icon-256.png`, which this package cannot embed). Files belonging to another application
// are never overwritten (ErrForeignFile). The mimeapps defaults are never touched (PLAT-209). The icon theme root's
// modification time is refreshed only when the icon bytes changed (PLAT-208).
func (h Handler) Install(icon []byte) error {
	if err := ValidateExe(h.Exe); err != nil {
		return err
	}
	desktop, err := h.DesktopPath()
	if err != nil {
		return err
	}
	existing, owned, err := h.readOwned(desktop)
	if err != nil {
		return err
	}
	if icon != nil {
		theme := filepath.Join(h.DataHome, "icons", "hicolor")
		iconPath := filepath.Join(theme, "256x256", "apps", h.Identity.AppID()+".png")
		if cur, err := os.ReadFile(iconPath); err != nil || !bytes.Equal(cur, icon) {
			if err := WriteAtomic(iconPath, icon, 0o644); err != nil {
				return err
			}
			// Icon Theme Specification: caches observe the theme root, not each nested icon directory.
			now := time.Now()
			if err := os.Chtimes(theme, now, now); err != nil {
				return fmt.Errorf("cannot refresh %s: %w", theme, err)
			}
		}
	}
	entry := HandlerEntry(h.Identity, h.Exe)
	if !owned || existing != entry {
		return WriteAtomic(desktop, []byte(entry), 0o644)
	}
	return nil
}

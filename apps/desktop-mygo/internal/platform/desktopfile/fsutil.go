// Package desktopfile holds everything the Linux integrations write or read in the freedesktop folders: the launcher /
// call-link handler entry (`$XDG_DATA_HOME/applications/<id>.desktop`), the autostart entry, the `[Default
// Applications]` section of `mimeapps.list`, the icon, and the XDG folder rules and atomic file write they share.
// Port of `fsutil.rs`, `desktop_entry.rs` and `linux_desktop.rs`, plus the new owner-checked removal.
//
// Everything is plain Go over absolute paths given by the caller (no build tags): the Linux logic is therefore unit-tested
// on every host with temp directories. This package never reads the real environment: the wiring passes
// os.LookupEnv to XDGConfigHome / XDGDataHome.
//
// OWNER MARKER: every file this app writes carries `X-Dringg-AppId=<app id>` (OwnerKey). A file without our marker is
// never overwritten and never removed.
package desktopfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ErrNoXDGConfig / ErrNoXDGData: neither an absolute $XDG_*_HOME nor an absolute $HOME is available.
var (
	ErrNoXDGConfig = errors.New("no XDG config folder: neither XDG_CONFIG_HOME nor HOME is an absolute path")
	ErrNoXDGData   = errors.New("no XDG data folder: neither XDG_DATA_HOME nor HOME is an absolute path")
)

// envPath is Rust `env_path`: the value when set, non-empty AND absolute.
//
// NOTE (report): this is STRICTER than internal/core/store/dirs.go (the Rust UI crate's dirs.rs), which accepts relative
// values. The Rust files written here (autostart, launcher, mimeapps) use fsutil.rs, so this port rejects relative values
// as well.
func envPath(lookup func(string) (string, bool), name string) (string, bool) {
	if lookup == nil {
		return "", false
	}
	v, ok := lookup(name)
	if !ok || v == "" || !filepath.IsAbs(v) {
		return "", false
	}
	return v, true
}

// XDGConfigHome is `$XDG_CONFIG_HOME`, else `$HOME/.config` (relative values are ignored; PLAT-201).
func XDGConfigHome(lookup func(string) (string, bool)) (string, bool) {
	if v, ok := envPath(lookup, "XDG_CONFIG_HOME"); ok {
		return v, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return filepath.Join(h, ".config"), true
	}
	return "", false
}

// XDGDataHome is `$XDG_DATA_HOME`, else `$HOME/.local/share` (PLAT-202).
func XDGDataHome(lookup func(string) (string, bool)) (string, bool) {
	if v, ok := envPath(lookup, "XDG_DATA_HOME"); ok {
		return v, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return filepath.Join(h, ".local", "share"), true
	}
	return "", false
}

// WriteAtomic writes data to a temporary file next to path, then renames it over path (creating the folder). The
// temporary file is created with mode and synced (the Rust version set the mode afterwards and did not sync: PLAT-204,
// PLAT-205, deliberate small hardening). A failed rename removes the temporary file.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == path {
		return errors.New("no parent folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	tmp := filepath.Join(dir, "."+filepath.Base(path)+".tmp-"+strconv.Itoa(os.Getpid()))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", tmp, err)
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Chmod(mode)
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot write %s: %w", tmp, werr)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	return nil
}

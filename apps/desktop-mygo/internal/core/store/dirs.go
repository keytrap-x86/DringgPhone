package store

import (
	"os"
	"runtime"
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// Per-user base folders. Port of the Rust `dringg-app-ui/src/platform/dirs.rs` plus the folder arithmetic of
// `main.rs` (identity folder, preferences path, database path).
//
// | OS      | data base (database)                          | config base (preferences) |
// |---------|-----------------------------------------------|---------------------------|
// | macOS   | $HOME/Library/Application Support/DringgDesktop | same                    |
// | Linux   | $XDG_DATA_HOME, else $HOME/.local/share       | $XDG_CONFIG_HOME, else $HOME/.config |
// | Windows | %LOCALAPPDATA%                                | %APPDATA%                 |
//
// DRINGG_DATA_DIR replaces both on every OS. Every other OS name than "darwin" and "windows" follows the Linux row
// (Rust `cfg!(target_os = "macos")`, `cfg!(windows)`, else Linux rules). An environment value is used when it is set and
// NON-EMPTY; it is NOT required to be absolute (the Rust dirs.rs behaviour; see the notes on `fsutil.rs`, which is
// stricter).
//
// All rule functions are pure: they take the OS name (runtime.GOOS spelling) and an environment lookup function. Only
// the wrappers without those parameters (DataBaseDir, ConfigBaseDir, ResolveLocationsFromEnvironment) read the real
// process environment, and only the future app wiring calls them.

// DataDirEnv is the environment variable that overrides both base folders.
const DataDirEnv = "DRINGG_DATA_DIR"

// MacOSBase is the folder below $HOME used on macOS: namespaced ("DringgDesktop") so the desktop app never opens the
// native Swift app's folders in `~/Library/Application Support`.
const MacOSBase = "Library/Application Support/DringgDesktop"

// LookupEnv has the signature of os.LookupEnv.
type LookupEnv func(key string) (value string, ok bool)

// envPath is Rust `env_path`: the value when set and non-empty.
func envPath(lookup LookupEnv, name string) (string, bool) {
	if lookup == nil {
		return "", false
	}
	v, ok := lookup(name)
	if !ok || v == "" {
		return "", false
	}
	return v, true
}

// joinPath is Rust `Path::join` for the unix-style relative parts used here (no cleaning; one separator).
func joinPath(base, rel string, sep string) string {
	if strings.HasSuffix(base, sep) {
		return base + rel
	}
	return base + sep + rel
}

// DataBaseDirFor is Rust `data_base_dir` for the OS named goos ("darwin", "windows", anything else = Linux rules).
// ok is false when no base can be determined.
func DataBaseDirFor(goos string, lookup LookupEnv) (dir string, ok bool) {
	if p, ok := envPath(lookup, DataDirEnv); ok {
		return p, true
	}
	switch goos {
	case "darwin":
		if h, ok := envPath(lookup, "HOME"); ok {
			return joinPath(h, MacOSBase, "/"), true
		}
		return "", false
	case "windows":
		return envPath(lookup, "LOCALAPPDATA")
	}
	if p, ok := envPath(lookup, "XDG_DATA_HOME"); ok {
		return p, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return joinPath(h, ".local/share", "/"), true
	}
	return "", false
}

// ConfigBaseDirFor is Rust `config_base_dir` for the OS named goos.
func ConfigBaseDirFor(goos string, lookup LookupEnv) (dir string, ok bool) {
	if p, ok := envPath(lookup, DataDirEnv); ok {
		return p, true
	}
	switch goos {
	case "darwin":
		if h, ok := envPath(lookup, "HOME"); ok {
			return joinPath(h, MacOSBase, "/"), true
		}
		return "", false
	case "windows":
		return envPath(lookup, "APPDATA")
	}
	if p, ok := envPath(lookup, "XDG_CONFIG_HOME"); ok {
		return p, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return joinPath(h, ".config", "/"), true
	}
	return "", false
}

// DataBaseDir reads the REAL environment of this process and OS. Only the app wiring calls it.
func DataBaseDir() (string, bool) { return DataBaseDirFor(runtime.GOOS, os.LookupEnv) }

// ConfigBaseDir reads the REAL environment of this process and OS. Only the app wiring calls it.
func ConfigBaseDir() (string, bool) { return ConfigBaseDirFor(runtime.GOOS, os.LookupEnv) }

// Locations is everything `main.rs` derives from the identity and the base folders. A field group is absent when its
// base is absent (Rust: no data base = no database and no contacts file, the single-instance endpoint falls back to the
// OS temp folder; no config base = in-memory preferences).
type Locations struct {
	// HasData: a data base exists.
	HasData bool
	// DataBase is the data base folder (database, contacts.csv). Valid when HasData.
	DataBase string
	// DataDirectory is `<DataBase>/<identity folder>`. Valid when HasData.
	DataDirectory string
	// DatabasePath is `<DataDirectory>/dringg.sqlite`. Valid when HasData.
	DatabasePath string
	// HasConfig: a config base exists.
	HasConfig bool
	// ConfigBase is the config base folder. Valid when HasConfig.
	ConfigBase string
	// ConfigDirectory is `<ConfigBase>/<identity folder>`: the folder handed to OpenFilePreferences.
	ConfigDirectory string
	// PreferencesPath is `<ConfigDirectory>/preferences.txt`. Valid when HasConfig.
	PreferencesPath string
}

// ResolveLocations applies the identity to the base folders of the OS goos (main.rs lines 95-175:
// `identity.data_directory(&config_base)` for the preferences, `identity.database_path(data_base)` for the database).
// The production identity uses the folder `DringgPhoneDesktop`; every other id `DringgPhoneDesktop.<suffix>`, so two
// identities never share a folder.
func ResolveLocations(id platform.AppIdentity, goos string, lookup LookupEnv) Locations {
	var l Locations
	if base, ok := DataBaseDirFor(goos, lookup); ok {
		l.HasData = true
		l.DataBase = base
		l.DataDirectory = id.DataDirectory(base)
		l.DatabasePath = id.DatabasePath(base)
	}
	if base, ok := ConfigBaseDirFor(goos, lookup); ok {
		l.HasConfig = true
		l.ConfigBase = base
		l.ConfigDirectory = id.DataDirectory(base)
		l.PreferencesPath = joinFile(l.ConfigDirectory, PreferencesFileName)
	}
	return l
}

// ResolveLocationsFromEnvironment is ResolveLocations over the REAL environment. Only the app wiring calls it.
func ResolveLocationsFromEnvironment(id platform.AppIdentity) Locations {
	return ResolveLocations(id, runtime.GOOS, os.LookupEnv)
}

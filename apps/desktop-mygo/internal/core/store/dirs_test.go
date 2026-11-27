package store

import (
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// fakeEnv is a pure environment: tests never read the real one.
func fakeEnv(kv map[string]string) LookupEnv {
	return func(k string) (string, bool) { v, ok := kv[k]; return v, ok }
}

// Rust: dirs.rs::macos_base_never_is_the_swift_apps_folder
func TestMacosBaseNeverIsTheSwiftAppsFolder(t *testing.T) {
	env := fakeEnv(map[string]string{"HOME": "/Users/test"}) // no DRINGG_DATA_DIR (Rust returns early when it is set)
	base, ok := DataBaseDirFor("darwin", env)
	if !ok {
		t.Fatal("no base")
	}
	db := platform.ProductionIdentity().DatabasePath(base)
	if !strings.Contains(filepath.ToSlash(db), "/DringgDesktop/DringgPhoneDesktop/") {
		t.Fatalf("db = %s", db)
	}
}

type baseCase struct {
	name          string
	goos          string
	env           map[string]string
	data, config  string
	dataOK, cfgOK bool
}

// UI-020: injected environments cover every OS base rule without reading the host.
func TestBaseDirectoryRulesPerOS(t *testing.T) {
	const mac = "/Users/u/Library/Application Support/DringgDesktop"
	for _, c := range []baseCase{
		{"macOS", "darwin", map[string]string{"HOME": "/Users/u"}, mac, mac, true, true},
		{"macOS ignores XDG and Windows variables", "darwin", map[string]string{"HOME": "/Users/u", "XDG_DATA_HOME": "/x/d", "XDG_CONFIG_HOME": "/x/c", "APPDATA": `C:\a`, "LOCALAPPDATA": `C:\l`}, mac, mac, true, true},
		{"macOS HOME with trailing slash", "darwin", map[string]string{"HOME": "/Users/u/"}, mac, mac, true, true},
		{"macOS without HOME", "darwin", map[string]string{}, "", "", false, false},
		{"macOS empty HOME", "darwin", map[string]string{"HOME": ""}, "", "", false, false},
		{"Linux no XDG", "linux", map[string]string{"HOME": "/home/u"}, "/home/u/.local/share", "/home/u/.config", true, true},
		{"Linux with XDG", "linux", map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "/xdg/data", "XDG_CONFIG_HOME": "/xdg/config"}, "/xdg/data", "/xdg/config", true, true},
		{"Linux only XDG_DATA_HOME", "linux", map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "/xdg/data"}, "/xdg/data", "/home/u/.config", true, true},
		{"Linux empty XDG falls back to HOME", "linux", map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "", "XDG_CONFIG_HOME": ""}, "/home/u/.local/share", "/home/u/.config", true, true},
		{"Linux XDG without HOME", "linux", map[string]string{"XDG_DATA_HOME": "/xdg/data", "XDG_CONFIG_HOME": "/xdg/config"}, "/xdg/data", "/xdg/config", true, true},
		{"Linux nothing", "linux", map[string]string{}, "", "", false, false},
		{"Linux relative XDG is accepted as is", "linux", map[string]string{"HOME": "/home/u", "XDG_DATA_HOME": "rel/data", "XDG_CONFIG_HOME": "./rel/config"}, "rel/data", "./rel/config", true, true},
		{"other unix (freebsd) follows the Linux rules", "freebsd", map[string]string{"HOME": "/home/u"}, "/home/u/.local/share", "/home/u/.config", true, true},
		{"Windows", "windows", map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`, "APPDATA": `C:\Users\u\AppData\Roaming`}, `C:\Users\u\AppData\Local`, `C:\Users\u\AppData\Roaming`, true, true},
		{"Windows ignores HOME and XDG", "windows", map[string]string{"HOME": `C:\h`, "XDG_DATA_HOME": `C:\x`, "XDG_CONFIG_HOME": `C:\y`}, "", "", false, false},
		{"Windows only APPDATA", "windows", map[string]string{"APPDATA": `C:\r`}, "", `C:\r`, false, true},
		{"Windows empty LOCALAPPDATA", "windows", map[string]string{"LOCALAPPDATA": "", "APPDATA": `C:\r`}, "", `C:\r`, false, true},
		{"Windows relative value accepted", "windows", map[string]string{"LOCALAPPDATA": `rel`, "APPDATA": `rel2`}, "rel", "rel2", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, dok := DataBaseDirFor(c.goos, fakeEnv(c.env))
			cfg, cok := ConfigBaseDirFor(c.goos, fakeEnv(c.env))
			if dok != c.dataOK || d != c.data {
				t.Errorf("data = %q,%v want %q,%v", d, dok, c.data, c.dataOK)
			}
			if cok != c.cfgOK || cfg != c.config {
				t.Errorf("config = %q,%v want %q,%v", cfg, cok, c.config, c.cfgOK)
			}
		})
	}
}

// UI-019: the explicit override moves both bases, including when OS bases are absent.
func TestDataDirEnvOverridesBothOnEveryOS(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows", "freebsd"} {
		env := fakeEnv(map[string]string{
			"DRINGG_DATA_DIR": "/tmp/disposable", "HOME": "/home/u", "XDG_DATA_HOME": "/x", "XDG_CONFIG_HOME": "/y",
			"LOCALAPPDATA": `C:\l`, "APPDATA": `C:\a`,
		})
		if d, ok := DataBaseDirFor(goos, env); !ok || d != "/tmp/disposable" {
			t.Errorf("%s data = %q", goos, d)
		}
		if d, ok := ConfigBaseDirFor(goos, env); !ok || d != "/tmp/disposable" {
			t.Errorf("%s config = %q", goos, d)
		}
		// works even when nothing else is known
		if d, ok := DataBaseDirFor(goos, fakeEnv(map[string]string{"DRINGG_DATA_DIR": "rel"})); !ok || d != "rel" {
			t.Errorf("%s alone = %q", goos, d)
		}
		// an empty override is ignored
		if d, _ := DataBaseDirFor(goos, fakeEnv(map[string]string{"DRINGG_DATA_DIR": "", "HOME": "/home/u", "LOCALAPPDATA": "L"})); d == "" {
			t.Errorf("%s: empty override not ignored", goos)
		}
	}
	if DataDirEnv != "DRINGG_DATA_DIR" {
		t.Fatal("env name")
	}
}

// new (no Rust test)
func TestNilLookupFindsNothing(t *testing.T) {
	if _, ok := DataBaseDirFor("linux", nil); ok {
		t.Fatal("nil lookup")
	}
}

// new (no Rust test)
func TestIdentityFoldersAndFilePaths(t *testing.T) {
	prod := platform.ProductionIdentity()
	dev := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	env := map[string]string{"HOME": "/home/u"}
	lp := ResolveLocations(prod, "linux", fakeEnv(env))
	ld := ResolveLocations(dev, "linux", fakeEnv(env))
	j := filepath.FromSlash
	if lp.DataDirectory != j("/home/u/.local/share/DringgPhoneDesktop") ||
		lp.DatabasePath != j("/home/u/.local/share/DringgPhoneDesktop/dringg.sqlite") ||
		lp.ConfigDirectory != j("/home/u/.config/DringgPhoneDesktop") ||
		lp.PreferencesPath != j("/home/u/.config/DringgPhoneDesktop/preferences.txt") {
		t.Fatalf("prod: %+v", lp)
	}
	if ld.DataDirectory != j("/home/u/.local/share/DringgPhoneDesktop.dev") ||
		ld.DatabasePath != j("/home/u/.local/share/DringgPhoneDesktop.dev/dringg.sqlite") ||
		ld.PreferencesPath != j("/home/u/.config/DringgPhoneDesktop.dev/preferences.txt") {
		t.Fatalf("dev: %+v", ld)
	}
	if !lp.HasData || !lp.HasConfig || lp.DataBase != "/home/u/.local/share" || lp.ConfigBase != "/home/u/.config" {
		t.Fatalf("flags: %+v", lp)
	}
	// Windows: separators of the HOST are used by platform.AppIdentity; compare through filepath.Join.
	lw := ResolveLocations(prod, "windows", fakeEnv(map[string]string{"LOCALAPPDATA": `C:\L`, "APPDATA": `C:\R`}))
	if lw.DatabasePath != filepath.Join(`C:\L`, "DringgPhoneDesktop", "dringg.sqlite") ||
		lw.PreferencesPath != filepath.Join(`C:\R`, "DringgPhoneDesktop", "preferences.txt") {
		t.Fatalf("windows: %+v", lw)
	}
	// Each half is absent on its own.
	if l := ResolveLocations(prod, "windows", fakeEnv(map[string]string{"APPDATA": `C:\R`})); l.HasData || !l.HasConfig {
		t.Fatalf("halves: %+v", l)
	}
	if l := ResolveLocations(prod, "linux", fakeEnv(nil)); l.HasData || l.HasConfig {
		t.Fatalf("none: %+v", l)
	}
}

// new (no Rust test)
func TestDevAndProductionNeverShareAFolder(t *testing.T) {
	prod := platform.ProductionIdentity()
	others := []platform.AppIdentity{
		platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev")),
		platform.NewAppIdentity(domain.None[string]()),
		platform.NewAppIdentity(domain.Some("")),
		platform.NewAppIdentity(domain.Some("org.dringg.phone")),
		platform.NewAppIdentity(domain.Some("  ")),
	}
	envs := map[string]map[string]string{
		"darwin":  {"HOME": "/Users/u"},
		"linux":   {"HOME": "/home/u", "XDG_DATA_HOME": "/xd", "XDG_CONFIG_HOME": "/xc"},
		"windows": {"LOCALAPPDATA": `C:\L`, "APPDATA": `C:\R`},
	}
	envs["override"] = map[string]string{"DRINGG_DATA_DIR": "/one/disposable/folder"}
	for name, kv := range envs {
		goos := name
		if name == "override" {
			goos = "linux"
		}
		p := ResolveLocations(prod, goos, fakeEnv(kv))
		for _, o := range others {
			l := ResolveLocations(o, goos, fakeEnv(kv))
			if l.DataDirectory == p.DataDirectory || l.DatabasePath == p.DatabasePath ||
				l.ConfigDirectory == p.ConfigDirectory || l.PreferencesPath == p.PreferencesPath {
				t.Errorf("%s: %q shares a path with production: %+v vs %+v", name, o.AppID(), l, p)
			}
			if strings.HasPrefix(l.DataDirectory+string(filepath.Separator), p.DataDirectory+string(filepath.Separator)) {
				t.Errorf("%s: %q lives inside the production folder", name, o.AppID())
			}
		}
	}
	// The macOS Swift app's own folder name is never produced.
	l := ResolveLocations(platform.NewAppIdentity(domain.Some("org.dringg.phone")), "darwin", fakeEnv(envs["darwin"]))
	if filepath.Base(l.DataDirectory) == "DringgPhone" || filepath.Base(filepath.Dir(l.DataDirectory)) != "DringgDesktop" {
		t.Fatalf("swift folder: %s", l.DataDirectory)
	}
	if prod.DataFolderName() != "DringgPhoneDesktop" || others[0].DataFolderName() != "DringgPhoneDesktop.dev" {
		t.Fatal("folder names")
	}
}

// new (no Rust test)
func TestDataDirOverrideKeepsTheIdentityFolder(t *testing.T) {
	env := fakeEnv(map[string]string{"DRINGG_DATA_DIR": "/one"})
	prod := ResolveLocations(platform.ProductionIdentity(), "windows", env)
	dev := ResolveLocations(platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev")), "windows", env)
	if prod.DataDirectory != filepath.FromSlash("/one/DringgPhoneDesktop") || prod.ConfigDirectory != prod.DataDirectory {
		t.Fatalf("%+v", prod)
	}
	if dev.PreferencesPath != filepath.FromSlash("/one/DringgPhoneDesktop.dev/preferences.txt") || dev.PreferencesPath == prod.PreferencesPath {
		t.Fatalf("%+v", dev)
	}
}

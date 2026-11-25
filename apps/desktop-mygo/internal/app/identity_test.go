package app

import (
	"path/filepath"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestResolveIdentity(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		release bool
		want    string
		prod    bool
	}{
		{"development default is the MyGo id, never the Rust one", nil, false, platform.MyGoDevAppID, false},
		{"release default is production", nil, true, platform.ProductionAppID, true},
		{"an override wins in a development build", map[string]string{AppIDEnv: "org.example.x"}, false, "org.example.x", false},
		{"an override wins in a release build", map[string]string{AppIDEnv: "org.example.x"}, true, "org.example.x", false},
		{"an empty override is the unbundled id, never production", map[string]string{AppIDEnv: ""}, true, platform.UnbundledAppID, false},
		{"the Rust dev id is only reachable by an explicit override", map[string]string{AppIDEnv: platform.DevAppID}, false, platform.DevAppID, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			id := ResolveIdentity(envOf(c.env), c.release)
			if id.AppID() != c.want || id.IsProduction() != c.prod {
				t.Errorf("got %q production=%v, want %q %v", id.AppID(), id.IsProduction(), c.want, c.prod)
			}
		})
	}
	if id := ResolveIdentity(envOf(nil), false); id.AppID() == platform.DevAppID || id.IsProduction() {
		t.Error("the default development identity is the Rust dev id or production")
	}
}

func TestPinnedStorageAgreesWithTheLocations(t *testing.T) {
	base := t.TempDir()
	env := envOf(map[string]string{DataDirEnv: base})
	id := testID
	p, err := PinnedStorage("darwin", BaseDirs{Home: "/h", Config: "/h/c", Cache: "/h/k"}, id, env)
	if err != nil {
		t.Fatal(err)
	}
	loc := Locations(id, "darwin", env)
	if p.UserData != loc.ConfigDirectory || p.UserData != loc.DataDirectory {
		t.Errorf("MyGo user data %s, locations %s / %s: they must be one folder under DRINGG_DATA_DIR", p.UserData, loc.ConfigDirectory, loc.DataDirectory)
	}
	for _, d := range []string{p.UserData, p.Cache, p.Logs} {
		if !strings.HasPrefix(d, base+string(filepath.Separator)) || !strings.Contains(d, id.DataFolderName()) {
			t.Errorf("%s is not below %s in the identity folder", d, base)
		}
	}
	if db := id.DatabasePath(loc.DataBase); filepath.Dir(db) != p.UserData {
		t.Errorf("the database folder %s is not the user-data folder %s", filepath.Dir(db), p.UserData)
	}
}

// Without DRINGG_DATA_DIR the two sides use the same identity folder NAME everywhere; the folders themselves are equal on
// Windows and Linux and differ by the namespaced parent on macOS (store.MacOSBase), which the test states.
func TestPinnedStorageWithoutOverrideSharesTheIdentityFolder(t *testing.T) {
	id := testID
	for _, goos := range []string{"darwin", "windows", "linux"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			bases := BaseDirs{Home: home, Config: filepath.Join(home, "cfg"), Cache: filepath.Join(home, "cache")}
			env := envOf(map[string]string{"HOME": home, "XDG_CONFIG_HOME": bases.Config, "APPDATA": bases.Config, "LOCALAPPDATA": filepath.Join(home, "local")})
			p, err := PinnedStorage(goos, bases, id, env)
			if err != nil {
				t.Fatal(err)
			}
			loc := Locations(id, goos, env)
			if filepath.Base(p.UserData) != filepath.Base(loc.ConfigDirectory) || filepath.Base(p.UserData) != id.DataFolderName() {
				t.Errorf("folder names differ: %s vs %s", p.UserData, loc.ConfigDirectory)
			}
			switch goos {
			case "darwin":
				if p.UserData == loc.ConfigDirectory {
					t.Error("macOS: the Rust data base is namespaced; the folders were expected to differ (documented)")
				}
			default:
				if p.UserData != loc.ConfigDirectory {
					t.Errorf("%s: MyGo user data %s != config directory %s", goos, p.UserData, loc.ConfigDirectory)
				}
			}
		})
	}
}

func TestPinnedStorageRefusesProductionAndRelativeBases(t *testing.T) {
	for _, appID := range []string{platform.ProductionAppID, NativeMacAppID, platform.DevAppID, platform.UnbundledAppID} {
		id := platform.NewAppIdentity(domain.Some(appID))
		if _, err := PinnedStorage("linux", BaseDirs{Home: "/h", Config: "/h/c", Cache: "/h/k"}, id, envOf(map[string]string{DataDirEnv: "/data"})); err == nil {
			t.Errorf("%s accepted with an override", appID)
		}
	}
	if _, err := PinnedStorage("linux", BaseDirs{}, testID, envOf(map[string]string{DataDirEnv: "relative"})); err == nil {
		t.Error("a relative override was accepted unnormalised")
	}
	// NormalizeEnv makes it absolute, so both sides see the same folder.
	n := NormalizeEnv(envOf(map[string]string{DataDirEnv: "relative"}))
	if v, _ := n(DataDirEnv); !filepath.IsAbs(v) {
		t.Errorf("not normalised: %s", v)
	}
}

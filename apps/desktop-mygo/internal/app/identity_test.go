package app

import (
	"os"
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
		{"release default is the isolated MyGo release", nil, true, platform.MyGoReleaseAppID, false},
		{"an override wins in a development build", map[string]string{AppIDEnv: "org.example.x"}, false, "org.example.x", false},
		{"an override wins in a release build", map[string]string{AppIDEnv: "org.example.x"}, true, "org.example.x", false},
		{"an empty override is the unbundled id, never production", map[string]string{AppIDEnv: ""}, true, platform.UnbundledAppID, false},
		{"the Rust dev id is only reachable by an explicit override", map[string]string{AppIDEnv: platform.DevAppID}, false, platform.DevAppID, false},
		{"development refuses the MyGo release id", map[string]string{AppIDEnv: platform.MyGoReleaseAppID}, false, platform.UnbundledAppID, false},
		{"release permits its explicit id", map[string]string{AppIDEnv: platform.MyGoReleaseAppID}, true, platform.MyGoReleaseAppID, false},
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

func TestDevelopmentOverrideCannotSelectMyGoReleaseStorage(t *testing.T) {
	base := t.TempDir()
	bases := BaseDirs{Home: base, Config: filepath.Join(base, "config"), Cache: filepath.Join(base, "cache")}
	for _, raw := range []string{platform.MyGoReleaseAppID, "ORG.DRINGG.PHONE.MYGO", " Org.Dringg.Phone.MyGo "} {
		env := envOf(map[string]string{AppIDEnv: raw})
		identity := ResolveIdentity(env, false)
		if identity != (platform.AppIdentity{}) {
			t.Errorf("development accepted release override %q", raw)
		}
		if _, err := PinnedStorage("windows", bases, identity, env); err == nil {
			t.Errorf("development accepted release storage for override %q", raw)
		}
	}
}

func TestMyGoReleaseStorageDoesNotReachOtherBuilds(t *testing.T) {
	id := ResolveIdentity(envOf(nil), true)
	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			base := t.TempDir()
			bases := BaseDirs{Home: base, Config: filepath.Join(base, "config"), Cache: filepath.Join(base, "cache")}
			paths, err := PinnedStorage(goos, bases, id, envOf(nil))
			if err != nil {
				t.Fatal(err)
			}
			development, err := PinnedStorage(goos, bases, platform.MyGoDevIdentity(), envOf(nil))
			if err != nil {
				t.Fatal(err)
			}
			if paths == development {
				t.Fatal("release shares development storage")
			}
			for _, path := range []string{paths.UserData, paths.Cache, paths.Logs} {
				if !strings.Contains(path, "DringgPhoneDesktop."+platform.MyGoReleaseAppID) ||
					strings.Contains(path, platform.MyGoDevAppID) {
					t.Errorf("release storage is not isolated: %s", path)
				}
			}
			for _, legacy := range []string{platform.ProductionAppID, NativeMacAppID, platform.DevAppID, platform.UnbundledAppID} {
				if _, err := PinnedStorage(goos, bases, platform.NewAppIdentity(domain.Some(legacy)), envOf(nil)); err == nil {
					t.Errorf("release storage guard accepted legacy identity %s", legacy)
				}
			}
		})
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

// Identity and storage guard: ids AND folder names are compared case-folded against every refused folder.
func TestRefusedIdentitiesAndMessages(t *testing.T) {
	rows := []struct {
		appID, want string
	}{
		{platform.ProductionAppID, "owner decision that is still pending"},
		{"ORG.DRINGG.PHONE.DESKTOP", "owner decision that is still pending"},
		{NativeMacAppID, "native macOS app"},
		{"Org.Dringg.Phone", "native macOS app"},
		{platform.DevAppID, "under the production id"},
		{"ORG.DRINGG.PHONE.DESKTOP.DEV", "under the production id"},
		{platform.UnbundledAppID, "under the production id"},
		{"dev", "Rust desktop development build"},
		{"DEV", "Rust desktop development build"},
		{"Dev", "Rust desktop development build"},
		{"unbundled", "bare (unbundled) run"},
		{"UNBUNDLED", "bare (unbundled) run"},
	}
	for _, r := range rows {
		err := refuseIdentity(platform.NewAppIdentity(domain.Some(r.appID)))
		if err == nil || !strings.Contains(err.Error(), r.want) {
			t.Errorf("id %q: err %v, want mention of %q", r.appID, err, r.want)
		}
	}
	// DRINGG_APP_ID reaches the same guard through ResolveIdentity + PinnedStorage
	for _, v := range []string{"dev", "DEV", "unbundled", "", platform.ProductionAppID} {
		env := envOf(map[string]string{AppIDEnv: v, DataDirEnv: "/x"})
		if _, err := PinnedStorage("linux", BaseDirs{Home: "/h", Config: "/h/c", Cache: "/h/k"}, ResolveIdentity(env, false), env); err == nil {
			t.Errorf("DRINGG_APP_ID=%q accepted", v)
		}
	}
	// ours and unrelated ids pass
	for _, ok := range []string{platform.MyGoDevAppID, "org.dringg.phone.mygo.test", "mygo-dev2"} {
		if err := refuseIdentity(platform.NewAppIdentity(domain.Some(ok))); err != nil {
			t.Errorf("id %q refused: %v", ok, err)
		}
	}
}

func TestDataDirInsideAnotherBuildsFolderIsRefused(t *testing.T) {
	b := BaseDirs{Home: "/Users/u", Config: "/Users/u/Library/Application Support", Cache: "/Users/u/Library/Caches"}
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.test"))
	rows := []struct {
		dir string
		ok  bool
	}{
		{"/Users/u/Library/Application Support/DringgDesktop/DringgPhoneDesktop", false},
		{"/Users/u/Library/Application Support/DringgDesktop/DringgPhoneDesktop/sub", false},
		{"/Users/u/Library/Application Support/DringgDesktop", false},
		{"/Users/u/Library/Application Support/DringgDesktop/DringgPhoneDesktop.dev", false},
		{"/Users/u/Library/Application Support/DringgPhone", false},
		{"/Users/u/Library/Application Support/dringgphone/data", false},
		{"/Users/u/Library/Application Support/DringgPhoneDesktop", false},
		{"/Users/u/Library/Application Support/DRINGGPHONEDESKTOP.dev/x", false},
		{"/Users/u/Library/Caches/DringgPhone", false},
		{"/Users/u/Library/Logs/DringgPhone/x", false},
		{"/anywhere/DringgPhoneDesktop.foreign", false},
		{"/anywhere/DringgPhoneDesktop.foreign/deeper", false},
		{"/anywhere/DringgPhoneDesktop", false},
		// allowed: a disposable folder, also under a repository that is itself called DringgPhone
		{"/tmp/dringg-test", true},
		{"/Users/u/DEV/DringgPhone/apps/desktop-mygo/.local/test-tmp/T001", true},
		{"/Users/u/Library/Application Support/Other", true},
		{"/Users/u/Library/Application Support/DringgPhoneX", true},
		{"/anywhere/" + id.DataFolderName(), true},
	}
	for _, r := range rows {
		_, err := PinnedStorage("darwin", b, id, envOf(map[string]string{DataDirEnv: r.dir}))
		if (err == nil) != r.ok {
			t.Errorf("DRINGG_DATA_DIR=%s: err=%v, want ok=%v", r.dir, err, r.ok)
		}
	}
	// a symbolic link into a refused folder is followed
	root := t.TempDir()
	refused := filepath.Join(root, "Library", "Application Support", "DringgPhone")
	if err := os.MkdirAll(refused, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "innocent")
	if err := os.Symlink(refused, link); err != nil {
		t.Skip("no symlinks: ", err)
	}
	bb := BaseDirs{Home: root, Config: filepath.Join(root, "Library", "Application Support"), Cache: filepath.Join(root, "Library", "Caches")}
	if _, err := PinnedStorage("darwin", bb, id, envOf(map[string]string{DataDirEnv: link})); err == nil {
		t.Error("a link into the native app's folder was accepted")
	}
}

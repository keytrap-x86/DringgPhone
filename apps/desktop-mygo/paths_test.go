package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// The folder names are those of identity DataFolderName for the dev id.
const devFolder = "DringgPhoneDesktop.org.dringg.phone.mygo.dev"

func abs(parts ...string) string {
	return filepath.Join(append([]string{string(filepath.Separator)}, parts...)...)
}

// inside reports whether path is dir or sits under it (case-insensitive: macOS
// and Windows file systems are).
func inside(dir, path string) bool {
	rel, err := filepath.Rel(strings.ToLower(dir), strings.ToLower(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func TestStorageForEveryOS(t *testing.T) {
	cases := []struct {
		goos string
		b    baseDirs
		want storagePaths
	}{
		{"darwin",
			baseDirs{Home: abs("Users", "u"), Config: abs("Users", "u", "Library", "Application Support"), Cache: abs("Users", "u", "Library", "Caches")},
			storagePaths{
				UserData: abs("Users", "u", "Library", "Application Support", devFolder),
				Cache:    abs("Users", "u", "Library", "Caches", devFolder),
				Logs:     abs("Users", "u", "Library", "Logs", devFolder)}},
		{"windows",
			baseDirs{Home: abs("Users", "u"), Config: abs("Users", "u", "AppData", "Roaming"), Cache: abs("Users", "u", "AppData", "Local")},
			storagePaths{
				UserData: abs("Users", "u", "AppData", "Roaming", devFolder),
				Cache:    abs("Users", "u", "AppData", "Local", devFolder),
				Logs:     abs("Users", "u", "AppData", "Roaming", devFolder, "logs")}},
		{"linux",
			baseDirs{Home: abs("home", "u"), Config: abs("home", "u", ".config"), Cache: abs("home", "u", ".cache")},
			storagePaths{
				UserData: abs("home", "u", ".config", devFolder),
				Cache:    abs("home", "u", ".cache", devFolder),
				Logs:     abs("home", "u", ".config", devFolder, "logs")}},
	}
	for _, c := range cases {
		t.Run(c.goos, func(t *testing.T) {
			got, err := storageFor(c.goos, c.b, devIdentity())
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
			// Never the production folders, never inside them, never one of the production ids.
			for _, base := range []string{c.b.Config, c.b.Cache, filepath.Join(c.b.Home, "Library", "Logs")} {
				for _, prod := range productionFolders {
					dir := filepath.Join(base, prod)
					for _, p := range []string{got.UserData, got.Cache, got.Logs} {
						if inside(dir, p) {
							t.Errorf("%s is the production folder %s or inside it", p, dir)
						}
					}
				}
			}
			for _, p := range []string{got.UserData, got.Cache, got.Logs} {
				for _, part := range strings.Split(filepath.ToSlash(p), "/") {
					if part == "DringgPhone" || part == "DringgPhoneDesktop" || part == nativeMacAppID || part == platform.ProductionAppID {
						t.Errorf("%s has the production element %q", p, part)
					}
				}
			}
		})
	}
}

// Identities that would reach the data of another build are refused.
func TestStorageForRefusesProductionIdentities(t *testing.T) {
	b := baseDirs{Home: abs("h"), Config: abs("h", "c"), Cache: abs("h", "k")}
	for _, id := range []string{platform.ProductionAppID, nativeMacAppID, "org.dringg.phone.desktop.dev", platform.UnbundledAppID, "org.dringg.phone.desktop.mygo"} {
		if _, err := storageFor("darwin", b, platform.NewAppIdentity(domain.Some(id))); err == nil {
			t.Errorf("identity %q accepted", id)
		}
	}
	if _, err := storageFor("linux", b, platform.NewAppIdentity(domain.None[string]())); err == nil {
		t.Error("the unbundled identity accepted")
	}
	if _, err := storageFor("linux", baseDirs{Home: abs("h"), Config: "relative", Cache: abs("k")}, devIdentity()); err == nil {
		t.Error("a relative base accepted")
	}
}

// The dev id, the identifier of the packaged app and the key prefix agree, and
// none is a production id: MyGo's defaults (bundle id, defaults domain, Keychain
// service of Secrets) follow mygo.json's identifier.
func TestDevIdentityMatchesPackaging(t *testing.T) {
	data, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ Identifier string }
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Identifier != devAppID {
		t.Errorf("mygo.json identifier %q, want %q", cfg.Identifier, devAppID)
	}
	if devAppID == nativeMacAppID || devAppID == platform.ProductionAppID || strings.HasPrefix(devAppID, platform.ProductionAppID+".") {
		t.Errorf("devAppID %q is a production id", devAppID)
	}
	if got, want := devIdentity().PrefKey("appearance"), devAppID+".pref.appearance"; got != want {
		t.Errorf("pref key %q, want %q", got, want)
	}
	if got := devIdentity().DataFolderName(); got != devFolder {
		t.Errorf("folder %q, want %q", got, devFolder)
	}
}

func TestProductionIdentityMatchesPackaging(t *testing.T) {
	data, err := os.ReadFile("mygo.release.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Identifier, Name, Version string
		MacOS                     struct {
			MinimumSystemVersion string
			InfoPlist            struct {
				Name    string `json:"CFBundleName"`
				Display string `json:"CFBundleDisplayName"`
			}
		}
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Identifier != platform.MyGoProductionAppID || cfg.Name != "DringgPhone" || cfg.Version != "0.1.0" || cfg.MacOS.MinimumSystemVersion != "14.0" || cfg.MacOS.InfoPlist.Name != "Dringg Phone" || cfg.MacOS.InfoPlist.Display != "Dringg Phone" {
		t.Fatalf("incorrect production profile: %+v", cfg)
	}
	for _, override := range []string{platform.MyGoDevAppID, platform.ProductionAppID, nativeMacAppID, ""} {
		lookup := func(key string) (string, bool) { return override, key == app.AppIDEnv }
		if id := app.ResolveIdentity(lookup, true); id.AppID() != cfg.Identifier || !id.IsProduction() {
			t.Fatalf("profile/runtime mismatch with override %q: %s", override, id.AppID())
		}
	}
	if platform.ReleaseBuild {
		t.Setenv(app.AppIDEnv, platform.MyGoDevAppID)
		if id := processIdentity(); id.AppID() != cfg.Identifier {
			t.Fatalf("release process is %s, bundle is %s", id.AppID(), cfg.Identifier)
		}
	}
}

func TestReleaseIdentityMatchesPackagingAndKeepsDevelopmentSeparate(t *testing.T) {
	var profile struct {
		Identifier string
		Version    string
		Windows    struct{ DisplayName string }
	}
	data, err := os.ReadFile("mygo.release.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &profile); err != nil {
		t.Fatal(err)
	}
	if profile.Identifier != platform.MyGoReleaseAppID || profile.Windows.DisplayName != "Dringg Phone" {
		t.Errorf("unexpected release profile: %+v", profile)
	}
	var development struct{ Identifier, Version string }
	data, err = os.ReadFile("mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &development); err != nil {
		t.Fatal(err)
	}
	if development.Identifier != devAppID || development.Identifier == profile.Identifier {
		t.Fatal("release profile changed or shares the development identity")
	}
	if profile.Version == "" || profile.Version != development.Version {
		t.Fatal("release and development metadata disagree on version")
	}
	if got := app.ResolveIdentity(func(string) (string, bool) { return "", false }, true).AppID(); got != profile.Identifier {
		t.Errorf("runtime release identity %q differs from packaging %q", got, profile.Identifier)
	}
}

// configureStorage gives MyGo the three folders and makes the user-data one (and only that).
func TestConfigureStorageSetsThePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LocalAppData", filepath.Join(home, "AppData", "Local"))
	t.Setenv("USERPROFILE", home)
	// The default identity follows the build, regardless of the caller's shell.
	for _, k := range []string{"DRINGG_APP_ID", "DRINGG_DATA_DIR"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	if err := configureStorage(); err != nil {
		t.Fatal(err)
	}
	wantFolder := devFolder
	if platform.ReleaseBuild {
		wantFolder = platform.MyGoProductionIdentity().DataFolderName()
	}
	for _, name := range []mygo.PathName{mygo.PathUserData, mygo.PathCache, mygo.PathLogs} {
		p, err := mygo.App.Path(name)
		if err != nil {
			t.Fatal(err)
		}
		if !inside(home, p) || !strings.Contains(p, wantFolder) {
			t.Errorf("%s = %s: not in the build's identity folder under the test home", name, p)
		}
		_, err = os.Stat(p)
		if want := name == mygo.PathUserData; (err == nil) != want {
			t.Errorf("%s exists = %v, want %v: only the user-data folder is made (MyGo does not make an overridden one)", p, err == nil, want)
		}
	}
}

// The guard: no Go file of the module may use a window StateKey or SetLocale (both
// persist under PathUserData) unless main.go calls configureStorage before it
// opens a window or runs the app.
func TestPersistenceNeedsConfiguredStorage(t *testing.T) {
	fset := token.NewFileSet()
	var users []string
	_ = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch n := d.Name(); {
			case path != "." && (strings.HasPrefix(n, ".") || n == "testdata" || n == "build" || n == "node_modules"):
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && (id.Name == persistA || id.Name == persistB) {
				users = append(users, path+":"+fset.Position(id.Pos()).String()+" "+id.Name)
			}
			return true
		})
		return nil
	})
	main, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	setup, firstUse := token.NoPos, token.NoPos
	ast.Inspect(main, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fn := call.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "configureStorage" && !setup.IsValid() {
				setup = call.Pos()
			}
		case *ast.SelectorExpr:
			switch fn.Sel.Name {
			case "Run", "WhenReady", "NewWindow", "SetLocale", "Start":
				if !firstUse.IsValid() || call.Pos() < firstUse {
					firstUse = call.Pos()
				}
			}
		}
		return true
	})
	if !setup.IsValid() {
		if len(users) > 0 {
			t.Errorf("main.go does not call configureStorage, but these persist under MyGo's user-data folder:\n%s", strings.Join(users, "\n"))
		}
		t.Error("main.go must call configureStorage")
		return
	}
	if firstUse.IsValid() && setup > firstUse {
		t.Errorf("main.go calls configureStorage after %s: it must come first", fset.Position(firstUse))
	}
}

// The identifiers the guard looks for, spelled so that this file does not contain
// them as identifiers itself.
const (
	persistA = "State" + "Key"
	persistB = "Set" + "Locale"
)

// With DRINGG_DATA_DIR the folders MyGo is told to use are the very folders of the application's data (one source of
// truth: internal/app). Relocating the base retains the build's default identity; release remains pinned to production.
func TestConfigureStorageFollowsTheDataDirOverride(t *testing.T) {
	data := t.TempDir()
	t.Setenv("DRINGG_APP_ID", "")
	os.Unsetenv("DRINGG_APP_ID")
	t.Setenv("DRINGG_DATA_DIR", data)
	wantIdentity := platform.MyGoDevIdentity()
	if platform.ReleaseBuild {
		wantIdentity = platform.MyGoProductionIdentity()
	}
	if got := processIdentity(); got != wantIdentity {
		t.Fatalf("identity %q, want %q", got.AppID(), wantIdentity.AppID())
	}
	if err := configureStorage(); err != nil {
		t.Fatal(err)
	}
	p, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		t.Fatal(err)
	}
	if want := wantIdentity.DataDirectory(data); p != want {
		t.Errorf("user data %s, want %s", p, want)
	}
}

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// devAppID is the identity of this development build. It must differ from the id
// of the native macOS app (org.dringg.phone), from the production id of the Rust
// desktop app (platform.ProductionAppID) and from every id derived from it, and
// it must equal "identifier" in mygo.json (a test pins that).
const devAppID = "org.dringg.phone.mygo.dev"

// nativeMacAppID is the id of the existing native macOS app.
const nativeMacAppID = "org.dringg.phone"

// Production folder names: the Swift app uses "DringgPhone" (which is also the
// name in mygo.json, so MyGo's DEFAULT user-data folder would be exactly that),
// the Rust desktop app "DringgPhoneDesktop". Nothing this build writes may be
// either of them or inside either of them.
var productionFolders = []string{"DringgPhone", "DringgPhoneDesktop"}

func devIdentity() platform.AppIdentity { return platform.NewAppIdentity(domain.Some(devAppID)) }

// baseDirs are the OS folders the data folders hang under: the user's home, the
// config base (os.UserConfigDir) and the cache base (os.UserCacheDir).
type baseDirs struct{ Home, Config, Cache string }

// storagePaths are the three folders MyGo is told to use.
type storagePaths struct{ UserData, Cache, Logs string }

// storageFor computes the user-data, cache and log folders of the app with the
// given identity, for an operating system (runtime.GOOS values) and its base
// folders. It is pure: it touches no file. The folder of an identity is
// platform.AppIdentity.DataFolderName ("DringgPhoneDesktop.<id>" for a
// non-production id), so the data of a development build sits next to, never in,
// the production folder, and a later store (preferences, contacts, database)
// can use the same folder.
//
//	darwin:  <Application Support>/F   <Caches>/F            <Home>/Library/Logs/F
//	windows: <AppData>/F               <LocalAppData cache>/F  <AppData>/F/logs
//	linux:   <XDG config>/F            <XDG cache>/F         <XDG config>/F/logs
//
// where F is the identity's folder. It fails for an identity that would reach
// production data (the production id, the native app's id, any id under the
// production id such as org.dringg.phone.desktop.dev or the unbundled one) and
// for a result that is not strictly under a "DringgPhoneDesktop.<suffix>" folder
// of its base.
func storageFor(goos string, b baseDirs, id platform.AppIdentity) (storagePaths, error) {
	appID := id.AppID()
	switch {
	case id.IsProduction(), appID == nativeMacAppID, appID == platform.ProductionAppID,
		strings.HasPrefix(appID, platform.ProductionAppID+"."), appID == "":
		return storagePaths{}, fmt.Errorf("storage: the identity %q would use the data of another build of DringgPhone", appID)
	}
	for name, dir := range map[string]string{"config": b.Config, "cache": b.Cache} {
		if !filepath.IsAbs(dir) {
			return storagePaths{}, fmt.Errorf("storage: the %s folder %q is not an absolute path", name, dir)
		}
	}
	p := storagePaths{UserData: id.DataDirectory(b.Config), Cache: id.DataDirectory(b.Cache)}
	logBase := b.Config
	switch goos {
	case "darwin":
		if !filepath.IsAbs(b.Home) {
			return storagePaths{}, fmt.Errorf("storage: the home folder %q is not an absolute path", b.Home)
		}
		logBase = filepath.Join(b.Home, "Library", "Logs")
		p.Logs = id.DataDirectory(logBase)
	default:
		p.Logs = filepath.Join(p.UserData, "logs")
	}
	for _, c := range []struct{ base, path string }{{b.Config, p.UserData}, {b.Cache, p.Cache}, {logBase, p.Logs}} {
		if err := checkNotProduction(c.base, c.path); err != nil {
			return storagePaths{}, err
		}
	}
	return p, nil
}

// checkNotProduction requires path to sit under base, in a first folder named
// "DringgPhoneDesktop.<something>" that is none of the production folders.
func checkNotProduction(base, path string) error {
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("storage: %q is not inside %q", path, base)
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	for _, prod := range productionFolders {
		if strings.EqualFold(first, prod) {
			return fmt.Errorf("storage: %q is inside the production folder %q", path, prod)
		}
	}
	if !strings.HasPrefix(strings.ToLower(first), strings.ToLower(productionFolders[1])+".") {
		return fmt.Errorf("storage: %q is not in a DringgPhoneDesktop.<suffix> folder", path)
	}
	return nil
}

// configureStorage tells MyGo where the development build keeps its data, cache
// and logs. It MUST run before mygo.App.Run and before anything that persists
// (a window StateKey, App.SetLocale): MyGo's default user-data folder is
// <UserConfigDir>/<App.Name()> and App.Name() is "DringgPhone" from mygo.json,
// which on macOS is the production folder of the native app
// (~/Library/Application Support/DringgPhone). A test fails when main.go does
// not call it first.
func configureStorage() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	p, err := storageFor(runtime.GOOS, baseDirs{Home: home, Config: config, Cache: cache}, devIdentity())
	if err != nil {
		return err
	}
	if p.UserData == "" || p.Cache == "" || p.Logs == "" {
		return errors.New("storage: empty folder")
	}
	// MyGo creates a DEFAULT folder when it is asked for it, but not an overridden one,
	// and the window-state writer does not create it either (a missing folder would make
	// a future StateKey silently not persist). So the user-data folder is made here, for
	// this user only; the cache and log folders are made by whoever writes there.
	if err := os.MkdirAll(p.UserData, 0o700); err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	mygo.App.SetPath(mygo.PathUserData, p.UserData)
	mygo.App.SetPath(mygo.PathCache, p.Cache)
	mygo.App.SetPath(mygo.PathLogs, p.Logs)
	return nil
}

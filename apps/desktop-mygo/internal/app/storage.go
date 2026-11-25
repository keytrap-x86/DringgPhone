package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// NativeMacAppID is the id of the existing native macOS app.
const NativeMacAppID = "org.dringg.phone"

// ProductionFolders are the folder names of the production apps: the Swift app uses "DringgPhone" (which is also the
// name in mygo.json, so MyGo's DEFAULT user-data folder would be exactly that), the Rust desktop app
// "DringgPhoneDesktop". Nothing this build writes may be either of them or inside either of them.
var ProductionFolders = []string{"DringgPhone", "DringgPhoneDesktop"}

// BaseDirs are the OS folders the data folders hang under: the user's home, the config base (os.UserConfigDir) and the
// cache base (os.UserCacheDir).
type BaseDirs struct{ Home, Config, Cache string }

// StoragePaths are the three folders MyGo is told to use (PathUserData, PathCache, PathLogs).
type StoragePaths struct{ UserData, Cache, Logs string }

// StorageFor computes the user-data, cache and log folders of the app with the given identity, for an operating system
// (runtime.GOOS values) and its base folders. It is pure: it touches no file. The folder of an identity is
// platform.AppIdentity.DataFolderName ("DringgPhoneDesktop.<id>" for a non-production id), so the data of a development
// build sits next to, never in, the production folder.
//
//	darwin:  <Application Support>/F   <Caches>/F            <Home>/Library/Logs/F
//	windows: <AppData>/F               <LocalAppData cache>/F  <AppData>/F/logs
//	linux:   <XDG config>/F            <XDG cache>/F         <XDG config>/F/logs
//
// where F is the identity's folder. It fails for an identity that would reach production data (the production id, the
// native app's id, any id under the production id such as org.dringg.phone.desktop.dev or the unbundled one) and for a
// result that is not strictly under a "DringgPhoneDesktop.<suffix>" folder of its base.
func StorageFor(goos string, b BaseDirs, id platform.AppIdentity) (StoragePaths, error) {
	if err := refuseIdentity(id); err != nil {
		return StoragePaths{}, err
	}
	for name, dir := range map[string]string{"config": b.Config, "cache": b.Cache} {
		if !filepath.IsAbs(dir) {
			return StoragePaths{}, fmt.Errorf("storage: the %s folder %q is not an absolute path", name, dir)
		}
	}
	p := StoragePaths{UserData: id.DataDirectory(b.Config), Cache: id.DataDirectory(b.Cache)}
	logBase := b.Config
	switch goos {
	case "darwin":
		if !filepath.IsAbs(b.Home) {
			return StoragePaths{}, fmt.Errorf("storage: the home folder %q is not an absolute path", b.Home)
		}
		logBase = filepath.Join(b.Home, "Library", "Logs")
		p.Logs = id.DataDirectory(logBase)
	default:
		p.Logs = filepath.Join(p.UserData, "logs")
	}
	for _, c := range []struct{ base, path string }{{b.Config, p.UserData}, {b.Cache, p.Cache}, {logBase, p.Logs}} {
		if err := checkNotProduction(c.base, c.path); err != nil {
			return StoragePaths{}, err
		}
	}
	return p, nil
}

// refuseIdentity rejects the identities that would reach the data of another build.
func refuseIdentity(id platform.AppIdentity) error {
	appID := id.AppID()
	switch {
	case id.IsProduction(), appID == NativeMacAppID, appID == platform.ProductionAppID,
		strings.HasPrefix(appID, platform.ProductionAppID+"."), appID == "":
		return fmt.Errorf("storage: the identity %q would use the data of another build of DringgPhone", appID)
	}
	return nil
}

// checkNotProduction requires path to sit under base, in a first folder named "DringgPhoneDesktop.<something>" that is
// none of the production folders.
func checkNotProduction(base, path string) error {
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("storage: %q is not inside %q", path, base)
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	for _, prod := range ProductionFolders {
		if strings.EqualFold(first, prod) {
			return fmt.Errorf("storage: %q is inside the production folder %q", path, prod)
		}
	}
	if !strings.HasPrefix(strings.ToLower(first), strings.ToLower(ProductionFolders[1])+".") {
		return fmt.Errorf("storage: %q is not in a DringgPhoneDesktop.<suffix> folder", path)
	}
	return nil
}

// PinnedStorage is the ONE place that decides where MyGo's own folders (window state, the locale file, logs, caches)
// go, from the same identity and the same environment lookup as Locations:
//
//   - DRINGG_DATA_DIR set (non-empty): the app's data AND MyGo's folders all live below it, in the identity's folder:
//     UserData == Locations.ConfigDirectory == Locations.DataDirectory, Cache and Logs are its "cache" and "logs"
//     subfolders. Tests and the autopilot keep everything in one disposable folder.
//   - otherwise StorageFor over the OS folders. Then MyGo's UserData folder and the app's data folders carry the SAME
//     identity folder name (id.DataFolderName) but cannot be the same folder on macOS: the app's data base is the
//     namespaced `~/Library/Application Support/DringgDesktop` (store.MacOSBase, the Rust rule, kept so the data of
//     the Rust app stays readable) while MyGo's own folder is `~/Library/Application Support/<folder>`. On Windows and
//     Linux the config bases are the same folders as os.UserConfigDir gives, so UserData == Locations.ConfigDirectory.
//
// A relative DRINGG_DATA_DIR is made absolute (against the working directory) by NormalizeEnv before either side
// reads it.
func PinnedStorage(goos string, b BaseDirs, id platform.AppIdentity, env LookupEnv) (StoragePaths, error) {
	if v, ok := env(DataDirEnv); ok && v != "" {
		if err := refuseIdentity(id); err != nil {
			return StoragePaths{}, err
		}
		if !filepath.IsAbs(v) {
			return StoragePaths{}, fmt.Errorf("storage: %s %q is not an absolute path (use NormalizeEnv)", DataDirEnv, v)
		}
		data := id.DataDirectory(v)
		p := StoragePaths{UserData: data, Cache: filepath.Join(data, "cache"), Logs: filepath.Join(data, "logs")}
		for _, d := range []string{p.UserData, p.Cache, p.Logs} {
			if err := checkNotProduction(v, d); err != nil {
				return StoragePaths{}, err
			}
		}
		return p, nil
	}
	return StorageFor(goos, b, id)
}

// NormalizeEnv returns a lookup whose DRINGG_DATA_DIR, when relative, is made absolute against the working directory,
// so that Locations and PinnedStorage agree on it.
func NormalizeEnv(env LookupEnv) LookupEnv {
	return func(key string) (string, bool) {
		v, ok := env(key)
		if ok && key == DataDirEnv && v != "" && !filepath.IsAbs(v) {
			if abs, err := filepath.Abs(v); err == nil {
				return abs, true
			}
		}
		return v, ok
	}
}

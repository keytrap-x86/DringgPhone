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

// refusedFolderNames are the data folders of the other builds, compared case-folded (Windows and the default macOS file
// system do not tell "DringgPhoneDesktop.DEV" from "DringgPhoneDesktop.dev"): the production desktop app, the Rust
// development build, the unbundled (bare executable) run, and the native macOS app.
var refusedFolderNames = []struct{ name, owner string }{
	{"DringgPhoneDesktop", "the production desktop app"},
	{"DringgPhoneDesktop.dev", "the Rust desktop development build"},
	{"DringgPhoneDesktop.unbundled", "a bare (unbundled) run of the Rust desktop app"},
	{"DringgPhone", "the native macOS app"},
}

// refuseIdentity rejects the identities that would reach the data of another build. The ids are compared case-folded AND the
// resulting folder name is compared (DRINGG_APP_ID=dev gives the folder of the Rust development build, "unbundled" that of
// a bare run), so no spelling gets round the guard. The messages name what exactly is refused.
func refuseIdentity(id platform.AppIdentity) error {
	appID := id.AppID()
	lid := strings.ToLower(appID)
	prod := strings.ToLower(platform.ProductionAppID)
	switch {
	case lid == prod:
		// DECISION PENDING (owner): whether the MyGo app may ever use the production data of the Rust desktop app. Until
		// then even a release build refuses the production identity.
		return fmt.Errorf("storage: the production identity %q is refused by this build: whether the MyGo app may use the production data of the desktop app is an owner decision that is still pending (use a development identity: DRINGG_APP_ID)", appID)
	case lid == strings.ToLower(NativeMacAppID):
		return fmt.Errorf("storage: the identity %q is the id of the native macOS app; its data is never used by this build", appID)
	case strings.HasPrefix(lid, prod+"."):
		return fmt.Errorf("storage: the identity %q is under the production id: its folder or credentials would be those of the production desktop app, the Rust development build or a bare run", appID)
	}
	folder := id.DataFolderName()
	for _, r := range refusedFolderNames {
		if strings.EqualFold(folder, r.name) {
			return fmt.Errorf("storage: the identity %q maps to the folder %q, which belongs to %s: refused", appID, folder, r.owner)
		}
	}
	return nil
}

// refusedRoots are the absolute folders of the other builds under the OS bases: nothing this build writes may be one of them
// or inside one.
func refusedRoots(b BaseDirs) []string {
	var bases []string
	for _, p := range []string{b.Config, b.Cache} {
		if p != "" {
			bases = append(bases, p)
		}
	}
	if b.Home != "" {
		for _, rel := range []string{"Library/Application Support", "Library/Caches", "Library/Logs", ".config", ".cache", ".local/share"} {
			bases = append(bases, filepath.Join(b.Home, filepath.FromSlash(rel)))
		}
		// the namespaced base of the Rust desktop app on macOS (store.MacOSBase) is its own folder as a whole
		bases = append(bases, filepath.Join(b.Home, "Library", "Application Support", "DringgDesktop"))
	}
	var out []string
	for _, base := range bases {
		for _, r := range refusedFolderNames {
			out = append(out, filepath.Join(base, r.name))
		}
	}
	if b.Home != "" {
		out = append(out, filepath.Join(b.Home, "Library", "Application Support", "DringgDesktop"))
	}
	return out
}

// within reports whether path is root or inside it, case-folded.
func within(root, path string) bool {
	rel, err := filepath.Rel(strings.ToLower(filepath.Clean(root)), strings.ToLower(filepath.Clean(path)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// checkDataDir refuses a DRINGG_DATA_DIR that is, or lies inside, a folder of another build: the absolute folders of the
// other builds under the OS bases, and any path component named DringgPhoneDesktop or DringgPhoneDesktop.<x> that is not
// this identity's own folder. (A repository folder that happens to be named DringgPhone is fine: only the folders under
// the OS bases are the native app's.) Symbolic links are resolved when the folder exists.
func checkDataDir(dir string, b BaseDirs, id platform.AppIdentity) error {
	candidates := []string{dir}
	if r, err := filepath.EvalSymlinks(dir); err == nil && r != dir {
		candidates = append(candidates, r)
	}
	own := id.DataFolderName()
	for _, p := range candidates {
		for _, root := range refusedRoots(b) {
			if within(root, p) {
				return fmt.Errorf("storage: %s %q is, or is inside, %q, a data folder of another build: refused", DataDirEnv, dir, root)
			}
		}
		for _, comp := range strings.Split(filepath.ToSlash(filepath.Clean(p)), "/") {
			lc := strings.ToLower(comp)
			if (lc == "dringgphonedesktop" || strings.HasPrefix(lc, "dringgphonedesktop.")) && !strings.EqualFold(comp, own) {
				return fmt.Errorf("storage: %s %q lies in a folder named %q, which is (or looks like) the data folder of another build: refused", DataDirEnv, dir, comp)
			}
		}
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
		if err := checkDataDir(v, b, id); err != nil {
			return StoragePaths{}, err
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

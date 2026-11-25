package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/egoist/mygo"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/platform"
)

// The logic of where this build keeps its data lives in internal/app (storage.go: StorageFor, PinnedStorage; identity.go:
// ResolveIdentity), so that the folders MyGo is told to use, the app's data folders (store.Locations) and the single
// instance endpoint all derive from the SAME identity and the SAME environment lookup. This file keeps the names the
// guard tests of this package use, and the one MyGo-facing call, configureStorage.

// devAppID is the identity of this development build. It must equal "identifier" in mygo.json (a test pins that).
const devAppID = platform.MyGoDevAppID

// nativeMacAppID is the id of the existing native macOS app.
const nativeMacAppID = app.NativeMacAppID

// productionFolders are the folder names nothing this build writes may be or be inside.
var productionFolders = app.ProductionFolders

type (
	baseDirs     = app.BaseDirs
	storagePaths = app.StoragePaths
)

func storageFor(goos string, b baseDirs, id platform.AppIdentity) (storagePaths, error) {
	return app.StorageFor(goos, b, id)
}

// devIdentity is the MyGo development identity (the default of a non-release build without DRINGG_APP_ID).
func devIdentity() platform.AppIdentity { return platform.MyGoDevIdentity() }

// processIdentity is the identity this process runs as (DRINGG_APP_ID, else development, else production in a release
// build): the same value the application core gets.
func processIdentity() platform.AppIdentity {
	return app.ResolveIdentity(app.NormalizeEnv(os.LookupEnv), platform.ReleaseBuild)
}

// configureStorage tells MyGo where this build keeps its data, cache and logs. It MUST run before mygo.App.Run and before
// anything that persists (a window state key, a locale setting): MyGo's default user-data folder is
// <UserConfigDir>/<App.Name()> and App.Name() is "DringgPhone" from mygo.json, which on macOS is the production folder of
// the native app (~/Library/Application Support/DringgPhone). A test fails when main.go does not call it first.
//
// The folders come from app.PinnedStorage: below DRINGG_DATA_DIR when that is set (then they are the very folders of
// store.Locations), else the OS config, cache and log folders, in the identity's own folder.
func configureStorage() error {
	env := app.NormalizeEnv(os.LookupEnv)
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
	p, err := app.PinnedStorage(runtime.GOOS, baseDirs{Home: home, Config: config, Cache: cache}, app.ResolveIdentity(env, platform.ReleaseBuild), env)
	if err != nil {
		return err
	}
	if p.UserData == "" || p.Cache == "" || p.Logs == "" {
		return errors.New("storage: empty folder")
	}
	// MyGo creates a DEFAULT folder when it is asked for it, but not an overridden one, and the window-state writer does
	// not create it either (a missing folder would make a window state silently not persist). So the user-data folder is
	// made here, for this user only; the cache and log folders are made by whoever writes there.
	if err := os.MkdirAll(p.UserData, 0o700); err != nil {
		return fmt.Errorf("storage: %w", err)
	}
	mygo.App.SetPath(mygo.PathUserData, p.UserData)
	mygo.App.SetPath(mygo.PathCache, p.Cache)
	mygo.App.SetPath(mygo.PathLogs, p.Logs)
	return nil
}

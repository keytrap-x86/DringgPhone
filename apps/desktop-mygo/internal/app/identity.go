package app

import (
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
)

// ResolveIdentity decides which identity the process runs as (Rust `app/identity.rs`, adapted to this app):
//
//   - a release build is pinned to the MyGo production identity; DRINGG_APP_ID cannot redirect it,
//   - in development, DRINGG_APP_ID set (even empty: the unbundled id) wins: platform.ResolveIdentityFromEnvironment,
//   - otherwise (go build, go test, mygo dev) the MyGo DEVELOPMENT identity platform.MyGoDevAppID. Never the Rust
//     development id (platform.DevAppID: that is the other app's data) and never production.
//
// Every data folder, preference key and credential item derives from this one identity.
func ResolveIdentity(env LookupEnv, release bool) platform.AppIdentity {
	if release {
		return platform.MyGoProductionIdentity()
	}
	if _, set := env(AppIDEnv); set {
		return platform.ResolveIdentityFromEnvironment(env, release)
	}
	return platform.MyGoDevIdentity()
}

// Locations are the folders of the data of this identity (database, contacts, preferences): store.ResolveLocations
// over the injected environment. DRINGG_DATA_DIR moves them all.
func Locations(id platform.AppIdentity, goos string, env LookupEnv) store.Locations {
	return store.ResolveLocations(id, goos, store.LookupEnv(env))
}

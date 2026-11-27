package app

import (
	"strings"

	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/store"
)

// ResolveIdentity decides which identity the process runs as (Rust `app/identity.rs`, adapted to this app):
//
//   - DRINGG_APP_ID set (even empty: the unbundled id, never production) wins, except a development build refuses
//     the MyGo release id by resolving it to the unbundled identity, which the storage guard rejects.
//   - otherwise a release build is the isolated MyGo release identity platform.MyGoReleaseAppID,
//   - otherwise (go build, go test, mygo dev) the MyGo DEVELOPMENT identity platform.MyGoDevAppID. Never the Rust
//     development id (platform.DevAppID: that is the other app's data) and never production.
//
// Every data folder, preference key and credential item derives from this one identity.
func ResolveIdentity(env LookupEnv, release bool) platform.AppIdentity {
	if _, set := env(AppIDEnv); set {
		identity := platform.ResolveIdentityFromEnvironment(env, release)
		if !release && strings.EqualFold(identity.AppID(), platform.MyGoReleaseAppID) {
			return platform.AppIdentity{}
		}
		return identity
	}
	if release {
		return platform.MyGoReleaseIdentity()
	}
	return platform.MyGoDevIdentity()
}

// Locations are the folders of the data of this identity (database, contacts, preferences): store.ResolveLocations
// over the injected environment. DRINGG_DATA_DIR moves them all.
func Locations(id platform.AppIdentity, goos string, env LookupEnv) store.Locations {
	return store.ResolveLocations(id, goos, store.LookupEnv(env))
}

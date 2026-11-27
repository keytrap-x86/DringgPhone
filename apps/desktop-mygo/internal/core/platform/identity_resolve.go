package platform

import "dringgphone/desktop/internal/core/domain"

// Port of `dringg-app-ui/src/app/identity.rs`, with a build-time release flag (ReleaseBuild) instead of Rust's
// `cfg!(debug_assertions)`.
const (
	// AppIDEnv is the environment variable that overrides the application id (any value, sanitised; blank = unbundled).
	AppIDEnv = "DRINGG_APP_ID"
	// DevAppID is the development id of the Rust desktop app.
	DevAppID = "org.dringg.phone.desktop.dev"
	// MyGoDevAppID is the development id of the new MyGo app while it is under development: its data, credentials and
	// preferences are disjoint from production and from DevAppID.
	MyGoDevAppID = "org.dringg.phone.mygo.dev"
	// MyGoProductionAppID is the MyGo release identity, separate from the native
	// macOS and legacy Rust desktop applications and from MyGo development data.
	MyGoProductionAppID = "org.dringg.phone.mygo"
	// MyGoReleaseAppID is the cross-platform release name for the same production identity.
	MyGoReleaseAppID = MyGoProductionAppID
)

// DevAppIdentity is the identity of the Rust desktop development build (DevAppID).
func DevAppIdentity() AppIdentity { return NewAppIdentity(domain.Some(DevAppID)) }

// MyGoDevIdentity is the identity of the MyGo app under development (MyGoDevAppID).
func MyGoDevIdentity() AppIdentity { return NewAppIdentity(domain.Some(MyGoDevAppID)) }

// MyGoProductionIdentity is the identity pinned by the MyGo release wiring.
func MyGoProductionIdentity() AppIdentity { return NewAppIdentity(domain.Some(MyGoProductionAppID)) }

// MyGoReleaseIdentity is an alias of MyGoProductionIdentity for release integrations.
func MyGoReleaseIdentity() AppIdentity { return MyGoProductionIdentity() }

// ResolveIdentity decides which identity the process runs as. A present override (even empty, which becomes the
// unbundled id) wins; without one a non-release build uses DevAppID and only a release build uses production.
func ResolveIdentity(override domain.Option[string], release bool) AppIdentity {
	if id, ok := override.Get(); ok {
		return NewAppIdentity(domain.Some(id))
	}
	if !release {
		return DevAppIdentity()
	}
	return ProductionIdentity()
}

// ResolveIdentityFromEnvironment reads AppIDEnv through lookup (os.LookupEnv): unset means no override, set but empty
// is the unbundled identity, never production. Typical call: ResolveIdentityFromEnvironment(os.LookupEnv, ReleaseBuild).
func ResolveIdentityFromEnvironment(lookup func(string) (string, bool), release bool) AppIdentity {
	if v, ok := lookup(AppIDEnv); ok {
		return ResolveIdentity(domain.Some(v), release)
	}
	return ResolveIdentity(domain.None[string](), release)
}

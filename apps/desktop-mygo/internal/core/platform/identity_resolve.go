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
	// MyGoReleaseAppID is the standalone MyGo release identity. It does not share data or credentials
	// with either the MyGo development build or the existing Swift and Rust production apps.
	MyGoReleaseAppID = "org.dringg.phone.mygo"
)

// DevAppIdentity is the identity of the Rust desktop development build (DevAppID).
func DevAppIdentity() AppIdentity { return NewAppIdentity(domain.Some(DevAppID)) }

// MyGoDevIdentity is the identity of the MyGo app under development (MyGoDevAppID).
func MyGoDevIdentity() AppIdentity { return NewAppIdentity(domain.Some(MyGoDevAppID)) }

// MyGoReleaseIdentity is the identity of the MyGo release, separate from the legacy desktop production identity.
func MyGoReleaseIdentity() AppIdentity { return NewAppIdentity(domain.Some(MyGoReleaseAppID)) }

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

package secrets

import (
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// System returns the Store of the running operating system for identity. A production identity is refused unless
// this is a release build (platform.ReleaseBuild): a development build must never read or write the production app's
// credentials. On a system without a backend (Linux today) the Store is returned and every call fails with an
// "unavailable" error; the shell decides what to tell the user.
//
// Constructing the Store does not touch the OS store: the first call does (and may prompt).
func System(identity platform.AppIdentity, opts ...Options) (*Store, error) {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	return systemWith(identity, platform.ReleaseBuild, o, newSystemBackend)
}

func systemWith(identity platform.AppIdentity, release bool, opts Options, factory func() Backend) (*Store, error) {
	if isProductionLike(identity) && !release {
		return nil, ErrProductionIdentity
	}
	return NewStore(identity, factory(), opts), nil
}

// isProductionLike is true for the production id compared case-insensitively. Precaution: credential stores commonly
// match target names / server strings without regard to case (not verified here), so a differently-cased production id
// might address the production items; AppIdentity itself does not case-fold ids.
func isProductionLike(identity platform.AppIdentity) bool {
	return identity.IsProduction() || strings.EqualFold(identity.AppID(), platform.ProductionAppID) ||
		strings.EqualFold(identity.AppID(), platform.MyGoProductionAppID)
}

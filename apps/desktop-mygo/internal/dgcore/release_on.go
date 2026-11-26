//go:build release

package dgcore

// releaseBuild mirrors platform.ReleaseBuild (build tag `release`); dgcore must not import the app packages.
// A release build never reads DRINGG_CORE_LIB: the library is only the packaged one.
const releaseBuild = true

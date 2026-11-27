//go:build !release

package dgcore

// releaseBuild mirrors platform.ReleaseBuild (build tag `release`); dgcore must not import the app packages.
// In a development build DRINGG_CORE_LIB may point the program at another core library.
const releaseBuild = false

// Package linkname reaches a private symbol.
package linkname

import _ "unsafe"

//go:linkname hidden github.com/egoist/mygo.somethingPrivate
func hidden()

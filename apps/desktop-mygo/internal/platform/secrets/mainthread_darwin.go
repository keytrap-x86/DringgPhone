//go:build darwin && !ios

package secrets

import (
	"sync"

	"github.com/ebitengine/purego"
)

const libSystemPath = "/usr/lib/libSystem.B.dylib"

// pthreadMainNP loads pthread_main_np once. Loading libSystem and calling this function has no side effect on the
// process and never touches a credential store.
var pthreadMainNP = sync.OnceValue(func() func() int32 {
	lib, err := purego.Dlopen(libSystemPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var fn func() int32
	ok := func() (ok bool) {
		defer func() { _ = recover() }()
		purego.RegisterLibFunc(&fn, lib, "pthread_main_np")
		return true
	}()
	if !ok {
		return nil
	}
	return fn
})

func mainThreadPredicate() func() bool {
	fn := pthreadMainNP()
	if fn == nil {
		return nil
	}
	return func() bool { return fn() != 0 }
}

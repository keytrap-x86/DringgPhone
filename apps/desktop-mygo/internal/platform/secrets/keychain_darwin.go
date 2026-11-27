//go:build darwin && !ios

package secrets

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The real Security.framework binding, without cgo (purego, like internal/dgcore and MyGo's own Keychain code).
//
// Split in two halves so the risky one can be tested without touching the Keychain:
//   - marshalling: Go attributes -> CFDictionary (buildDict), tested through CoreFoundation alone;
//   - the four SecItem* calls (Add, Update, CopyData, Delete): never called by a test.
//
// Reference counting: every Create/Copy result is owned here and released exactly once after the call that used it;
// the dictionary retains its keys and values (kCFType callbacks), so releasing our references is safe in any order
// (the dictionary is released first anyway). The kSec* / kCFBoolean* symbols are NOT owned (never released). Symbol
// dereferencing: the kSec*/kCFBoolean* exports are variables holding the CFStringRef/CFBooleanRef, so dlsym's address
// is dereferenced ONCE; kCFTypeDictionaryKeyCallBacks/ValueCallBacks are structs used BY ADDRESS.
//
// Threads: each call runs on one locked OS thread inside an autorelease pool (objc_autoreleasePoolPush/Pop must pair
// on the same thread; Security.framework may autorelease on the calling thread, which a bare goroutine thread has no
// pool for).

const (
	securityPath  = "/System/Library/Frameworks/Security.framework/Security"
	corefoundPath = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	objcPath      = "/usr/lib/libobjc.A.dylib"

	kCFStringEncodingUTF8 = 0x08000100
)

type cfRuntime struct {
	security, corefound uintptr

	release    func(uintptr)
	stringNew  func(alloc uintptr, bytes unsafe.Pointer, n int, encoding uint32, external uint8) uintptr
	dataNew    func(alloc uintptr, bytes unsafe.Pointer, n int) uintptr
	dictNew    func(alloc uintptr, keys, values unsafe.Pointer, n int, keyCB, valueCB uintptr) uintptr
	dataLen    func(uintptr) int
	dataPtr    func(uintptr) unsafe.Pointer
	typeID     func(uintptr) uint
	dataTypeID func() uint
	dictCount  func(uintptr) int
	dictValue  func(dict, key uintptr) uintptr
	equal      func(a, b uintptr) uint8
	poolPush   func() uintptr
	poolPop    func(uintptr)
	secAdd     func(attrs uintptr, result unsafe.Pointer) int32
	secUpdate  func(query, changes uintptr) int32
	secCopy    func(query uintptr, result *uintptr) int32
	secDelete  func(query uintptr) int32
	keyCB      uintptr
	valueCB    uintptr

	mu     sync.Mutex
	consts map[string]uintptr
}

var loadCFRuntime = sync.OnceValues(func() (*cfRuntime, error) {
	rt := &cfRuntime{consts: map[string]uintptr{}}
	var err error
	// dlopen of these system frameworks has no side effect beyond loading them.
	if rt.security, err = purego.Dlopen(securityPath, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return nil, fmt.Errorf("cannot load the Security framework: %w", err)
	}
	if rt.corefound, err = purego.Dlopen(corefoundPath, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return nil, fmt.Errorf("cannot load CoreFoundation: %w", err)
	}
	objc, err := purego.Dlopen(objcPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("cannot load libobjc: %w", err)
	}
	if err := bindSymbols(rt, objc); err != nil {
		return nil, err
	}
	return rt, nil
})

// bindSymbols resolves every function. RegisterLibFunc panics on a missing symbol; that becomes an error that names
// the symbol (and, through loadCFRuntime, the library the failure belongs to).
func bindSymbols(rt *cfRuntime, objc uintptr) (err error) {
	current := ""
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("keychain symbol %s missing: %v", current, r)
		}
	}()
	cf, sec := rt.corefound, rt.security
	reg := func(fptr any, lib uintptr, name string) {
		current = name
		purego.RegisterLibFunc(fptr, lib, name)
	}
	reg(&rt.release, cf, "CFRelease")
	reg(&rt.stringNew, cf, "CFStringCreateWithBytes")
	reg(&rt.dataNew, cf, "CFDataCreate")
	reg(&rt.dictNew, cf, "CFDictionaryCreate")
	reg(&rt.dataLen, cf, "CFDataGetLength")
	reg(&rt.dataPtr, cf, "CFDataGetBytePtr")
	reg(&rt.typeID, cf, "CFGetTypeID")
	reg(&rt.dataTypeID, cf, "CFDataGetTypeID")
	reg(&rt.dictCount, cf, "CFDictionaryGetCount")
	reg(&rt.dictValue, cf, "CFDictionaryGetValue")
	reg(&rt.equal, cf, "CFEqual")
	reg(&rt.poolPush, objc, "objc_autoreleasePoolPush")
	reg(&rt.poolPop, objc, "objc_autoreleasePoolPop")
	reg(&rt.secAdd, sec, "SecItemAdd")
	reg(&rt.secUpdate, sec, "SecItemUpdate")
	reg(&rt.secCopy, sec, "SecItemCopyMatching")
	reg(&rt.secDelete, sec, "SecItemDelete")
	// Structs: used by address.
	if rt.keyCB, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		return fmt.Errorf("keychain symbol kCFTypeDictionaryKeyCallBacks missing: %w", err)
	}
	if rt.valueCB, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
		return fmt.Errorf("keychain symbol kCFTypeDictionaryValueCallBacks missing: %w", err)
	}
	return nil
}

// constant returns the CFTypeRef held by the exported variable `name` (Security first, then CoreFoundation). The
// variable is dereferenced once; the object is not owned and never released.
func (rt *cfRuntime) constant(name string) (uintptr, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if v, ok := rt.consts[name]; ok {
		return v, nil
	}
	p, err := purego.Dlsym(rt.security, name)
	if err != nil || p == 0 {
		p, err = purego.Dlsym(rt.corefound, name)
	}
	if err != nil || p == 0 {
		return 0, fmt.Errorf("framework constant %s not found", name)
	}
	// p is the address of a pointer-sized variable; read it through a typed pointer (no uintptr->Pointer conversion).
	v := **(**uintptr)(unsafe.Pointer(&p))
	if v == 0 {
		return 0, fmt.Errorf("framework constant %s is nil", name)
	}
	rt.consts[name] = v
	return v, nil
}

// withPool runs fn on a locked OS thread inside an autorelease pool.
func (rt *cfRuntime) withPool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := rt.poolPush()
	defer rt.poolPop(pool)
	fn()
}

// owned collects the CF objects created for one call so they are released exactly once.
type owned struct {
	rt   *cfRuntime
	refs []uintptr
}

func (o *owned) add(ref uintptr) uintptr {
	if ref != 0 {
		o.refs = append(o.refs, ref)
	}
	return ref
}

func (o *owned) releaseAll() {
	for i := len(o.refs) - 1; i >= 0; i-- {
		o.rt.release(o.refs[i])
	}
	o.refs = nil
}

func (rt *cfRuntime) newString(o *owned, s string) (uintptr, error) {
	var p unsafe.Pointer
	if len(s) > 0 {
		p = unsafe.Pointer(unsafe.StringData(s))
	}
	ref := o.add(rt.stringNew(0, p, len(s), kCFStringEncodingUTF8, 0))
	runtime.KeepAlive(s)
	if ref == 0 {
		return 0, errors.New("CFStringCreateWithBytes failed")
	}
	return ref, nil
}

func (rt *cfRuntime) newData(o *owned, b []byte) (uintptr, error) {
	var p unsafe.Pointer
	if len(b) > 0 {
		p = unsafe.Pointer(&b[0])
	}
	ref := o.add(rt.dataNew(0, p, len(b)))
	runtime.KeepAlive(b)
	if ref == 0 {
		return 0, errors.New("CFDataCreate failed")
	}
	return ref, nil
}

// buildDict creates the CFDictionary of attrs. The caller must call o.releaseAll() after the last use (the dictionary
// is registered in o after its values; releaseAll frees in reverse, so the dictionary goes first).
func (rt *cfRuntime) buildDict(o *owned, attrs []secAttr) (uintptr, error) {
	keys := make([]uintptr, len(attrs))
	values := make([]uintptr, len(attrs))
	for i, a := range attrs {
		k, err := rt.constant(a.Key)
		if err != nil {
			return 0, err
		}
		keys[i] = k
		switch v := a.Val.(type) {
		case secConst:
			values[i], err = rt.constant(string(v))
		case string:
			values[i], err = rt.newString(o, v)
		case secData:
			values[i], err = rt.newData(o, v.bytes())
		case bool:
			if v {
				values[i], err = rt.constant("kCFBooleanTrue")
			} else {
				values[i], err = rt.constant("kCFBooleanFalse")
			}
		default:
			err = fmt.Errorf("unsupported attribute value type %T for %s", a.Val, a.Key)
		}
		if err != nil {
			return 0, err
		}
	}
	var kp, vp unsafe.Pointer
	if len(attrs) > 0 {
		kp, vp = unsafe.Pointer(&keys[0]), unsafe.Pointer(&values[0])
	}
	d := o.add(rt.dictNew(0, kp, vp, len(attrs), rt.keyCB, rt.valueCB))
	runtime.KeepAlive(keys)
	runtime.KeepAlive(values)
	if d == 0 {
		return 0, errors.New("CFDictionaryCreate failed")
	}
	return d, nil
}

// darwinKeychain is the secItems of the real framework.
//
// SAFETY GUARD: Add, Update, Delete and CopyData start with realStoreGuard(), before any framework call, so a Go test
// binary can never reach the real Keychain (see guard.go; guard_test.go checks the source). load is injectable for
// the failure-path test only.
type darwinKeychain struct {
	load func() (*cfRuntime, error) // nil: loadCFRuntime
}

func (d darwinKeychain) loader() func() (*cfRuntime, error) {
	if d.load != nil {
		return d.load
	}
	return loadCFRuntime
}

// statusDetail implements statusDetailer: the reason of a framework-unavailable or guard status.
func (d darwinKeychain) statusDetail(status int32) string {
	switch status {
	case statusFrameworkUnavailable:
		if _, err := d.loader()(); err != nil {
			return err.Error()
		}
	}
	return ""
}

// dictCall builds the dictionaries of one operation, runs fn with them inside the pool, and releases everything.
func (d darwinKeychain) dictCall(sets [][]secAttr, fn func(rt *cfRuntime, dicts []uintptr) int32) int32 {
	rt, err := d.loader()()
	if err != nil || rt == nil {
		return statusFrameworkUnavailable
	}
	status := int32(errSecParam)
	rt.withPool(func() {
		o := &owned{rt: rt}
		defer o.releaseAll()
		dicts := make([]uintptr, len(sets))
		for i, s := range sets {
			ref, err := rt.buildDict(o, s)
			if err != nil {
				status = errSecParam
				return
			}
			dicts[i] = ref
		}
		status = fn(rt, dicts)
	})
	return status
}

func (d darwinKeychain) Add(attrs []secAttr) int32 {
	if realStoreGuard() != nil {
		return statusRealStoreDisabled
	}
	return d.dictCall([][]secAttr{attrs}, func(rt *cfRuntime, ds []uintptr) int32 {
		return rt.secAdd(ds[0], nil) // nil result: do not return the new item
	})
}

func (d darwinKeychain) Update(query, changes []secAttr) int32 {
	if realStoreGuard() != nil {
		return statusRealStoreDisabled
	}
	return d.dictCall([][]secAttr{query, changes}, func(rt *cfRuntime, ds []uintptr) int32 {
		return rt.secUpdate(ds[0], ds[1])
	})
}

func (d darwinKeychain) Delete(query []secAttr) int32 {
	if realStoreGuard() != nil {
		return statusRealStoreDisabled
	}
	return d.dictCall([][]secAttr{query}, func(rt *cfRuntime, ds []uintptr) int32 {
		return rt.secDelete(ds[0])
	})
}

func (d darwinKeychain) CopyData(query []secAttr) ([]byte, int32) {
	if realStoreGuard() != nil {
		return nil, statusRealStoreDisabled
	}
	var out []byte
	status := d.dictCall([][]secAttr{query}, func(rt *cfRuntime, ds []uintptr) int32 {
		var result uintptr
		st := rt.secCopy(ds[0], &result)
		if st != errSecSuccess {
			return st
		}
		if result == 0 {
			return errSecDecode
		}
		defer rt.release(result) // SecItemCopyMatching follows the Create rule: we own result
		if rt.typeID(result) != rt.dataTypeID() {
			return errSecDecode
		}
		n := rt.dataLen(result)
		out = make([]byte, n)
		if n > 0 {
			copy(out, unsafe.Slice((*byte)(rt.dataPtr(result)), n))
		}
		return errSecSuccess
	})
	if status != errSecSuccess {
		return nil, status
	}
	return out, status
}

// newSystemKeychain is the Backend of the real Keychain. Loading the framework is deferred to the first call.
func newSystemKeychain() Backend { return newKeychainBackend(darwinKeychain{}) }

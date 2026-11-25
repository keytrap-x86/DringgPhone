package dgcore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// EnvLibPath names the environment variable that overrides the library location (tests, dev).
const EnvLibPath = "DRINGG_CORE_LIB"

// ErrNotLoaded is returned when an API is used before Load succeeded.
var ErrNotLoaded = errors.New("dgcore: core library not loaded")

// api holds the bound C functions. Pointers to C memory are unsafe.Pointer; out parameters
// are typed pointers into Go memory that the call fills (purego keeps them alive for the call).
var api struct {
	abiVersion           func() uint32
	versionString        func() *byte
	statusString         func(int32) *byte
	lastError            func() *byte
	engineCreate         func(cfg *cEngineConfig, out *uintptr) int32
	engineDestroy        func(e uintptr) int32
	networkChange        func(e uintptr) int32
	accountAdd           func(e uintptr, cfg *cAccountConfig, out *int32) int32
	accountRemove        func(e uintptr, id int32) int32
	accountSetRegistered func(e uintptr, id int32, registered int32) int32
	audioDeviceCount     func(e uintptr, out *uint32) int32
	audioDeviceGet       func(e uintptr, index uint32, out *cAudioDevice) int32
	audioRefreshDevices  func(e uintptr) int32
}

var (
	loadMu     sync.Mutex
	loadedPath string
	loaded     bool
)

// DefaultPath resolves the library: $DRINGG_CORE_LIB if set, otherwise the file next to the
// running executable (the packaging layout: libdringg.dylib / libdringg.so / dringg.dll).
func DefaultPath() (string, error) {
	if p := os.Getenv(EnvLibPath); p != "" {
		return p, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(exe), libFileName), nil
}

// Load opens the shared library at path ("" = DefaultPath), binds every function and checks
// dg_abi_version. It is idempotent for the same path; the library is never unloaded (a second,
// different path is an error: one core per process).
func Load(path string) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	if path == "" {
		p, err := DefaultPath()
		if err != nil {
			return err
		}
		path = p
	}
	if loaded {
		if path != loadedPath {
			return fmt.Errorf("dgcore: already loaded from %s, not %s", loadedPath, path)
		}
		return nil
	}
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return errors.New("dgcore: only 64-bit platforms are supported")
	}
	h, err := openLibrary(path)
	if err != nil {
		return fmt.Errorf("dgcore: open %s: %w", path, err)
	}
	reg := func(fptr any, name string) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("dgcore: bind %s: %v", name, r)
			}
		}()
		purego.RegisterLibFunc(fptr, h, name)
		return nil
	}
	for _, b := range []struct {
		f    any
		name string
	}{
		{&api.abiVersion, "dg_abi_version"}, {&api.versionString, "dg_version_string"},
		{&api.statusString, "dg_status_string"}, {&api.lastError, "dg_last_error_message"},
		{&api.engineCreate, "dg_engine_create"}, {&api.engineDestroy, "dg_engine_destroy"},
		{&api.networkChange, "dg_engine_handle_network_change"},
		{&api.accountAdd, "dg_account_add"}, {&api.accountRemove, "dg_account_remove"},
		{&api.accountSetRegistered, "dg_account_set_registered"},
		{&api.audioDeviceCount, "dg_audio_device_count"}, {&api.audioDeviceGet, "dg_audio_device_get"},
		{&api.audioRefreshDevices, "dg_audio_refresh_devices"},
	} {
		if err := reg(b.f, b.name); err != nil {
			return err
		}
	}
	if v := api.abiVersion(); v != ABIVersion {
		return fmt.Errorf("dgcore: core ABI version %d, binding expects %d", v, ABIVersion)
	}
	initCallbacks()
	loaded, loadedPath = true, path
	return nil
}

func isLoaded() bool {
	loadMu.Lock()
	defer loadMu.Unlock()
	return loaded
}

// Version is the core's version string.
func Version() string {
	if !isLoaded() {
		return ""
	}
	return goString(api.versionString())
}

// cstr returns a NUL-terminated copy of s, nil for "". Keep the result alive across the call.
func cstr(s string) *byte {
	if s == "" {
		return nil
	}
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

// goString copies a NUL-terminated C string (capped at 1 MiB).
func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for n < 1<<20 && *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

func fixedString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

var _ = runtime.GOOS

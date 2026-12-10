package dgcore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
// Every function of the header is here; bindings (below) is the one table that registers them, and
// TestEveryHeaderFunctionIsBound compares it with the header.
var api struct {
	abiVersion    func() uint32
	versionString func() *byte
	statusString  func(int32) *byte
	lastError     func() *byte

	engineCreate          func(cfg *cEngineConfig, out *uintptr) int32
	engineDestroy         func(e uintptr) int32
	networkChange         func(e uintptr) int32
	engineSetAvailability func(e uintptr, availability int32) int32
	engineSetDNSServers   func(e uintptr, dnsServers *byte) int32

	accountAdd           func(e uintptr, cfg *cAccountConfig, out *int32) int32
	accountRemove        func(e uintptr, id int32) int32
	accountRemoveIfIdle  func(e uintptr, id int32) int32
	accountSetRegistered func(e uintptr, id int32, registered int32) int32

	presenceSubscribe   func(e uintptr, account int32, destination *byte, out *int32) int32
	presenceUnsubscribe func(e uintptr, id int32) int32

	callMake             func(e uintptr, account int32, destination *byte, out *int32) int32
	callAnswer           func(e uintptr, call int32) int32
	callHangup           func(e uintptr, call int32, sipStatus int32) int32
	callSetHold          func(e uintptr, call int32, hold int32) int32
	callSetMute          func(e uintptr, call int32, mute int32) int32
	callSendDTMF         func(e uintptr, call int32, digits *byte) int32
	callGetStats         func(e uintptr, call int32, out *cCallStats) int32
	callGetAudioLevel       func(e uintptr, call int32, remote, local *float32) int32
	callStartRecording      func(e uintptr, call int32, outputPath *byte) int32
	callStopRecording       func(e uintptr, call int32) int32
	callGetRecordingState   func(e uintptr, call int32, state *int32, durationMs *uint32) int32
	callTransfer            func(e uintptr, call int32, destination *byte) int32
	callTransferAttended func(e uintptr, call int32, consultation int32) int32

	audioDeviceCount      func(e uintptr, out *uint32) int32
	audioDeviceGet        func(e uintptr, index uint32, out *cAudioDevice) int32
	audioDeviceGetFull    func(e uintptr, index uint32, out *cAudioDevice, name *byte, capacity uint32, nameSize *uint32) int32
	audioSetDevices       func(e uintptr, capture, playback int32) int32
	audioGetDevices       func(e uintptr, capture, playback *int32) int32
	audioRefreshDevices   func(e uintptr) int32
	audioSessionSetActive func(e uintptr, active int32) int32

	savedAccountPut    func(e uintptr, account *cSavedAccount, outUUID *byte) int32
	savedAccountCount  func(e uintptr, out *uint32) int32
	savedAccountGet    func(e uintptr, index uint32, out *cSavedAccount) int32
	savedAccountDelete func(e uintptr, uuid *byte) int32

	historyCount  func(e uintptr, out *uint32) int32
	historyGet    func(e uintptr, offset uint32, out *cHistoryEntry) int32
	historyList   func(e uintptr, offset, capacity uint32, out *cHistoryEntry, entryStride uint32, outCount *uint32) int32
	historyDelete func(e uintptr, id int64) int32
	historyClear  func(e uintptr) int32
}

// binding is one row of the registration table: the C name and the pointer to the Go func field.
type binding struct {
	name string
	fptr any
}

// bindings is THE table of bound functions (every DG_API function of the header; the header has no
// "run on engine" function). Load registers exactly these; the header-coverage test reads this table.
func bindings() []binding {
	return []binding{
		{"dg_abi_version", &api.abiVersion}, {"dg_version_string", &api.versionString},
		{"dg_status_string", &api.statusString}, {"dg_last_error_message", &api.lastError},
		{"dg_engine_create", &api.engineCreate}, {"dg_engine_destroy", &api.engineDestroy},
		{"dg_engine_handle_network_change", &api.networkChange}, {"dg_engine_set_availability", &api.engineSetAvailability},
		{"dg_engine_set_dns_servers", &api.engineSetDNSServers},
		{"dg_account_add", &api.accountAdd}, {"dg_account_remove", &api.accountRemove},
		{"dg_account_remove_if_idle", &api.accountRemoveIfIdle}, {"dg_account_set_registered", &api.accountSetRegistered},
		{"dg_presence_subscribe", &api.presenceSubscribe}, {"dg_presence_unsubscribe", &api.presenceUnsubscribe},
		{"dg_call_make", &api.callMake}, {"dg_call_answer", &api.callAnswer}, {"dg_call_hangup", &api.callHangup},
		{"dg_call_set_hold", &api.callSetHold}, {"dg_call_set_mute", &api.callSetMute},
		{"dg_call_send_dtmf", &api.callSendDTMF}, {"dg_call_get_stats", &api.callGetStats},
		{"dg_call_get_audio_level", &api.callGetAudioLevel},
		{"dg_call_start_recording", &api.callStartRecording},
		{"dg_call_stop_recording", &api.callStopRecording},
		{"dg_call_get_recording_state", &api.callGetRecordingState},
		{"dg_call_transfer", &api.callTransfer}, {"dg_call_transfer_attended", &api.callTransferAttended},
		{"dg_audio_device_count", &api.audioDeviceCount}, {"dg_audio_device_get", &api.audioDeviceGet},
		{"dg_audio_device_get_full", &api.audioDeviceGetFull}, {"dg_audio_set_devices", &api.audioSetDevices},
		{"dg_audio_get_devices", &api.audioGetDevices}, {"dg_audio_refresh_devices", &api.audioRefreshDevices},
		{"dg_audio_session_set_active", &api.audioSessionSetActive},
		{"dg_saved_account_put", &api.savedAccountPut}, {"dg_saved_account_count", &api.savedAccountCount},
		{"dg_saved_account_get", &api.savedAccountGet}, {"dg_saved_account_delete", &api.savedAccountDelete},
		{"dg_history_count", &api.historyCount}, {"dg_history_get", &api.historyGet},
		{"dg_history_list", &api.historyList},
		{"dg_history_delete", &api.historyDelete}, {"dg_history_clear", &api.historyClear},
	}
}

var (
	loadMu     sync.Mutex
	loadedPath string
	loaded     bool
)

// DefaultPath resolves the library.
//
// DEVELOPMENT builds only: $DRINGG_CORE_LIB, when set, must be an ABSOLUTE path of an existing regular file; a relative
// or missing value is an error (there is no silent fallback to a search from the working directory). A release build
// (build tag `release`, the same one as platform.ReleaseBuild) ignores the variable entirely.
//
// Otherwise the first existing file of candidatePaths for the running executable, after resolving symbolic links
// (the packaging layouts, docs/packaging.md). When none exists the first candidate is returned so that Load reports
// the place the packaging puts it.
// A statically linked Windows build returns the current executable without consulting any library override or file.
func DefaultPath() (string, error) {
	if staticallyLinkedCore {
		return os.Executable()
	}
	if !releaseBuild {
		if p := os.Getenv(EnvLibPath); p != "" {
			return checkOverride(p)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return resolveForExecutable(exe, runtime.GOOS, isFile), nil
}

// checkOverride validates a DRINGG_CORE_LIB value (development builds).
func checkOverride(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("dgcore: %s=%q is not an absolute path (a relative value is refused, never searched from the working directory)", EnvLibPath, p)
	}
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("dgcore: %s: %w", EnvLibPath, err)
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("dgcore: %s=%q is not a regular file", EnvLibPath, p)
	}
	return p, nil
}

// resolveForExecutable resolves symbolic links of the executable path first, so that a link to the program in another
// folder finds the library of the real installation (and never one planted beside the link).
func resolveForExecutable(exe, goos string, exists func(string) bool) string {
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return resolveBeside(filepath.Dir(exe), goos, exists)
}

// candidatePaths lists where the packaged library is looked for, most specific first, for an executable in
// exeDir. macOS: ../Frameworks only when exeDir is .../Contents/MacOS (an app bundle), then beside the executable.
// Linux: lib/ beside the executable, ../lib only when exeDir is named bin, then beside it. Windows: dringg.dll beside
// the executable.
func candidatePaths(exeDir, goos string) []string {
	exeDir = filepath.Clean(exeDir)
	switch goos {
	case "darwin":
		var c []string
		if filepath.Base(exeDir) == "MacOS" && filepath.Base(filepath.Dir(exeDir)) == "Contents" {
			c = append(c, filepath.Join(filepath.Dir(exeDir), "Frameworks", libFileName))
		}
		return append(c, filepath.Join(exeDir, libFileName))
	case "linux":
		c := []string{filepath.Join(exeDir, "lib", libFileName)}
		if filepath.Base(exeDir) == "bin" {
			c = append(c, filepath.Join(filepath.Dir(exeDir), "lib", libFileName))
		}
		return append(c, filepath.Join(exeDir, libFileName))
	}
	return []string{filepath.Join(exeDir, libFileName)}
}

// resolveBeside returns the first candidate for which exists is true, else the first candidate.
func resolveBeside(exeDir, goos string, exists func(string) bool) string {
	c := candidatePaths(exeDir, goos)
	for _, p := range c {
		if exists(p) {
			return p
		}
	}
	return c[0]
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// Load opens the shared library at path ("" = DefaultPath), binds every function and checks
// dg_abi_version. It is idempotent for the same path; the library is never unloaded (a second,
// different path is an error: one core per process).
// A statically linked Windows build accepts only the current executable and resolves its own exported functions.
func Load(path string) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	if path == "" || staticallyLinkedCore {
		p, err := DefaultPath()
		if err != nil {
			return err
		}
		if staticallyLinkedCore && path != "" &&
			(!filepath.IsAbs(path) || !strings.EqualFold(filepath.Clean(path), filepath.Clean(p))) {
			return errors.New("dgcore: a statically linked build only accepts its own executable")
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
	for _, b := range bindings() {
		if err := reg(b.fptr, b.name); err != nil {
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

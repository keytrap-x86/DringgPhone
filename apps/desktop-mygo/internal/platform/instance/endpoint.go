package instance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dringgphone/desktop/internal/core/platform"
)

// Endpoint is where the instance endpoint of an identity lives.
type Endpoint struct {
	// Address: Unix: the socket path. Windows: the pipe name (`\\.\pipe\...`).
	Address string
	// LockPath: Unix: the sidecar lock file that elects the primary (same folder as the socket, named after the same identity;
	// never unlinked while a primary holds it). "" means Address + ".lock". Windows: unused.
	LockPath string
	// Dir: Unix: the private folder holding socket and lock ("" means the folder of Address).
	Dir string
	// TightenDir: Unix: Dir is ours (the identity data folder, or the hashed private folder we create), so a loose mode is
	// repaired to 0700. False: Dir is only VERIFIED (the system's runtime directory) and a loose one is refused.
	TightenDir bool
	// MutexName: Windows: the mutex name. Unix: unused.
	MutexName string
	// Hashed: the socket path was too long and an identity-hashed folder is used.
	Hashed bool
}

// paths is the socket, the lock file and the private folder, with the defaults filled in.
func (e Endpoint) paths() (sock, lock, dir string) {
	sock, lock, dir = e.Address, e.LockPath, e.Dir
	if lock == "" {
		lock = sock + ".lock"
	}
	if dir == "" {
		dir = filepath.Dir(sock)
	}
	return
}

// Env is everything EndpointFor needs (no global state, so every OS branch is unit-tested on any host).
type Env struct {
	GOOS     string // runtime.GOOS
	Identity platform.AppIdentity
	// DataDir is the identity's own user-data folder (`<base>/DringgPhoneDesktop.<id>`, MyGo PathUserData).
	DataDir string
	// RuntimeDir is $XDG_RUNTIME_DIR ("" when unset); used on Linux only, and only when it is an existing directory.
	RuntimeDir string
	// CacheDir is the user's cache folder (macOS `~/Library/Caches`, Linux `$XDG_CACHE_HOME` or `~/.cache`): the stable
	// per-user home of the hashed fallback. EnvFromProcess fills it WITHOUT looking at $TMPDIR. "" on macOS: derived from
	// DataDir (see EndpointFor).
	CacheDir string
	// User is the user name (Windows pipe name).
	User string
	// SessionID is the Windows session id as text (pipe name); "" is taken as "0".
	SessionID string
	// IsDir reports whether a path is an existing directory (default: os.Stat).
	IsDir func(string) bool
}

// ErrPathTooLong: the socket path does not fit sockaddr_un and no fallback is possible.
var ErrPathTooLong = errors.New("the instance socket path is too long")

// maxSocketPath is the longest usable socket path (sun_path minus the NUL): 103 on macOS and the BSDs, 107 on Linux.
func maxSocketPath(goos string) int {
	if goos == "linux" {
		return 107
	}
	return 103
}

func sanitizeUser(user string) string {
	var b strings.Builder
	n := 0
	for _, c := range user {
		if n == 64 {
			break
		}
		if c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
		n++
	}
	return b.String()
}

func sanitizeSession(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' && b.Len() < 10 {
			b.WriteRune(c)
		}
	}
	if b.Len() == 0 {
		return "0"
	}
	return b.String()
}

// EndpointFor computes the endpoint of an identity (PLAT-001..007).
//
//	Windows: mutex `Local\<app id>.instance` (per session), pipe `\\.\pipe\<app id>.<user>.s<session>.instance` (user sanitised,
//	         at most 64 chars). DECISION (F6f): single instance is PER SESSION, on purpose: the mutex was already `Local\`
//	         while the pipe name was machine-wide, so a second session of the same user found the mutex free, failed to create
//	         the pipe (first-instance flag) and ran a second instance anyway. Now both are session-scoped, so every session has
//	         its own primary and a launch never forwards into another session's desktop. (Two sessions of one user can
//	         therefore run two instances on one data folder: the core's own database lock is what protects the data.)
//	Linux:   socket `$XDG_RUNTIME_DIR/<app id>.instance.sock` + lock `<app id>.instance.lock` when that directory exists (the
//	         system's per-user 0700 directory: verified, never modified), else in `<data dir>/` as `instance.sock` + `instance.lock`
//	macOS:   `<data dir>/instance.sock` + `instance.lock`
//
// FALLBACK (F4, replaces the hashed name directly in os.TempDir(), which is the world-writable /tmp on Linux and depends on
// $TMPDIR on macOS): a socket path that does not fit sockaddr_un (103 bytes on macOS: `<Application Support>/
// DringgPhoneDesktop.org.dringg.phone.mygo.dev/instance.sock` is about 94 bytes plus the home folder) uses a PRIVATE FOLDER
// `<cache dir>/dringg-<12 hex of sha256(app id)>/` (0700, owner and mode verified like every other folder) with
// `instance.sock` and `instance.lock` in it. The cache dir is Env.CacheDir; on macOS without it, `Caches` next to the
// parent of `Application Support` (`~/Library/Caches`), derived from the identity data folder. TMPDIR plays no part: two
// launches with different TMPDIR compute the same endpoint. Derived from the identity, so no identity shares it. Without a
// cache dir, or if that is too long as well, ErrPathTooLong.
func EndpointFor(e Env) (Endpoint, error) {
	id := e.Identity.AppID()
	mutex := `Local\` + id + ".instance"
	if e.GOOS == "windows" {
		return Endpoint{Address: `\\.\pipe\` + id + "." + sanitizeUser(e.User) + ".s" + sanitizeSession(e.SessionID) + ".instance", MutexName: mutex}, nil
	}
	isDir := e.IsDir
	if isDir == nil {
		isDir = func(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
	}
	var dir, sockName, lockName string
	var tighten bool
	if e.GOOS == "linux" && e.RuntimeDir != "" && isDir(e.RuntimeDir) {
		dir, sockName, lockName = e.RuntimeDir, id+".instance.sock", id+".instance.lock"
	} else {
		dir, sockName, lockName, tighten = e.DataDir, "instance.sock", "instance.lock", true
	}
	limit := maxSocketPath(e.GOOS)
	addr := filepath.Join(dir, sockName)
	if len(addr) <= limit {
		return Endpoint{Address: addr, LockPath: filepath.Join(dir, lockName), Dir: dir, TightenDir: tighten, MutexName: mutex}, nil
	}
	if cache := e.cacheDir(); cache != "" {
		// The cache folder is per user already: the user name is NOT part of the hash (a launch that sees USER differently must
		// still find the same endpoint).
		sum := sha256.Sum256([]byte(id))
		hdir := filepath.Join(cache, "dringg-"+hex.EncodeToString(sum[:6]))
		if h := filepath.Join(hdir, "instance.sock"); len(h) <= limit {
			return Endpoint{Address: h, LockPath: filepath.Join(hdir, "instance.lock"), Dir: hdir, TightenDir: true, MutexName: mutex, Hashed: true}, nil
		}
	}
	return Endpoint{}, fmt.Errorf("%w: %d bytes, the limit is %d: %s", ErrPathTooLong, len(addr), limit, addr)
}

// cacheDir is CacheDir, or on macOS `Caches` beside the parent of `Application Support`.
func (e Env) cacheDir() string {
	if e.CacheDir != "" {
		return e.CacheDir
	}
	if e.GOOS == "darwin" && e.DataDir != "" {
		if parent := filepath.Dir(e.DataDir); filepath.Base(parent) == "Application Support" {
			return filepath.Join(filepath.Dir(parent), "Caches")
		}
	}
	return ""
}

func absOnly(v string, ok bool) string {
	if ok && v != "" && filepath.IsAbs(v) {
		return v
	}
	return ""
}

// EnvFromProcess fills an Env from the process environment through lookup (XDG_RUNTIME_DIR, XDG_CACHE_HOME, HOME, USERNAME
// then USER). It never reads TMPDIR or os.TempDir(): the endpoint must not depend on them. Only the wiring calls it.
func EnvFromProcess(goos string, id platform.AppIdentity, dataDir string, lookup func(string) (string, bool)) Env {
	get := func(k string) string {
		if lookup == nil {
			return ""
		}
		v, _ := lookup(k)
		return v
	}
	getAbs := func(k string) string {
		if lookup == nil {
			return ""
		}
		return absOnly(lookup(k))
	}
	user := get("USERNAME")
	if user == "" {
		user = get("USER")
	}
	env := Env{GOOS: goos, Identity: id, DataDir: dataDir, RuntimeDir: getAbs("XDG_RUNTIME_DIR"), User: user}
	switch goos {
	case "linux":
		if c := getAbs("XDG_CACHE_HOME"); c != "" {
			env.CacheDir = c
		} else if h := getAbs("HOME"); h != "" {
			env.CacheDir = filepath.Join(h, ".cache")
		}
	case "darwin":
		// The derivation from the data folder (Env.cacheDir) is preferred: it does not depend on HOME at all. HOME only
		// when the data folder is not below `Application Support`.
		if (Env{GOOS: goos, DataDir: dataDir}).cacheDir() == "" {
			if h := getAbs("HOME"); h != "" {
				env.CacheDir = filepath.Join(h, "Library", "Caches")
			}
		}
	case "windows":
		env.SessionID = currentSessionID()
	}
	return env
}

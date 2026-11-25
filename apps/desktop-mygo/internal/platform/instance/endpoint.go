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
	// MutexName: Windows: the mutex name. Unix: unused.
	MutexName string
	// Hashed: the socket path was too long and an identity-hashed name in TempDir is used.
	Hashed bool
}

// Env is everything EndpointFor needs (no global state, so every OS branch is unit-tested on any host).
type Env struct {
	GOOS     string // runtime.GOOS
	Identity platform.AppIdentity
	// DataDir is the identity's own user-data folder (`<base>/DringgPhoneDesktop.<id>`, MyGo PathUserData).
	DataDir string
	// RuntimeDir is $XDG_RUNTIME_DIR ("" when unset); used on Linux only, and only when it is an existing directory.
	RuntimeDir string
	// TempDir is a per-user private temp folder (os.TempDir; on macOS `/var/folders/.../T`) for the hashed fallback.
	TempDir string
	// User is the user name (Windows pipe name).
	User string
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

// EndpointFor computes the endpoint of an identity (PLAT-001..007).
//
//	Windows: mutex `Local\<app id>.instance`, pipe `\\.\pipe\<app id>.<user>.instance` (user sanitised, at most 64 chars)
//	Linux:   `$XDG_RUNTIME_DIR/<app id>.instance.sock` when that directory exists, else `<data dir>/instance.sock`
//	macOS:   `<data dir>/instance.sock`
//
// DEVIATION (new): a Unix socket path that does not fit sockaddr_un (103 bytes on macOS: `<Application Support>/
// DringgPhoneDesktop.org.dringg.phone.mygo.dev/instance.sock` is about 94 bytes plus the home folder) falls back to
// `<TempDir>/dringg-<12 hex of sha256(app id, user)>.sock`: derived from the identity and the user, so both launches
// compute the same name and no identity shares it. Without TempDir, or if that is too long as well, ErrPathTooLong.
func EndpointFor(e Env) (Endpoint, error) {
	id := e.Identity.AppID()
	mutex := `Local\` + id + ".instance"
	if e.GOOS == "windows" {
		return Endpoint{Address: `\\.\pipe\` + id + "." + sanitizeUser(e.User) + ".instance", MutexName: mutex}, nil
	}
	isDir := e.IsDir
	if isDir == nil {
		isDir = func(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }
	}
	var addr string
	if e.GOOS == "linux" && e.RuntimeDir != "" && isDir(e.RuntimeDir) {
		addr = filepath.Join(e.RuntimeDir, id+".instance.sock")
	} else {
		addr = filepath.Join(e.DataDir, "instance.sock")
	}
	limit := maxSocketPath(e.GOOS)
	if len(addr) <= limit {
		return Endpoint{Address: addr, MutexName: mutex}, nil
	}
	if e.TempDir != "" {
		sum := sha256.Sum256([]byte(id + "\x00" + e.User))
		h := filepath.Join(e.TempDir, "dringg-"+hex.EncodeToString(sum[:6])+".sock")
		if len(h) <= limit {
			return Endpoint{Address: h, MutexName: mutex, Hashed: true}, nil
		}
	}
	return Endpoint{}, fmt.Errorf("%w: %d bytes, the limit is %d: %s", ErrPathTooLong, len(addr), limit, addr)
}

// EnvFromProcess fills an Env from the process environment (XDG_RUNTIME_DIR, USERNAME then USER, os.TempDir). Only the
// wiring calls it.
func EnvFromProcess(goos string, id platform.AppIdentity, dataDir string, lookup func(string) (string, bool)) Env {
	get := func(k string) string {
		if lookup == nil {
			return ""
		}
		v, _ := lookup(k)
		return v
	}
	user := get("USERNAME")
	if user == "" {
		user = get("USER")
	}
	return Env{GOOS: goos, Identity: id, DataDir: dataDir, RuntimeDir: get("XDG_RUNTIME_DIR"), TempDir: os.TempDir(), User: user}
}

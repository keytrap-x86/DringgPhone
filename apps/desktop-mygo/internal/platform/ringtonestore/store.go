// Package ringtonestore owns the app's private ringtone folder. When the user picks an audio file as a ringtone the
// app copies it here, so the original can later be moved or deleted without silencing the phone. The package knows
// nothing about audio: the caller supplies a validation callback. The original file name and extension are never
// used on disk; stored files get a random generated name, which is also what makes a tampered preferences value
// ("../x", an absolute path) harmless: only names of the exact generated shape are ever opened.
package ringtonestore

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// MaxFileBytes is the largest file Import and Load accept.
const MaxFileBytes = 20 << 20

var (
	// ErrUnreadable: the source or stored file is missing, not a regular file, empty, not permitted or failed to read.
	ErrUnreadable = errors.New("ringtone file unreadable")
	// ErrTooLarge: the file is larger than MaxFileBytes.
	ErrTooLarge = errors.New("ringtone file too large")
	// ErrInvalidName: a stored name that is not one this package generated.
	ErrInvalidName = errors.New("invalid ringtone name")
)

var errNoDir = errors.New("ringtone folder not configured")

const (
	namePrefix = "ringtone-"
	nameSuffix = ".dat"
	hexLen     = 32
	tmpPrefix  = ".ringtone-"
	tmpSuffix  = ".tmp"
)

// Store is the ringtone folder dir. Methods that change the folder are serialized by a mutex, so a Store is safe
// for concurrent use within one process.
type Store struct {
	dir string
	mu  sync.Mutex
}

// New returns the store of dir. It touches nothing on disk until a method is called. An empty dir makes every
// method fail without touching the disk.
func New(dir string) *Store { return &Store{dir: dir} }

// ValidName reports whether name is exactly `ringtone-<32 lowercase hex>.dat`. Being this strict (no separators,
// no dots, no case variants) is the whole path-traversal guard.
func ValidName(name string) bool {
	if len(name) != len(namePrefix)+hexLen+len(nameSuffix) ||
		!strings.HasPrefix(name, namePrefix) || !strings.HasSuffix(name, nameSuffix) {
		return false
	}
	for _, c := range name[len(namePrefix) : len(namePrefix)+hexLen] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// isTempName recognises the leftover of an interrupted Import (os.CreateTemp pattern `.ringtone-*.tmp`).
func isTempName(name string) bool {
	return len(name) > len(tmpPrefix)+len(tmpSuffix) &&
		strings.HasPrefix(name, tmpPrefix) && strings.HasSuffix(name, tmpSuffix) &&
		!strings.ContainsAny(name, `/\`+"\x00")
}

func newName() (string, error) {
	var b [hexLen / 2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return namePrefix + hex.EncodeToString(b[:]) + nameSuffix, nil
}

func unreadable(err error) error { return fmt.Errorf("%w: %v", ErrUnreadable, err) }

// readBounded reads the regular file at path (following symlinks when follow is set) and enforces 1..MaxFileBytes.
// The size is checked from Stat before reading and the read itself is capped, so a file that grows meanwhile
// cannot exceed the limit.
func readBounded(path string, follow bool) ([]byte, error) {
	var (
		fi  os.FileInfo
		err error
	)
	if follow {
		fi, err = os.Stat(path)
	} else {
		fi, err = os.Lstat(path)
	}
	if err != nil {
		return nil, unreadable(err)
	}
	if !fi.Mode().IsRegular() {
		return nil, unreadable(errors.New("not a regular file"))
	}
	if fi.Size() > MaxFileBytes {
		return nil, ErrTooLarge
	}
	if fi.Size() == 0 {
		return nil, unreadable(errors.New("empty file"))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, unreadable(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return nil, unreadable(err)
	}
	if len(data) > MaxFileBytes {
		return nil, ErrTooLarge
	}
	if len(data) == 0 {
		return nil, unreadable(errors.New("empty file"))
	}
	return data, nil
}

// Import reads src into memory (a regular file after following symlinks, 1..MaxFileBytes bytes), calls validate
// (nil: no check) and only if that succeeds writes the bytes into the folder under a new generated name, returned
// together with the bytes. Source problems wrap ErrUnreadable or ErrTooLarge; validate's error is returned
// unchanged; any other failure is a wrapped plain error. On every error path nothing is left in the folder. The
// write is temp file -> write -> Sync -> Close -> chmod -> Rename, so a crash never leaves a half-written ringtone
// under a valid name.
func (s *Store) Import(src string, validate func(data []byte) error) (string, []byte, error) {
	if s.dir == "" {
		return "", nil, errNoDir
	}
	data, err := readBounded(src, true)
	if err != nil {
		return "", nil, err
	}
	if validate != nil {
		if err := validate(data); err != nil {
			return "", nil, err
		}
	}
	name, err := newName()
	if err != nil {
		return "", nil, fmt.Errorf("ringtone name: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("ringtone folder: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, tmpPrefix+"*"+tmpSuffix)
	if err != nil {
		return "", nil, fmt.Errorf("ringtone temp file: %w", err)
	}
	tmpPath := tmp.Name()
	fail := func(step string, err error) (string, []byte, error) {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("ringtone %s: %w", step, err)
	}
	if _, err := tmp.Write(data); err != nil {
		return fail("write", err)
	}
	if err := tmp.Sync(); err != nil {
		return fail("sync", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("ringtone close: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("ringtone chmod: %w", err)
	}
	if err := os.Rename(tmpPath, filepath.Join(s.dir, name)); err != nil {
		_ = os.Remove(tmpPath)
		return "", nil, fmt.Errorf("ringtone rename: %w", err)
	}
	return name, data, nil
}

// Load reads a stored file by the name Import returned. A name of any other shape is ErrInvalidName; a symlink,
// directory, missing or empty file is ErrUnreadable; a file over MaxFileBytes is ErrTooLarge.
func (s *Store) Load(name string) ([]byte, error) {
	if s.dir == "" {
		return nil, errNoDir
	}
	if !ValidName(name) {
		return nil, ErrInvalidName
	}
	return readBounded(filepath.Join(s.dir, name), false)
}

// Remove deletes one stored file; a missing file is not an error and an invalid name deletes nothing.
func (s *Store) Remove(name string) error {
	if s.dir == "" {
		return errNoDir
	}
	if !ValidName(name) {
		return ErrInvalidName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Sweep deletes every file this package could have created (stored ringtones and temp leftovers of an interrupted
// Import) except keep ("" keeps nothing). Directories and unrecognised files are left alone, and a symlink with a
// matching name is removed as a link (os.Remove never follows it). A missing folder is not an error; the first
// error is returned but the sweep continues.
func (s *Store) Sweep(keep string) error {
	if s.dir == "" {
		return errNoDir
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var first error
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || (keep != "" && name == keep) || !(ValidName(name) || isTempName(name)) {
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) && first == nil {
			first = err
		}
	}
	return first
}

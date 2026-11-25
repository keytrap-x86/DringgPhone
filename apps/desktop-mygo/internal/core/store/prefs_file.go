package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

// FilePreferences is `platform.Preferences` in a small versioned text file. Port of Rust `prefs_file.rs`.
//
// Grammar (UTF-8, LF line ends):
//
//	file   = header LF { entry LF }
//	header = "# dringg-preferences 1"
//	entry  = esc(key) "=" esc(value)
//	esc    : '\' -> "\\", LF -> "\n", CR -> "\r", '=' -> "\e"; every other byte verbatim
//
// Entries are written in ascending byte order of the UNESCAPED key. On reading, a first line other than the header
// (after the line terminator is stripped) makes the whole file read as empty; later empty lines and lines starting
// with '#' are skipped; a line without '=' is ignored; the line is split at its first '=' and both halves are
// unescaped (\n, \r, \e, \\ ; any other "\x" gives x; a trailing lone '\' is dropped); a duplicate key: the last wins.
// A file that is not valid UTF-8 or cannot be read reads as empty (and is replaced on the next write).
//
// Every write replaces the file atomically (temporary sibling `.preferences.txt.tmp-<pid>`, mode 0600 on Unix, written,
// synced, renamed). A failed write in SetString/Remove keeps the new value in memory and reports the failure on the
// error sink EVERY time (stderr by default). TrySetString does not touch memory on a failed write.
//
// Safe for concurrent use: one mutex, held during the write (as in Rust).
type FilePreferences struct {
	path string
	mu   sync.Mutex
	m    map[string]string
	// sink receives the failure messages of SetString/Remove ("[dringg] preferences could not be saved to ...").
	sink func(string)
}

// PreferencesHeader is the first line of the file.
const PreferencesHeader = "# dringg-preferences 1"

// PreferencesFileName is the file name inside the identity's config folder.
const PreferencesFileName = "preferences.txt"

// ErrHostedRoutingNotSaved is the error of a failed TrySetString (Rust: "Hosted routing could not be saved"; the
// underlying I/O error is dropped, as in Rust).
var ErrHostedRoutingNotSaved = errors.New("Hosted routing could not be saved")

func joinFile(dir, name string) string { return filepath.Join(dir, name) }

func escapePref(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '=':
			b.WriteString(`\e`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func unescapePref(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			break // trailing lone backslash is dropped
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'e':
			b.WriteByte('=')
		default: // `\\` and any other `\x` give x (a multi-byte x continues verbatim in the next iterations)
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// rustLines is Rust `str::lines`: split at LF, a final empty piece is dropped, and a CR directly before a LF is
// stripped. A CR that is not followed by LF (also at the very end of the text) stays.
func rustLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	terminatedLast := parts[len(parts)-1] == ""
	if terminatedLast {
		parts = parts[:len(parts)-1]
	}
	for i := range parts {
		if i < len(parts)-1 || terminatedLast {
			parts[i] = strings.TrimSuffix(parts[i], "\r")
		}
	}
	return parts
}

// ParsePreferences parses the file text; ok is false for a missing or unknown header (another format or version).
func ParsePreferences(text string) (m map[string]string, ok bool) {
	lines := rustLines(text)
	if len(lines) == 0 || lines[0] != PreferencesHeader {
		return nil, false
	}
	m = map[string]string{}
	for _, l := range lines[1:] {
		if l == "" || l[0] == '#' {
			continue
		}
		if k, v, found := strings.Cut(l, "="); found {
			m[unescapePref(k)] = unescapePref(v)
		}
	}
	return m, true
}

// SerializePreferences is the file text of m: header, then the entries sorted by key.
func SerializePreferences(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString(PreferencesHeader)
	b.WriteByte('\n')
	for _, k := range keys {
		b.WriteString(escapePref(k))
		b.WriteByte('=')
		b.WriteString(escapePref(m[k]))
		b.WriteByte('\n')
	}
	return b.String()
}

// OpenFilePreferences loads `<dir>/preferences.txt`; the directory is created on the first write. A missing,
// unreadable, non-UTF-8 or unknown-version file reads as empty.
func OpenFilePreferences(dir string) *FilePreferences {
	p := &FilePreferences{path: joinFile(dir, PreferencesFileName), m: map[string]string{}}
	if data, err := os.ReadFile(p.path); err == nil && utf8.Valid(data) {
		if m, ok := ParsePreferences(string(data)); ok {
			p.m = m
		}
	}
	return p
}

// Path is the file path.
func (p *FilePreferences) Path() string { return p.path }

// SetErrorSink replaces the receiver of save-failure messages (default: one line on stderr). Call it before sharing
// the value between goroutines.
func (p *FilePreferences) SetErrorSink(sink func(string)) {
	p.mu.Lock()
	p.sink = sink
	p.mu.Unlock()
}

// persist is called with the lock held.
func (p *FilePreferences) persist(m map[string]string) {
	if err := WriteFileAtomically(p.path, []byte(SerializePreferences(m))); err != nil {
		msg := fmt.Sprintf("[dringg] preferences could not be saved to %s: %v", p.path, err)
		if p.sink != nil {
			p.sink(msg)
		} else {
			fmt.Fprintln(os.Stderr, msg)
		}
	}
}

// WriteFileAtomically writes data to path via a temporary sibling and a rename (atomic on one file system). The
// parent folder is created (default permissions); the temporary file `.<name>.tmp-<pid>` is created/truncated with
// mode 0600 (Unix; Windows has no permission step and inherits the folder ACL), written, synced and renamed over path
// (Windows: os.Rename replaces an existing target; Rust fs::rename is documented to do the same: not executed on Windows here). No directory sync. On failure the temporary file is NOT removed
// (as in Rust).
func WriteFileAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	if path == "" || dir == path {
		return errors.New("no parent folder")
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	name := filepath.Base(path)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "prefs"
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.tmp-%d", name, os.Getpid()))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// GetString returns the value of key, if any.
func (p *FilePreferences) GetString(key string) domain.Option[string] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.m[key]; ok {
		return domain.Some(v)
	}
	return domain.None[string]()
}

// SetString stores value; nothing happens (no write) when the value is unchanged. A failed write keeps the value in
// memory and is reported on the error sink.
func (p *FilePreferences) SetString(key, value string) {
	key, value = validText(key), validText(value)
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.m[key]; ok && v == value {
		return
	}
	p.m[key] = value
	p.persist(p.m)
}

// Remove deletes key; the file is rewritten only when the key existed.
func (p *FilePreferences) Remove(key string) {
	key = validText(key)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.m[key]; ok {
		delete(p.m, key)
		p.persist(p.m)
	}
}

// TrySetString stores durably or fails: the file is written first (always, even for an unchanged value), the in-memory
// map is updated only after a successful write; a failure returns ErrHostedRoutingNotSaved.
func (p *FilePreferences) TrySetString(key, value string) error {
	key, value = validText(key), validText(value)
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make(map[string]string, len(p.m)+1)
	for k, v := range p.m {
		next[k] = v
	}
	next[key] = value
	if err := WriteFileAtomically(p.path, []byte(SerializePreferences(next))); err != nil {
		return ErrHostedRoutingNotSaved
	}
	p.m = next
	return nil
}

// validText: Rust strings are always valid UTF-8, a Go string may not be. Invalid bytes would make the whole file
// unreadable (it reads as empty), so they become U+FFFD. Deliberate deviation; no Rust equivalent exists.
func validText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "�")
}

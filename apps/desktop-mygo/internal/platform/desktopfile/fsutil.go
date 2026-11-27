// Package desktopfile holds everything the Linux integrations write or read in the freedesktop folders: the launcher /
// call-link handler entry (`$XDG_DATA_HOME/applications/<id>.desktop`), the autostart entry, the `[Default
// Applications]` section of `mimeapps.list`, the icon, and the XDG folder rules and atomic file write they share.
// Port of `fsutil.rs`, `desktop_entry.rs` and `linux_desktop.rs`, plus the new owner-checked removal.
//
// Everything is plain Go over absolute paths given by the caller (no build tags): the Linux logic is therefore unit-tested
// on every host with temp directories. This package never reads the real environment: the wiring passes
// os.LookupEnv to XDGConfigHome / XDGDataHome.
//
// OWNER MARKER: every file this app writes carries `X-Dringg-AppId=<app id>` (OwnerKey). A file without our marker is
// never overwritten and never removed.
package desktopfile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNoXDGConfig / ErrNoXDGData: neither an absolute $XDG_*_HOME nor an absolute $HOME is available.
var (
	ErrNoXDGConfig = errors.New("no XDG config folder: neither XDG_CONFIG_HOME nor HOME is an absolute path")
	ErrNoXDGData   = errors.New("no XDG data folder: neither XDG_DATA_HOME nor HOME is an absolute path")
)

// envPath is Rust `env_path`: the value when set, non-empty AND absolute.
//
// NOTE (report): this is STRICTER than internal/core/store/dirs.go (the Rust UI crate's dirs.rs), which accepts relative
// values. The Rust files written here (autostart, launcher, mimeapps) use fsutil.rs, so this port rejects relative values
// as well.
func envPath(lookup func(string) (string, bool), name string) (string, bool) {
	if lookup == nil {
		return "", false
	}
	v, ok := lookup(name)
	if !ok || v == "" || !filepath.IsAbs(v) {
		return "", false
	}
	return v, true
}

// XDGConfigHome is `$XDG_CONFIG_HOME`, else `$HOME/.config` (relative values are ignored; PLAT-201).
func XDGConfigHome(lookup func(string) (string, bool)) (string, bool) {
	if v, ok := envPath(lookup, "XDG_CONFIG_HOME"); ok {
		return v, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return filepath.Join(h, ".config"), true
	}
	return "", false
}

// XDGDataHome is `$XDG_DATA_HOME`, else `$HOME/.local/share` (PLAT-202).
func XDGDataHome(lookup func(string) (string, bool)) (string, bool) {
	if v, ok := envPath(lookup, "XDG_DATA_HOME"); ok {
		return v, true
	}
	if h, ok := envPath(lookup, "HOME"); ok {
		return filepath.Join(h, ".local", "share"), true
	}
	return "", false
}

// ErrConcurrentModification: the file changed between reading it and replacing it (twice in a row for the rewrite helpers).
var ErrConcurrentModification = errors.New("the file was changed by someone else while it was being rewritten")

// ErrDanglingSymlink: the path is a symbolic link whose target does not exist. It is never replaced by a regular file.
var ErrDanglingSymlink = errors.New("the path is a dangling symbolic link")

// beforeRenameHook is called (with the target path) right before the final check and rename of WriteAtomicChecked. Tests only.
var beforeRenameHook func(path string)

// WriteAtomic writes data to a temporary file next to path, then renames it over path (creating the folder). The
// temporary file is created with mode and synced (the Rust version set the mode afterwards and did not sync: PLAT-204,
// PLAT-205, deliberate small hardening). A failed rename removes the temporary file.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	return WriteAtomicChecked(path, data, mode, nil)
}

// WriteAtomicChecked is WriteAtomic with a check that runs right before the rename: when it returns an error the
// temporary file is removed and that error is returned (nothing replaced).
func WriteAtomicChecked(path string, data []byte, mode os.FileMode, check func() error) error {
	dir := filepath.Dir(path)
	if dir == "" || dir == path {
		return errors.New("no parent folder")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	tmp := filepath.Join(dir, "."+filepath.Base(path)+".tmp-"+strconv.Itoa(os.Getpid()))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", tmp, err)
	}
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Chmod(mode)
	}
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot write %s: %w", tmp, werr)
	}
	if beforeRenameHook != nil {
		beforeRenameHook(path)
	}
	if check != nil {
		if err := check(); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	return nil
}

// fileState is what is compared to notice that a file was changed by someone else: existence, identity (device + inode,
// through os.SameFile), size and modification time.
type fileState struct {
	exists bool
	info   os.FileInfo
}

func (a fileState) same(b fileState) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return os.SameFile(a.info, b.info) && a.info.Size() == b.info.Size() && a.info.ModTime().Equal(b.info.ModTime())
}

func stateOf(path string) (fileState, error) {
	st, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fileState{}, nil
	}
	if err != nil {
		return fileState{}, err
	}
	return fileState{exists: true, info: st}, nil
}

// textFile is a text file read together with what is needed to write it back in the same shape.
type textFile struct {
	Target string // the real file (symbolic links resolved)
	Text   string // "" when the file does not exist
	CRLF   bool   // most line ends are CRLF: written back that way
	Mode   os.FileMode
	state  fileState
}

// resolveForWrite is the file a write must replace: a symbolic link (dotfile managers) is followed so the link itself stays;
// a link whose target is missing is refused (ErrDanglingSymlink) because replacing it would silently turn it into a
// regular file.
func resolveForWrite(path string) (string, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", fmt.Errorf("cannot inspect %s: %w", path, err)
	}
	if st.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	r, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s: %w", path, ErrDanglingSymlink)
	}
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %w", path, err)
	}
	return r, nil
}

// readTextFile reads path (a missing file is not an error: empty text, default mode 0644).
func readTextFile(path string) (textFile, error) {
	target, err := resolveForWrite(path)
	if err != nil {
		return textFile{}, err
	}
	f, err := os.Open(target)
	if errors.Is(err, fs.ErrNotExist) {
		return textFile{Target: target, Mode: 0o644}, nil
	}
	if err != nil {
		return textFile{}, fmt.Errorf("cannot read %s: %w", path, err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return textFile{}, fmt.Errorf("cannot read %s: %w", path, err)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return textFile{}, fmt.Errorf("cannot read %s: %w", path, err)
	}
	text := string(b)
	crlf, nl := strings.Count(text, "\r\n"), strings.Count(text, "\n")
	return textFile{Target: target, Text: text, CRLF: nl > 0 && crlf*2 > nl, Mode: st.Mode().Perm(), state: fileState{exists: true, info: st}}, nil
}

// normalized is the text the line functions work on: "\n" line ends, one trailing "\n" ("" when empty).
func (t textFile) normalized() string {
	lines := splitLines(t.Text)
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// rewriteTextFile applies transform to the file `path` and replaces it atomically, keeping the file mode and the line-end
// style (CRLF stays CRLF; a mixed file follows its majority) and writing THROUGH a symbolic link. Just before the rename the
// file is compared (identity, size, modification time) with what was read: when it changed, the read-transform-write is
// repeated once, then ErrConcurrentModification is returned and nothing is replaced. transform gets "\n" text and returns
// "\n" text; an unchanged result writes nothing.
func rewriteTextFile(path string, transform func(old string) string) error {
	for attempt := 0; attempt < 2; attempt++ {
		tf, err := readTextFile(path)
		if err != nil {
			return err
		}
		old := tf.normalized()
		nu := transform(old)
		if nu == old {
			return nil
		}
		if tf.CRLF {
			nu = strings.ReplaceAll(nu, "\n", "\r\n")
		}
		err = WriteAtomicChecked(tf.Target, []byte(nu), tf.Mode, func() error {
			cur, err := stateOf(tf.Target)
			if err != nil {
				return fmt.Errorf("cannot inspect %s: %w", tf.Target, err)
			}
			if !cur.same(tf.state) {
				return fmt.Errorf("%s: %w", tf.Target, ErrConcurrentModification)
			}
			return nil
		})
		if errors.Is(err, ErrConcurrentModification) {
			continue
		}
		return err
	}
	return fmt.Errorf("%s: %w", path, ErrConcurrentModification)
}

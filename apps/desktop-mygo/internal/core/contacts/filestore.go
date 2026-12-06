package contacts

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/platform"
)

// FileName is the book's file name inside the application data folder.
const FileName = "contacts.csv"

// FileContactsRepository stores the book in one file. Failed reads never become an empty address book; writes
// replace a sibling temporary file. (Rust: dringg-app-ui platform/contacts_file.rs.)
type FileContactsRepository struct {
	path      string
	available bool
}

// NewFileContactsRepository stores the book at path.
func NewFileContactsRepository(path string) *FileContactsRepository {
	return &FileContactsRepository{path: path, available: true}
}

// NewFileContactsRepositoryForIdentity is Rust's FileContactsRepository::for_identity(identity, base): the book is
// identity.DataDirectory(base)/FileName, or the unavailable repository when there is no base (ok is false). No
// filesystem access happens until the model loads.
func NewFileContactsRepositoryForIdentity(identity platform.AppIdentity, dataBase string, ok bool) *FileContactsRepository {
	if !ok {
		return NewUnavailableFileContactsRepository()
	}
	return NewFileContactsRepository(filepath.Join(identity.DataDirectory(dataBase), FileName))
}

// NewUnavailableFileContactsRepository is the Rust for_identity(.., base: None) case: the application data folder
// is unavailable, so every load and save fails.
func NewUnavailableFileContactsRepository() *FileContactsRepository {
	return &FileContactsRepository{}
}

// Path is the file, or a Storage error when the data folder is unavailable.
func (r *FileContactsRepository) Path() (string, error) {
	if !r.available {
		return "", storageError("The application data folder is unavailable.")
	}
	return r.path, nil
}

// Load implements ContactsRepository. A missing file is an empty book; anything else unreadable is an error.
func (r *FileContactsRepository) Load() ([]Contact, error) {
	path, err := r.Path()
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Contact{}, nil
		}
		return nil, ioError(err)
	}
	defer file.Close()
	text, err := readBounded(file, MaxStorageBytes)
	if err != nil {
		return nil, err
	}
	return DecodeStorage(text)
}

// Save implements ContactsRepository.
func (r *FileContactsRepository) Save(contacts []Contact) error {
	text := EncodeStorage(contacts)
	if len(text) > MaxStorageBytes {
		return plainError(KindTooLarge)
	}
	path, err := r.Path()
	if err != nil {
		return err
	}
	if err := writeAtomic(path, []byte(text)); err != nil {
		return ioError(err)
	}
	return nil
}

// ioError is Rust's storage_error(io::Error): the OS error text, without the operation and path Go adds.
func ioError(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	return storageError(err.Error())
}

func readBounded(r io.Reader, limit int) (string, error) {
	// the limit also bounds files that grow after they have been opened
	raw, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return "", ioError(err)
	}
	if len(raw) > limit {
		return "", plainError(KindTooLarge)
	}
	if !utf8.Valid(raw) {
		return "", storageError("The contacts file must use UTF-8 text.")
	}
	return string(raw), nil
}

// ReadCSV reads a user-selected CSV file (at most MaxImportBytes, UTF-8).
func ReadCSV(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", ioError(err)
	}
	defer file.Close()
	return readBounded(file, MaxImportBytes)
}

// WriteCSV writes an export file atomically. It refuses the app's own data file (protectedPath, when given,
// and any file that starts with the storage header), which would discard the persistent identities.
func WriteCSV(path, text string, protectedPath *string) error {
	const refusal = "Choose an export file outside the app's contacts data file."
	if protectedPath != nil {
		target, err := resolveForCompare(path)
		if err != nil {
			return ioError(err)
		}
		protected, err := resolveForCompare(*protectedPath)
		if err != nil {
			return ioError(err)
		}
		if target.sameAs(protected) {
			return storageError(refusal)
		}
	}
	// An export selected over the app's own data file would discard the persistent UUIDs.
	// Inspecting the target also covers aliases/symlinks to the same file.
	file, err := os.Open(path)
	switch {
	case err == nil:
		prefix, rerr := io.ReadAll(io.LimitReader(file, int64(len(StorageHeader))))
		file.Close()
		if rerr != nil {
			return ioError(rerr)
		}
		if bytes.Equal(prefix, []byte(StorageHeader)) {
			return storageError(refusal)
		}
	case errors.Is(err, fs.ErrNotExist):
	default:
		return ioError(err)
	}
	if err := writeAtomic(path, []byte(text)); err != nil {
		return ioError(err)
	}
	return nil
}

// resolved is a path split into its deepest existing ancestor (symbolic links followed, ".." applied physically)
// and the not yet existing remainder.
type resolved struct {
	ancestor string
	info     os.FileInfo // Stat of ancestor
	suffix   []string    // names below ancestor; never "." or ".."
}

func (r resolved) String() string { return filepath.Join(append([]string{r.ancestor}, r.suffix...)...) }

// sameAs compares in two steps, so it is as strong as Rust's canonicalize on every volume: the existing ancestors
// must be the same file (os.SameFile follows hard links, symlinks and the volume's own case rules), and then the
// remaining names must be equal, folding case when the volume ignores it.
func (r resolved) sameAs(o resolved) bool {
	if !os.SameFile(r.info, o.info) || len(r.suffix) != len(o.suffix) {
		return false
	}
	if len(r.suffix) == 0 {
		return true
	}
	fold := volumeIgnoresCase(r.ancestor)
	for i := range r.suffix {
		if r.suffix[i] == o.suffix[i] || fold && strings.EqualFold(r.suffix[i], o.suffix[i]) {
			continue
		}
		return false
	}
	return true
}

// volumeIgnoresCase probes dir's volume: some component of dir, spelled with swapped case, must name the same
// file. Without a letter to swap (or an answer), the platform default applies (macOS and Windows volumes are
// case-insensitive by default, as is common practice; other systems are case-sensitive).
func volumeIgnoresCase(dir string) bool {
	vol := filepath.VolumeName(dir)
	parts := strings.Split(dir[len(vol):], string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		swapped := swapCase(parts[i])
		if swapped == parts[i] {
			continue
		}
		probe := append(append([]string(nil), parts[:i]...), swapped)
		probe = append(probe, parts[i+1:]...)
		original, err := os.Stat(dir)
		if err != nil {
			break
		}
		other, err := os.Stat(vol + strings.Join(probe, string(filepath.Separator)))
		switch {
		case err == nil:
			return os.SameFile(original, other)
		case errors.Is(err, fs.ErrNotExist):
			return false
		}
	}
	return runtime.GOOS == "darwin" || runtime.GOOS == "windows"
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		if u := unicode.ToUpper(r); u != r {
			return u
		}
		return unicode.ToLower(r)
	}, s)
}

// resolveForCompare is Rust's resolved_path: resolve the deepest existing ancestor (the protected file or folder
// may not have been created yet). The path is never cleaned lexically: ".." applies to the physical parent of
// the folder before it, which may differ from the lexical one after a symbolic link.
func resolveForCompare(path string) (resolved, error) {
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return resolved{}, err
		}
		path = cwd + string(filepath.Separator) + path
	}
	vol := filepath.VolumeName(path)
	var names []string // "." and empty elements carry no meaning; ".." is kept for the OS to apply
	for _, p := range strings.FieldsFunc(path[len(vol):], func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) }) {
		if p != "." {
			names = append(names, p)
		}
	}
	rootSep := vol + string(filepath.Separator)
	for keep := len(names); ; keep-- {
		candidate := rootSep + strings.Join(names[:keep], string(filepath.Separator))
		real, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			info, err := os.Stat(real)
			if err == nil {
				return resolved{ancestor: real, info: info, suffix: names[keep:]}, nil
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return resolved{}, err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return resolved{}, err
		}
		// Not found: peel the last name off (a missing ".." cannot be peeled, as in Rust).
		if keep == 0 || names[keep-1] == ".." {
			return resolved{}, fs.ErrNotExist
		}
	}
}

// resolvedPath is the resolved path as one string.
func resolvedPath(path string) (string, error) {
	r, err := resolveForCompare(path)
	if err != nil {
		return "", err
	}
	return r.String(), nil
}

// writeAtomic writes bytes to a new 0600 sibling temporary file, syncs it and renames it over path; a failure
// leaves no temporary file behind.
func writeAtomic(path string, data []byte) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	var temp string
	var file *os.File
	// Rust draws the sequence from a process-wide atomic; a per-call counter plus the O_EXCL retry gives the
	// same name pattern and collision safety without global mutable state.
	for seq := 0; ; seq++ {
		temp = filepath.Join(parent, fmt.Sprintf(".dringg-contacts-%d-%d.tmp", os.Getpid(), seq))
		f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			file = f
			break
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return err
	}
	err := func() error {
		if _, err := file.Write(data); err != nil {
			file.Close()
			return err
		}
		if err := file.Sync(); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		return os.Rename(temp, path)
	}()
	if err != nil {
		os.Remove(temp)
	}
	return err
}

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
	"unicode/utf8"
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

// NewUnavailableFileContactsRepository is the Rust for_identity(.., base: None) case: the application data folder
// is unavailable, so every load and save fails. The caller resolves identity.data_directory(base)/FileName itself
// (AppIdentity is not part of this package) and uses NewFileContactsRepository when a base exists.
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
		target, err := resolvedPath(path)
		if err != nil {
			return ioError(err)
		}
		protected, err := resolvedPath(*protectedPath)
		if err != nil {
			return ioError(err)
		}
		same := target == protected
		if runtime.GOOS == "windows" {
			same = asciiEqualFold(target, protected)
		}
		if same {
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

// resolvedPath resolves existing ancestors too: the protected file/directory may not have been created yet.
func resolvedPath(path string) (string, error) {
	ancestor := path
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		ancestor = filepath.Join(cwd, path)
	}
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", err
		}
		missing = append(missing, filepath.Base(ancestor))
		ancestor = parent
	}
}

// writeAtomic writes bytes to a new 0600 sibling temporary file, syncs it and renames it over path; a failure
// leaves no temporary file behind.
func writeAtomic(path string, data []byte) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o777); err != nil {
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

package contacts

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// caseInsensitive reports whether dir's volume ignores case, by looking up dir under a differently-cased name.
func caseInsensitive(t *testing.T, dir string) bool {
	t.Helper()
	swapped := filepath.Join(filepath.Dir(dir), strings.ToUpper(filepath.Base(dir)))
	if swapped == dir {
		swapped = filepath.Join(filepath.Dir(dir), strings.ToLower(filepath.Base(dir)))
	}
	a, err := os.Stat(dir)
	ok(t, err)
	b, err := os.Stat(swapped)
	return err == nil && os.SameFile(a, b)
}

func skipIfCaseSensitive(t *testing.T, dir string) {
	t.Helper()
	if !caseInsensitive(t, dir) {
		t.Skip("case-sensitive volume: different casings are different files, nothing to protect")
	}
}

// realDir makes <tmp>/real with an all-lowercase name that has a distinct upper-case form.
func realDir(t *testing.T) (root, real string) {
	t.Helper()
	root = must(filepath.EvalSymlinks(t.TempDir()))
	real = filepath.Join(root, "real")
	ok(t, os.Mkdir(real, 0o700))
	return root, real
}

func expectRefusedAndUntouched(t *testing.T, target, book string, want string) {
	t.Helper()
	err := WriteCSV(target, "name,address\r\n", &book)
	if err == nil || !IsKind(err, KindStorage) || !strings.Contains(err.Error(), "outside the app's contacts data file") {
		t.Errorf("WriteCSV(%q) over %q: %v", target, book, err)
	}
	if want != "" {
		if got := string(must(os.ReadFile(book))); got != want {
			t.Errorf("book modified: %q", got)
		}
	}
}

// new (review MAJOR-1): a different casing of the private book is the same file on case-insensitive volumes.
func TestExportRefusesDifferentCasingOfThePrivateBook(t *testing.T) {
	root, real := realDir(t)
	skipIfCaseSensitive(t, real)
	book := filepath.Join(real, "contacts.csv")
	ok(t, os.WriteFile(book, []byte("damaged"), 0o600))
	expectRefusedAndUntouched(t, filepath.Join(root, "REAL", "CONTACTS.CSV"), book, "damaged")
	expectRefusedAndUntouched(t, filepath.Join(root, "REAL", "contacts.csv"), book, "damaged")
	expectRefusedAndUntouched(t, filepath.Join(root, "real", "CONTACTS.CSV"), book, "damaged")
	// and the other way round: the protected path is spelled differently
	upper := filepath.Join(root, "REAL", "CONTACTS.CSV")
	expectRefusedAndUntouched(t, book, upper, "damaged")
}

// new (review MAJOR-1): the book does not exist yet; only the casing of the parent and of the name differ.
func TestExportRefusesDifferentCasingOfAMissingBook(t *testing.T) {
	root, real := realDir(t)
	skipIfCaseSensitive(t, real)
	book := filepath.Join(real, "contacts.csv")
	expectRefusedAndUntouched(t, filepath.Join(root, "REAL", "CONTACTS.CSV"), book, "")
	expectRefusedAndUntouched(t, filepath.Join(root, "real", "Contacts.csv"), book, "")
	if _, err := os.Stat(book); err == nil {
		t.Error("the book must not have been created")
	}
	// a genuinely different name in the same folder is still allowed
	ok(t, WriteCSV(filepath.Join(root, "REAL", "export.csv"), "name,address\r\n", &book))
}

// new (review MAJOR-1): a symlinked directory is the same folder.
func TestExportRefusesBookThroughSymlinkedDirectory(t *testing.T) {
	root, real := realDir(t)
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	book := filepath.Join(real, "contacts.csv")
	expectRefusedAndUntouched(t, filepath.Join(link, "contacts.csv"), book, "") // missing book
	ok(t, os.WriteFile(book, []byte("damaged"), 0o600))
	expectRefusedAndUntouched(t, filepath.Join(link, "contacts.csv"), book, "damaged") // existing book
	expectRefusedAndUntouched(t, book, filepath.Join(link, "contacts.csv"), "damaged")
	if runtime.GOOS != "windows" {
		// differently cased too, when the volume allows it
		if caseInsensitive(t, real) {
			expectRefusedAndUntouched(t, filepath.Join(link, "CONTACTS.CSV"), book, "damaged")
		}
	}
}

// new (review MINOR-2): ".." after a symlink is resolved physically (as Rust canonicalize does), not lexically.
func TestExportResolvesDotDotAfterSymlinkPhysically(t *testing.T) {
	root, real := realDir(t)
	sub := filepath.Join(real, "sub")
	ok(t, os.Mkdir(sub, 0o700))
	link := filepath.Join(root, "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	book := filepath.Join(real, "new.csv") // protected, missing
	// root/link/../new.csv is real/new.csv physically; lexically it would be root/new.csv
	target := link + string(filepath.Separator) + ".." + string(filepath.Separator) + "new.csv"
	expectRefusedAndUntouched(t, target, book, "")
	if _, err := os.Stat(book); err == nil {
		t.Error("the protected book must not have been created")
	}
	if _, err := os.Stat(filepath.Join(root, "new.csv")); err == nil {
		t.Error("nothing may be written at the lexical location")
	}
	// the physical meaning is also what is written when the path is not protected
	other := filepath.Join(real, "other.csv")
	ok(t, WriteCSV(link+string(filepath.Separator)+".."+string(filepath.Separator)+"export.csv", "name,address\r\n", &other))
	if _, err := os.Stat(filepath.Join(real, "export.csv")); err != nil {
		t.Errorf("export not written at the physical location: %v", err)
	}
}

// new: for_identity builds <base>/<data folder>/contacts.csv, or the unavailable repository without a base.
func TestFileRepositoryForIdentity(t *testing.T) {
	base := t.TempDir()
	identity := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.dev"))
	repo := NewFileContactsRepositoryForIdentity(identity, base, true)
	want := filepath.Join(base, "DringgPhoneDesktop.dev", FileName)
	if got, err := repo.Path(); err != nil || got != want {
		t.Errorf("path %q %v, want %q", got, err, want)
	}
	if _, err := os.Stat(filepath.Dir(want)); err == nil {
		t.Error("no filesystem access before the model loads")
	}
	if got, err := repo.Load(); err != nil || len(got) != 0 {
		t.Errorf("load: %v %v", got, err)
	}
	model := NewContactsModel(repo, &SequentialIDs{})
	ok(t, model.Load())
	must(model.Create(fileDraft("Alice")))
	if _, err := os.Stat(want); err != nil {
		t.Errorf("book not written under the identity folder: %v", err)
	}
	none := NewFileContactsRepositoryForIdentity(identity, "", false)
	if _, err := none.Load(); !IsKind(err, KindStorage) || !strings.Contains(err.Error(), "data folder is unavailable") {
		t.Errorf("unavailable load: %v", err)
	}
	if none.Save(nil) == nil {
		t.Error("unavailable save should fail")
	}
}

// new: I/O errors keep the OS error text only. This differs from Rust on purpose (Rust prints the io::Error with
// its "(os error N)" suffix): the file name, the operation and the number never reach the user-facing message.
func TestIOErrorsDoNotLeakThePath(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "very-private-name", FileName)
	if _, err := ReadCSV(secret); err == nil || strings.Contains(err.Error(), "very-private-name") || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "os error") {
		t.Errorf("read error leaks: %v", err)
	}
	ok(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o600))
	// a regular file in place of a folder: MkdirAll fails on the path
	err := NewFileContactsRepository(filepath.Join(dir, "file", "sub", FileName)).Save(nil)
	if err == nil || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), "sub") {
		t.Errorf("save error leaks: %v", err)
	}
	if err := WriteCSV(filepath.Join(dir, "file", "x.csv"), "", nil); err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("write error leaks: %v", err)
	}
}

// new: the committed fixtures are the repository's fixtures, and the Go ones are used by the tests.
func TestFixturesMatchRepositoryFixtures(t *testing.T) {
	const repoDir = "../../../../../tests/fixtures/contacts"
	if _, err := os.Stat(repoDir); err != nil {
		t.Skipf("repository fixtures not present (%v)", err)
	}
	for _, name := range []string{"portable.csv", "malformed.csv"} {
		mine := must(os.ReadFile(filepath.Join("testdata", name)))
		theirs := must(os.ReadFile(filepath.Join(repoDir, name)))
		if !bytes.Equal(mine, theirs) {
			t.Errorf("testdata/%s differs from tests/fixtures/contacts/%s", name, name)
		}
	}
}

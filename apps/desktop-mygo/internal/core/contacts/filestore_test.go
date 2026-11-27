package contacts

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fileDraft(name string) ContactDraft {
	return ContactDraft{Name: name, Address: "1001", Notes: "Line one\nLine two"}
}

func dirEntries(t *testing.T, dir string) int {
	t.Helper()
	return len(must(os.ReadDir(dir)))
}

// UI-190. Rust: platform/contacts_file.rs::create_edit_delete_survive_restart_with_stable_identity
func TestCreateEditDeleteSurviveRestartWithStableIdentity(t *testing.T) {
	dir := t.TempDir()
	repo := NewFileContactsRepository(filepath.Join(dir, FileName))
	ids := &SequentialIDs{}
	model := NewContactsModel(repo, ids)
	ok(t, model.Load())
	contact := must(model.Create(fileDraft("Alice")))
	created := NewContactsModel(repo, ids)
	ok(t, created.Load())
	if got := created.Contacts(); len(got) != 1 || got[0].ID != contact.ID || got[0].Name != "Alice" {
		t.Fatalf("create did not survive restart: %+v", got)
	}
	must(model.Update(contact.ID, fileDraft("Alice Martin")))
	reopened := NewContactsModel(repo, ids)
	ok(t, reopened.Load())
	if reopened.Contacts()[0].ID != contact.ID {
		t.Error("identity changed")
	}
	if reopened.Contacts()[0].Name != "Alice Martin" {
		t.Errorf("name %q", reopened.Contacts()[0].Name)
	}
	ok(t, reopened.Delete(contact.ID))
	if len(must(repo.Load())) != 0 {
		t.Error("book should be empty")
	}
	deleted := NewContactsModel(repo, ids)
	ok(t, deleted.Load())
	if len(deleted.Contacts()) != 0 {
		t.Fatal("delete did not survive restart")
	}
	if n := dirEntries(t, dir); n != 1 {
		t.Errorf("%d entries, want 1", n)
	}
}

// UI-189. Rust: platform/contacts_file.rs::corrupt_data_is_not_silently_overwritten
func TestCorruptDataIsNotSilentlyOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	ok(t, os.WriteFile(path, []byte("corrupted address book"), 0o600))
	model := NewContactsModel(NewFileContactsRepository(path), &SequentialIDs{})
	if model.Load() == nil {
		t.Error("load should fail")
	}
	if _, err := model.Create(fileDraft("Alice")); err == nil {
		t.Error("create should fail")
	}
	if got := string(must(os.ReadFile(path))); got != "corrupted address book" {
		t.Errorf("file overwritten: %q", got)
	}
}

// Rust: platform/contacts_file.rs::exports_replace_only_interchange_files_and_preserve_book
func TestExportsReplaceOnlyInterchangeFilesAndPreserveBook(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	repo := NewFileContactsRepository(path)
	ok(t, repo.Save(nil))
	original := must(os.ReadFile(path))
	if WriteCSV(path, "name,address\r\nAlice,1001\r\n", nil) == nil {
		t.Error("export over the book must fail (header sniffing)")
	}
	if got := must(os.ReadFile(path)); string(got) != string(original) {
		t.Error("book modified")
	}
	export := filepath.Join(dir, "export.csv")
	ok(t, WriteCSV(export, "name,address\r\nAlice,1001\r\n", &path))
	ok(t, WriteCSV(export, "name,address\r\nBob,1002\r\n", &path))
	if !strings.Contains(must(ReadCSV(export)), "Bob") {
		t.Error("export not replaced")
	}
}

// Rust: platform/contacts_file.rs::export_cannot_replace_even_a_missing_or_corrupt_private_book
func TestExportCannotReplaceEvenAMissingOrCorruptPrivateBook(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "not-created", FileName)
	if WriteCSV(path, "name,address\r\n", &path) == nil {
		t.Error("export over the protected path must fail")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("file must not have been created")
	}
	ok(t, os.Mkdir(filepath.Dir(path), 0o700))
	ok(t, os.WriteFile(path, []byte("damaged"), 0o600))
	if WriteCSV(path, "name,address\r\n", &path) == nil {
		t.Error("export over the protected path must fail")
	}
	if got := string(must(os.ReadFile(path))); got != "damaged" {
		t.Errorf("file modified: %q", got)
	}
}

// UI-189. Rust: platform/contacts_file.rs::bounded_reads_and_failed_replace_do_not_leave_temporary_files
func TestBoundedReadsAndFailedReplaceDoNotLeaveTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.csv")
	ok(t, os.WriteFile(path, []byte(strings.Repeat("x", MaxImportBytes+1)), 0o600))
	if _, err := ReadCSV(path); !IsKind(err, KindTooLarge) {
		t.Errorf("got %v", err)
	}
	target := filepath.Join(dir, "directory")
	ok(t, os.Mkdir(target, 0o700))
	if writeAtomic(target, []byte("data")) == nil {
		t.Error("replacing a directory must fail")
	}
	if n := dirEntries(t, dir); n != 2 {
		t.Errorf("%d entries, want 2", n)
	}
}

// UI-189. Rust: platform/contacts_file.rs::missing_data_directory_reports_failure
func TestMissingDataDirectoryReportsFailure(t *testing.T) {
	repo := NewUnavailableFileContactsRepository()
	if _, err := repo.Load(); err == nil {
		t.Error("load should fail")
	}
	if repo.Save(nil) == nil {
		t.Error("save should fail")
	}
}

// new (no Rust test): a missing file is an empty book; non-UTF-8 and oversize files are errors; 0600 temp+rename.
func TestFileStoreEdgeCases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", FileName)
	repo := NewFileContactsRepository(path)
	if got, err := repo.Load(); err != nil || len(got) != 0 {
		t.Errorf("missing file: %v %v", got, err)
	}
	ok(t, repo.Save(nil)) // creates the folder
	if got := string(must(os.ReadFile(path))); got != "# dringg-contacts 1\nid,name,address,email,notes\r\n" {
		t.Errorf("empty book bytes %q", got)
	}
	if info := must(os.Stat(path)); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	ok(t, os.WriteFile(path, []byte("# dringg-contacts 1\nid,name\xff"), 0o600))
	if _, err := repo.Load(); !IsKind(err, KindStorage) || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("non-UTF-8: %v", err)
	}
	ok(t, os.WriteFile(path, []byte(strings.Repeat("x", MaxStorageBytes+1)), 0o600))
	if _, err := repo.Load(); !IsKind(err, KindTooLarge) {
		t.Errorf("oversize: %v", err)
	}
	if n := dirEntries(t, filepath.Dir(path)); n != 1 {
		t.Errorf("%d entries (leftover temp file?)", n)
	}
	// reading a missing import file is an error, unlike the book
	if _, err := ReadCSV(filepath.Join(dir, "nope.csv")); !IsKind(err, KindStorage) {
		t.Errorf("missing import: %v", err)
	}
	// a relative path whose ancestors do not exist resolves against the cwd
	if p, err := resolvedPath(filepath.Join("no", "such", "file.csv")); err != nil || !filepath.IsAbs(p) {
		t.Errorf("resolvedPath: %q %v", p, err)
	}
}

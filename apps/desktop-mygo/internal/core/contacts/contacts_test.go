package contacts

import (
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// testRepository is the Rust test double: failing load/save switches.
type testRepository struct {
	mu       sync.Mutex
	data     []Contact
	failLoad atomic.Bool
	failSave atomic.Bool
}

func (r *testRepository) Load() ([]Contact, error) {
	if r.failLoad.Load() {
		return nil, storageError("unreadable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.data), nil
}

func (r *testRepository) Save(contacts []Contact) error {
	if r.failSave.Load() {
		return storageError("disk full")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data = slices.Clone(contacts)
	return nil
}

func newModel(t *testing.T) (*ContactsModel, *testRepository) {
	t.Helper()
	repository := &testRepository{}
	model := NewContactsModel(repository, &SequentialIDs{})
	if err := model.Load(); err != nil {
		t.Fatal(err)
	}
	return model, repository
}

func draft(name, address string) ContactDraft { return ContactDraft{Name: name, Address: address} }

// must returns v or panics with err (a panic fails the running test with a stack trace).
func must[T any](v T, err error) T {
	if err != nil {
		panic("unexpected error: " + err.Error())
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func wantKind(t *testing.T, err error, kind ErrorKind, context ...any) {
	t.Helper()
	if !IsKind(err, kind) {
		t.Errorf("%v: got error %v, want kind %d", context, err, kind)
	}
}

func eqContacts(t *testing.T, got, want []Contact) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("contacts differ:\n got %+v\nwant %+v", got, want)
	}
}

// Rust: contacts.rs::crud_normalizes_and_persists_stable_identities
// Parity: CORE-108, CORE-109, CORE-110, CORE-112.
func TestCrudNormalizesAndPersistsStableIdentities(t *testing.T) {
	model, repository := newModel(t)
	z := must(model.Create(draft(" Zoe ", "+33 (1) 23-45")))
	a := must(model.Create(draft("Alice", "sip:Alice@example.org")))
	if z.Address != "+3312345" {
		t.Errorf("address %q", z.Address)
	}
	if model.Contacts()[0].ID != a.ID {
		t.Error("Alice should sort first")
	}
	edited := must(model.Update(z.ID, draft("Aardvark", "600")))
	if edited.ID != z.ID {
		t.Error("identity changed")
	}
	if model.Contacts()[0].ID != z.ID {
		t.Error("Aardvark should sort first")
	}
	ok(t, model.Delete(a.ID))
	eqContacts(t, must(repository.Load()), []Contact{edited})
	ok(t, model.Load())
	eqContacts(t, model.Contacts(), []Contact{edited})
	wantKind(t, model.Delete(a.ID), KindNotFound)
	_, err := model.Update(a.ID, draft("Missing", "601"))
	wantKind(t, err, KindNotFound)
}

// Rust: contacts.rs::search_is_case_insensitive_and_matches_formatted_numbers
// Parity: CORE-113.
func TestSearchIsCaseInsensitiveAndMatchesFormattedNumbers(t *testing.T) {
	model, _ := newModel(t)
	d := draft("Élodie", "+33 1 23")
	d.Email = "hello@example.org"
	d.Notes = "Support équipe"
	must(model.Create(d))
	for _, query := range []string{"éLO", "EXAMPLE", "équipe", "+33 (1) 23", " "} {
		if n := len(model.Search(query)); n != 1 {
			t.Errorf("%q: %d matches", query, n)
		}
	}
	if len(model.Search("no match")) != 0 {
		t.Error("expected no match")
	}
}

// Rust: contacts.rs::duplicate_destinations_normalize_phone_but_preserve_sip_user_case
// Parity: CORE-107, CORE-109.
func TestDuplicateDestinationsNormalizePhoneButPreserveSipUserCase(t *testing.T) {
	model, _ := newModel(t)
	original := must(model.Create(draft("Alice", "SIP:Alice@EXAMPLE.org")))
	_, err := model.Create(draft("Same", "sip:Alice@example.org"))
	wantKind(t, err, KindDuplicateAddress)
	_, err = model.Create(draft("Same", "Alice@example.org"))
	wantKind(t, err, KindDuplicateAddress)
	must(model.Create(draft("Other user", "sip:alice@example.org")))
	must(model.Update(original.ID, draft("Renamed", "sip:Alice@example.org")))
	must(model.Create(draft("Phone", "+33 (1) 23")))
	_, err = model.Create(draft("Same phone", "tel:+33123"))
	wantKind(t, err, KindDuplicateAddress)
}

// Rust: contacts.rs::csv_round_trip_keeps_unicode_commas_quotes_and_multiline_notes
// Parity: CORE-120.
func TestCsvRoundTripKeepsUnicodeCommasQuotesAndMultilineNotes(t *testing.T) {
	source, _ := newModel(t)
	d := draft("Élodie, \"Support\"", "sip:Élodie@example.org")
	d.Email = "elodie@example.org"
	d.Notes = "line 1\r\nline 2, \"quoted\"\nlast\tfield"
	expected := must(source.Create(d))
	csv := must(source.ExportCSV())
	if !strings.HasPrefix(csv, "name,address,email,notes\r\n") {
		t.Errorf("header: %q", csv)
	}
	// exact bytes: every field quoted, quotes doubled, CRLF terminators, embedded CR/LF literal
	wantCSV := "name,address,email,notes\r\n" +
		"\"Élodie, \"\"Support\"\"\",\"sip:Élodie@example.org\",\"elodie@example.org\",\"line 1\r\nline 2, \"\"quoted\"\"\nlast\tfield\"\r\n"
	if csv != wantCSV {
		t.Errorf("export bytes:\n got %q\nwant %q", csv, wantCSV)
	}
	target, _ := newModel(t)
	if s := must(target.ImportCSV("\xef\xbb\xbf" + csv)); s != (ImportSummary{Imported: 1}) {
		t.Errorf("summary %+v", s)
	}
	if DraftOf(target.Contacts()[0]) != DraftOf(expected) {
		t.Errorf("round trip: %+v vs %+v", target.Contacts()[0], expected)
	}
	if s := must(target.ImportCSV(csv)); s != (ImportSummary{Skipped: 1}) {
		t.Errorf("summary %+v", s)
	}
	eqContacts(t, must(DecodeStorage(EncodeStorage(source.Contacts()))), source.Contacts())
	// the storage bytes are pinned too
	wantStorage := "# dringg-contacts 1\nid,name,address,email,notes\r\n" + expected.ID.String() + "," + strings.TrimPrefix(wantCSV, "name,address,email,notes\r\n")
	if got := EncodeStorage(source.Contacts()); got != wantStorage {
		t.Errorf("storage bytes:\n got %q\nwant %q", got, wantStorage)
	}
}

// Rust: contacts.rs::import_accepts_aliases_reordered_columns_and_ignores_unknown_columns
// Parity: CORE-115.
func TestImportAcceptsAliasesReorderedColumnsAndIgnoresUnknownColumns(t *testing.T) {
	model, _ := newModel(t)
	summary := must(model.ImportCSV("\xef\xbb\xbfnotes,Phone,Name,Company\r\n\"two\nlines\",(555) 123,Alice,Work\r\n,sip:b@example.org,Bob,Else\r\n"))
	if summary.Imported != 2 {
		t.Errorf("summary %+v", summary)
	}
	if got := model.Contacts()[0].Address; got != "555123" {
		t.Errorf("address %q", got)
	}
	if got := model.Contacts()[0].Notes; got != "two\nlines" {
		t.Errorf("notes %q", got)
	}
}

// Rust: contacts.rs::malformed_import_never_partially_saves
// Parity: CORE-116, CORE-119.
func TestMalformedImportNeverPartiallySaves(t *testing.T) {
	model, repository := newModel(t)
	must(model.Create(draft("Existing", "600")))
	before := model.Contacts()
	for _, csv := range []string{
		"", "name\nAlice", "address\n600", "name,name,address\nA,B,600",
		"name,address,phone\nA,601,602", "name,address\nAlice,601\nBob,", "name,address\nAlice,601\nBob",
		"name,address\nAlice,601\n\"Bob,602", "name,address\nAli\"ce,601", "name,address\n\"Alice\"oops,601",
		"name,address\nAlice,601\nBob,602,extra", "name,address\nAlice,601\nBob,\"602\nInjected\"",
		"name,address\nAlice,601\nBob,\x00",
	} {
		if _, err := model.ImportCSV(csv); err == nil {
			t.Errorf("%q: expected an error", csv)
		}
		eqContacts(t, model.Contacts(), before)
		eqContacts(t, must(repository.Load()), before)
	}
}

// Rust: contacts.rs::importing_duplicates_counts_existing_and_same_file_rows
// Parity: CORE-117.
func TestImportingDuplicatesCountsExistingAndSameFileRows(t *testing.T) {
	model, _ := newModel(t)
	must(model.Create(draft("Keep this name", "600")))
	summary := must(model.ImportCSV("name,address\nOther,600\nFirst,601\nSecond,601\n"))
	if summary != (ImportSummary{Imported: 1, Skipped: 2}) {
		t.Errorf("summary %+v", summary)
	}
	has := func(name string) bool {
		return slices.ContainsFunc(model.Contacts(), func(c Contact) bool { return c.Name == name })
	}
	if !has("Keep this name") || !has("First") {
		t.Error("existing and first rows must be kept")
	}
	if s := must(model.ImportCSV("name,address\r\n")); s != (ImportSummary{}) {
		t.Errorf("summary %+v", s)
	}
}

// Rust: contacts.rs::failed_persistence_rolls_back_create_update_delete_and_import
// Parity: CORE-108, CORE-123.
func TestFailedPersistenceRollsBackCreateUpdateDeleteAndImport(t *testing.T) {
	model, repository := newModel(t)
	existing := must(model.Create(draft("Existing", "600")))
	repository.failSave.Store(true)
	if _, err := model.Create(draft("New", "601")); err == nil {
		t.Error("create should fail")
	}
	if _, err := model.Update(existing.ID, draft("Renamed", "602")); err == nil {
		t.Error("update should fail")
	}
	if err := model.Delete(existing.ID); err == nil {
		t.Error("delete should fail")
	}
	if _, err := model.ImportCSV("name,address\nImported,603"); err == nil {
		t.Error("import should fail")
	}
	eqContacts(t, model.Contacts(), []Contact{existing})
	eqContacts(t, must(repository.Load()), model.Contacts())
}

// Rust: contacts.rs::unreadable_or_invalid_repository_blocks_writes_until_recovered
// Parity: CORE-108, CORE-111.
func TestUnreadableOrInvalidRepositoryBlocksWritesUntilRecovered(t *testing.T) {
	model, repository := newModel(t)
	existing := must(model.Create(draft("Existing", "600")))
	repository.failLoad.Store(true)
	if model.Load() == nil {
		t.Error("load should fail")
	}
	if model.Loaded() {
		t.Error("must not be loaded")
	}
	eqContacts(t, model.Contacts(), []Contact{existing})
	_, err := model.Create(draft("New", "601"))
	wantKind(t, err, KindNotLoaded)
	_, err = model.Update(existing.ID, draft("Edit", "601"))
	wantKind(t, err, KindNotLoaded)
	wantKind(t, model.Delete(existing.ID), KindNotLoaded)
	_, err = model.ImportCSV("name,address\nNew,601")
	wantKind(t, err, KindNotLoaded)
	_, err = model.ExportCSV()
	wantKind(t, err, KindNotLoaded)
	repository.failLoad.Store(false)
	ok(t, model.Load())
	if !model.Loaded() {
		t.Error("must be loaded")
	}
	repository.mu.Lock()
	repository.data = append(repository.data, existing)
	repository.mu.Unlock()
	if model.Load() == nil {
		t.Error("duplicated identity should fail")
	}
	if model.Loaded() {
		t.Error("must not be loaded")
	}
}

// Rust: contacts.rs::invalid_saved_files_are_never_read_as_an_empty_address_book
// Parity: CORE-114, CORE-121.
func TestInvalidSavedFilesAreNeverReadAsAnEmptyAddressBook(t *testing.T) {
	model, _ := newModel(t)
	must(model.Create(draft("Alice", "600")))
	valid := EncodeStorage(model.Contacts())
	trimmed := strings.TrimSuffix(valid, "\n")
	lastLine := strings.TrimSuffix(trimmed[strings.LastIndex(trimmed, "\n")+1:], "\r") // str::lines().last()
	for _, text := range []string{
		"",
		strings.ReplaceAll(valid, "contacts 1", "contacts 2"),
		strings.ReplaceAll(valid, "id,name", "key,name"),
		strings.ReplaceAll(valid, model.Contacts()[0].ID.String(), "invalid"),
		valid + lastLine,
	} {
		if _, err := DecodeStorage(text); err == nil {
			t.Errorf("%q: expected an error", text)
		}
	}
	empty := must(DecodeStorage(EncodeStorage(nil)))
	if len(empty) != 0 {
		t.Errorf("empty book: %v", empty)
	}
}

// Rust: contacts.rs::rejects_invalid_fields_and_limits_before_saving
// Parity: CORE-103, CORE-104, CORE-105, CORE-118.
func TestRejectsInvalidFieldsAndLimitsBeforeSaving(t *testing.T) {
	model, _ := newModel(t)
	check := func(d ContactDraft, kind ErrorKind) {
		t.Helper()
		_, err := model.Create(d)
		wantKind(t, err, kind, d)
	}
	check(draft(" ", "600"), KindInvalidName)
	check(draft("A\nB", "600"), KindInvalidName)
	check(draft("Valid", " "), KindInvalidAddress)
	check(draft("Valid", "sip:a@x\nInjected:header"), KindInvalidAddress)
	check(draft("Valid", "sip:a b@x"), KindInvalidAddress)
	d := draft("Valid", "600")
	d.Email = "a b@x"
	check(d, KindInvalidEmail)
	d = draft("Valid", "600")
	d.Notes = strings.Repeat("x", 4097)
	check(d, KindInvalidNotes)
	_, err := model.ImportCSV(strings.Repeat("x", MaxImportBytes+1))
	wantKind(t, err, KindTooLarge)
	csv := "name,address\n" + strings.Repeat("A,600\n", MaxContacts+1)
	_, err = model.ImportCSV(csv)
	wantKind(t, err, KindTooManyContacts)
	if len(model.Contacts()) != 0 {
		t.Error("nothing may be saved")
	}
}

// Rust: contacts.rs::restarted_id_generator_does_not_reuse_saved_identity
// Parity: CORE-124.
func TestRestartedIdGeneratorDoesNotReuseSavedIdentity(t *testing.T) {
	initial, repository := newModel(t)
	first := must(initial.Create(draft("First", "600")))
	restarted := NewContactsModel(repository, &SequentialIDs{})
	ok(t, restarted.Load())
	second := must(restarted.Create(draft("Second", "601")))
	if first.ID == second.ID {
		t.Error("identity reused")
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	return string(must(os.ReadFile("testdata/" + name)))
}

// Rust: contacts.rs::portable_fixture_matches_mobile_interchange_contract
// Parity: CORE-126.
func TestPortableFixtureMatchesMobileInterchangeContract(t *testing.T) {
	model, _ := newModel(t)
	csv := fixture(t, "portable.csv")
	if s := must(model.ImportCSV(csv)); s != (ImportSummary{Imported: 3}) {
		t.Errorf("summary %+v", s)
	}
	i := slices.IndexFunc(model.Contacts(), func(c Contact) bool { return c.Name == "Élodie, support" })
	if i < 0 {
		t.Fatal("Élodie missing")
	}
	elodie := model.Contacts()[i]
	if elodie.Address != "+33123456789" {
		t.Errorf("address %q", elodie.Address)
	}
	if elodie.Notes != "First line\nSecond line with \"quotes\"" {
		t.Errorf("notes %q", elodie.Notes)
	}
	if s := must(model.ImportCSV(csv)); s != (ImportSummary{Skipped: 3}) {
		t.Errorf("summary %+v", s)
	}
	before := model.Contacts()
	if _, err := model.ImportCSV(fixture(t, "malformed.csv")); err == nil {
		t.Error("malformed fixture must fail")
	}
	eqContacts(t, model.Contacts(), before)
}

// new (no Rust test): the in-memory repository and error type plumbing.
func TestMemoryRepositoryAndErrorValues(t *testing.T) {
	repository := &MemoryContactsRepository{}
	model := NewContactsModel(repository, &SequentialIDs{})
	ok(t, model.Load())
	c := must(model.Create(draft("A", "600")))
	eqContacts(t, must(repository.Load()), []Contact{c})
	var err error = ContactsError{Kind: KindCsv, Row: 3, Detail: "x"}
	if err.Error() != "CSV record 3: x" || err != (ContactsError{Kind: KindCsv, Row: 3, Detail: "x"}) {
		t.Errorf("csv error %v", err)
	}
	if errors.Is(err, os.ErrNotExist) || IsKind(errors.New("other"), KindCsv) || IsKind(nil, KindCsv) {
		t.Error("kind plumbing")
	}
	for kind, want := range map[ErrorKind]string{
		KindStorage:         "Could not access contacts: d",
		KindInvalidStorage:  "The saved contacts file is invalid: d",
		KindTooManyContacts: "The address book can contain at most 10,000 contacts.",
	} {
		if got := (ContactsError{Kind: kind, Detail: "d"}).Error(); got != want {
			t.Errorf("%d: %q", kind, got)
		}
	}
}

// new (no Rust test): Uuid text form and parsing (the Rust tests of Uuid live in domain/ids.rs).
func TestUuidTextAndParsing(t *testing.T) {
	u := Uuid{0xA0, 0, 0, 1, 0xff, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 0xab}
	s := u.String()
	if s != "a0000001-ff02-0304-0506-0708090a0bab" {
		t.Fatalf("string %q", s)
	}
	for _, in := range []string{s, strings.ToUpper(s), strings.ReplaceAll(s, "-", "")} {
		if got, ok := ParseUuid(in); !ok || got != u {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "invalid", s[:35], s + "0", strings.Replace(s, "-", "x", 1), "a0000001-ff02-0304-0506-0708090a0baz", "a0000001ff0203040506-0708090a0bab"} {
		if _, ok := ParseUuid(in); ok {
			t.Errorf("%q should not parse", in)
		}
	}
	ids := &SequentialIDs{}
	if a, b := ids.NewUUID().String(), ids.NewUUID().String(); a != "00000000-0000-0000-0000-0000a0000001" || b != "00000000-0000-0000-0000-0000a0000002" {
		t.Errorf("sequential ids %q %q", a, b)
	}
}

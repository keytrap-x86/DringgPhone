// Package contacts ports dringg-app-core's contacts module: the local address book (validation, transactional
// CRUD, search) and its lossless UTF-8 CSV interchange, plus the app's own storage format
// ("# dringg-contacts 1" + CSV with ids) and the GUI-independent file store of dringg-app-ui.
//
// A ContactsModel is not safe for concurrent use: callers run model operations on one serial queue (as in Rust,
// where every method takes &mut self). Persistence is supplied through ContactsRepository.
package contacts

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	MaxImportBytes  = 5 * 1024 * 1024
	MaxStorageBytes = 8 * 1024 * 1024
	MaxContacts     = 10_000
	StorageHeader   = "# dringg-contacts 1\n"
)

// Contact is a saved contact.
type Contact struct {
	ID      Uuid
	Name    string
	Address string
	Email   string
	Notes   string
}

// ContactDraft is the editable part of a contact.
type ContactDraft struct {
	Name    string
	Address string
	Email   string
	Notes   string
}

// DraftOf is Rust's ContactDraft::from(&Contact).
func DraftOf(c Contact) ContactDraft {
	return ContactDraft{Name: c.Name, Address: c.Address, Email: c.Email, Notes: c.Notes}
}

// ErrorKind enumerates the Rust ContactsError variants.
type ErrorKind int

const (
	KindNotLoaded ErrorKind = iota
	KindInvalidName
	KindInvalidAddress
	KindInvalidEmail
	KindInvalidNotes
	KindDuplicateAddress
	KindNotFound
	KindTooManyContacts
	KindTooLarge
	KindCsv            // Row, Detail
	KindStorage        // Detail
	KindInvalidStorage // Detail
)

// ContactsError is the Rust ContactsError enum as a comparable value (==, as with PartialEq in Rust).
// Row is only used by KindCsv, Detail by KindCsv, KindStorage and KindInvalidStorage.
type ContactsError struct {
	Kind   ErrorKind
	Row    int
	Detail string
}

// Error implements error with the exact Rust Display texts.
func (e ContactsError) Error() string {
	switch e.Kind {
	case KindNotLoaded:
		return "Load contacts successfully before making changes."
	case KindInvalidName:
		return "Enter a name of at most 256 UTF-8 bytes without control characters."
	case KindInvalidAddress:
		return "Enter a phone number or SIP address of at most 1024 UTF-8 bytes without whitespace or control characters."
	case KindInvalidEmail:
		return "Email must be at most 320 UTF-8 bytes without whitespace or control characters."
	case KindInvalidNotes:
		return "Notes must be at most 4096 UTF-8 bytes without control characters other than line breaks or tabs."
	case KindDuplicateAddress:
		return "A contact with this number or SIP address already exists."
	case KindNotFound:
		return "This contact no longer exists."
	case KindTooManyContacts:
		return "The address book can contain at most 10,000 contacts."
	case KindTooLarge:
		return "Contact data exceeds the 5 MiB CSV size limit."
	case KindCsv:
		return fmt.Sprintf("CSV record %d: %s", e.Row, e.Detail)
	case KindStorage:
		return "Could not access contacts: " + e.Detail
	case KindInvalidStorage:
		return "The saved contacts file is invalid: " + e.Detail
	}
	return fmt.Sprintf("ContactsError(%d)", int(e.Kind))
}

// KindOf returns the kind of a ContactsError (and false for nil or any other error).
func KindOf(err error) (ErrorKind, bool) {
	if e, ok := err.(ContactsError); ok {
		return e.Kind, true
	}
	return 0, false
}

// IsKind reports whether err is a ContactsError of the given kind.
func IsKind(err error, kind ErrorKind) bool {
	k, ok := KindOf(err)
	return ok && k == kind
}

func plainError(kind ErrorKind) error  { return ContactsError{Kind: kind} }
func storageError(detail string) error { return ContactsError{Kind: KindStorage, Detail: detail} }
func invalidStorageError(detail string) error {
	return ContactsError{Kind: KindInvalidStorage, Detail: detail}
}
func csvError(row int, detail string) error {
	return ContactsError{Kind: KindCsv, Row: row, Detail: detail}
}

// ContactsRepository: a Save must either persist the entire list or leave the previous data intact.
// Errors returned should be ContactsError values.
type ContactsRepository interface {
	Load() ([]Contact, error)
	Save(contacts []Contact) error
}

// MemoryContactsRepository keeps the book in memory; safe for concurrent use.
type MemoryContactsRepository struct {
	mu   sync.Mutex
	data []Contact
}

// Load implements ContactsRepository.
func (m *MemoryContactsRepository) Load() ([]Contact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Contact(nil), m.data...), nil
}

// Save implements ContactsRepository.
func (m *MemoryContactsRepository) Save(contacts []Contact) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = append([]Contact(nil), contacts...)
	return nil
}

// ImportSummary counts the rows of an import.
type ImportSummary struct {
	Imported int
	Skipped  int
}

// searchKey holds pre-normalized lowercase copies of a Contact's searchable fields,
// aligned 1:1 with ContactsModel.contacts.
type searchKey struct {
	name    string
	address string
	email   string
	notes   string
}

// ContactsModel is the address book.
type ContactsModel struct {
	repository ContactsRepository
	ids        IDGenerator
	contacts   []Contact
	searchKeys []searchKey
	loaded     bool
}

// NewContactsModel builds an empty, not yet loaded model.
func NewContactsModel(repository ContactsRepository, ids IDGenerator) *ContactsModel {
	return &ContactsModel{repository: repository, ids: ids}
}

// Load: a failed reload keeps the previous snapshot visible but disables writes until a successful retry.
func (m *ContactsModel) Load() error {
	m.loaded = false
	contacts, err := m.repository.Load()
	if err != nil {
		return err
	}
	if err := validateBook(contacts); err != nil {
		return err
	}
	// copy: the repository may hand out its internal slice, which sorting must not reorder
	m.contacts = append([]Contact(nil), contacts...)
	m.sort()
	m.loaded = true
	return nil
}

// Loaded reports whether the last Load succeeded.
func (m *ContactsModel) Loaded() bool { return m.loaded }

// Contacts returns a copy of the current (sorted) snapshot.
func (m *ContactsModel) Contacts() []Contact { return append([]Contact(nil), m.contacts...) }

// Search is a case-insensitive substring search in every visible field, with telephone-format matching too.
func (m *ContactsModel) Search(query string) []Contact {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		out := make([]Contact, len(m.contacts))
		copy(out, m.contacts)
		return out
	}
	query = rustToLower(trimmed)
	number := sanitisePaste(query)
	checkNumber := number != "" && number != query
	out := []Contact{}
	for i, k := range m.searchKeys {
		if strings.Contains(k.name, query) ||
			strings.Contains(k.address, query) ||
			strings.Contains(k.email, query) ||
			strings.Contains(k.notes, query) ||
			(checkNumber && strings.Contains(k.address, number)) {
			out = append(out, m.contacts[i])
		}
	}
	return out
}

// Create validates and adds a contact.
func (m *ContactsModel) Create(draft ContactDraft) (Contact, error) {
	if err := m.requireLoaded(); err != nil {
		return Contact{}, err
	}
	draft, err := validateDraft(draft)
	if err != nil {
		return Contact{}, err
	}
	if err := m.ensureUnique(draft.Address, nil); err != nil {
		return Contact{}, err
	}
	id, err := m.freshID(m.contacts)
	if err != nil {
		return Contact{}, err
	}
	contact := fromDraft(id, draft)
	contacts := append(append([]Contact(nil), m.contacts...), contact)
	if err := m.commit(contacts); err != nil {
		return Contact{}, err
	}
	return contact, nil
}

// Update replaces the fields of an existing contact (the identity is kept).
func (m *ContactsModel) Update(id Uuid, draft ContactDraft) (Contact, error) {
	if err := m.requireLoaded(); err != nil {
		return Contact{}, err
	}
	index := m.indexOf(id)
	if index < 0 {
		return Contact{}, plainError(KindNotFound)
	}
	draft, err := validateDraft(draft)
	if err != nil {
		return Contact{}, err
	}
	if err := m.ensureUnique(draft.Address, &id); err != nil {
		return Contact{}, err
	}
	contact := fromDraft(id, draft)
	contacts := append([]Contact(nil), m.contacts...)
	contacts[index] = contact
	if err := m.commit(contacts); err != nil {
		return Contact{}, err
	}
	return contact, nil
}

// Delete removes a contact.
func (m *ContactsModel) Delete(id Uuid) error {
	if err := m.requireLoaded(); err != nil {
		return err
	}
	contacts := append([]Contact(nil), m.contacts...)
	index := -1
	for i, c := range contacts {
		if c.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return plainError(KindNotFound)
	}
	contacts = append(contacts[:index], contacts[index+1:]...)
	return m.commit(contacts)
}

// ImportCSV validates the entire file before changing anything. Existing destinations win; duplicates are counted.
func (m *ContactsModel) ImportCSV(text string) (ImportSummary, error) {
	if err := m.requireLoaded(); err != nil {
		return ImportSummary{}, err
	}
	if len(text) > MaxImportBytes {
		return ImportSummary{}, plainError(KindTooLarge)
	}
	drafts, err := parseImport(text)
	if err != nil {
		return ImportSummary{}, err
	}
	contacts := append([]Contact(nil), m.contacts...)
	addresses := make(map[string]struct{}, len(contacts)+len(drafts))
	takenIDs := make(map[Uuid]struct{}, len(contacts)+len(drafts))
	for _, c := range contacts {
		addresses[addressKey(c.Address)] = struct{}{}
		takenIDs[c.ID] = struct{}{}
	}
	var summary ImportSummary
	for _, draft := range drafts {
		key := addressKey(draft.Address)
		if _, dup := addresses[key]; dup {
			summary.Skipped++
			continue
		}
		addresses[key] = struct{}{}
		id, err := m.freshIDWithSet(takenIDs)
		if err != nil {
			return ImportSummary{}, err
		}
		contacts = append(contacts, fromDraft(id, draft))
		summary.Imported++
	}
	if summary.Imported > 0 {
		if err := m.commit(contacts); err != nil {
			return ImportSummary{}, err
		}
	}
	return summary, nil
}

// ExportCSV writes the interchange CSV (no ids).
func (m *ContactsModel) ExportCSV() (string, error) {
	if err := m.requireLoaded(); err != nil {
		return "", err
	}
	return csvForContacts(m.contacts, false), nil
}

func (m *ContactsModel) requireLoaded() error {
	if m.loaded {
		return nil
	}
	return plainError(KindNotLoaded)
}

func (m *ContactsModel) indexOf(id Uuid) int {
	for i, c := range m.contacts {
		if c.ID == id {
			return i
		}
	}
	return -1
}

func (m *ContactsModel) ensureUnique(address string, except *Uuid) error {
	key := addressKey(address)
	for _, c := range m.contacts {
		if (except == nil || c.ID != *except) && addressKey(c.Address) == key {
			return plainError(KindDuplicateAddress)
		}
	}
	return nil
}

func (m *ContactsModel) freshID(contacts []Contact) (Uuid, error) {
	taken := make(map[Uuid]struct{}, len(contacts))
	for _, c := range contacts {
		taken[c.ID] = struct{}{}
	}
	return m.freshIDWithSet(taken)
}

func (m *ContactsModel) freshIDWithSet(taken map[Uuid]struct{}) (Uuid, error) {
	// Deterministic test generators may restart while their repository survives.
	for i := 0; i <= MaxContacts; i++ {
		id := m.ids.NewUUID()
		if _, exists := taken[id]; !exists {
			taken[id] = struct{}{}
			return id, nil
		}
	}
	return Uuid{}, storageError("Could not allocate a unique contact identity.")
}

func (m *ContactsModel) commit(contacts []Contact) error {
	if err := validateBook(contacts); err != nil {
		return err
	}
	if err := m.repository.Save(contacts); err != nil {
		return err
	}
	m.contacts = contacts
	m.sort()
	return nil
}

// sort orders by (lowercase name, address, id), like sort_by_cached_key, and rebuilds searchKeys in the same order.
func (m *ContactsModel) sort() {
	type keyed struct {
		key searchKey
		c   Contact
	}
	keys := make([]keyed, len(m.contacts))
	for i, c := range m.contacts {
		keys[i] = keyed{
			key: searchKey{
				name:    rustToLower(c.Name),
				address: rustToLower(c.Address),
				email:   rustToLower(c.Email),
				notes:   rustToLower(c.Notes),
			},
			c: c,
		}
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.key.name != b.key.name {
			return a.key.name < b.key.name
		}
		if a.c.Address != b.c.Address {
			return a.c.Address < b.c.Address
		}
		return a.c.ID.Compare(b.c.ID) < 0
	})
	m.searchKeys = make([]searchKey, len(keys))
	for i := range keys {
		m.contacts[i] = keys[i].c
		m.searchKeys[i] = keys[i].key
	}
}

func fromDraft(id Uuid, d ContactDraft) Contact {
	return Contact{ID: id, Name: d.Name, Address: d.Address, Email: d.Email, Notes: d.Notes}
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateDraft(d ContactDraft) (ContactDraft, error) {
	d.Name = strings.TrimSpace(d.Name)
	d.Address = strings.TrimSpace(d.Address)
	d.Email = strings.TrimSpace(d.Email)
	// A Rust &str cannot hold invalid UTF-8, so the port must not accept it either.
	if !utf8.ValidString(d.Name) {
		return d, plainError(KindInvalidName)
	}
	if !utf8.ValidString(d.Address) {
		return d, plainError(KindInvalidAddress)
	}
	if !utf8.ValidString(d.Email) {
		return d, plainError(KindInvalidEmail)
	}
	if !utf8.ValidString(d.Notes) {
		return d, plainError(KindInvalidNotes)
	}
	if d.Name == "" || len(d.Name) > 256 || hasControl(d.Name) {
		return d, plainError(KindInvalidName)
	}
	// Reject injected line breaks, rather than silently joining them into a different destination.
	if d.Address == "" || len(d.Address) > 1024 || hasControl(d.Address) {
		return d, plainError(KindInvalidAddress)
	}
	d.Address = sanitisePaste(d.Address)
	for _, r := range d.Address {
		if unicode.IsSpace(r) || r == '<' || r == '>' || r == '"' {
			return d, plainError(KindInvalidAddress)
		}
	}
	if len(d.Email) > 320 {
		return d, plainError(KindInvalidEmail)
	}
	for _, r := range d.Email {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return d, plainError(KindInvalidEmail)
		}
	}
	if len(d.Notes) > 4096 {
		return d, plainError(KindInvalidNotes)
	}
	for _, r := range d.Notes {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return d, plainError(KindInvalidNotes)
		}
	}
	return d, nil
}

// addressKey: SIP user parts are case-sensitive; only the scheme and host are case-insensitive.
func addressKey(address string) string {
	normalized := sanitisePaste(address)
	scheme, rest := "", normalized
	if i := strings.IndexByte(normalized, ':'); i >= 0 {
		if s := normalized[:i]; asciiEqualFold(s, "sip") || asciiEqualFold(s, "sips") {
			scheme, rest = asciiLower(s), normalized[i+1:]
		}
	}
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		user, hostAndParams := rest[:i], rest[i+1:]
		hostEnd := len(hostAndParams)
		if j := strings.IndexAny(hostAndParams, ";?"); j >= 0 {
			hostEnd = j
		}
		prefix := scheme
		if scheme == "" {
			prefix = "sip"
		}
		return prefix + ":" + user + "@" + asciiLower(hostAndParams[:hostEnd]) + hostAndParams[hostEnd:]
	} else if scheme != "" {
		return scheme + ":" + rest
	}
	if len(normalized) >= 4 && asciiEqualFold(normalized[:4], "tel:") {
		return sanitisePaste(normalized[4:])
	}
	return normalized
}

func validateBook(contacts []Contact) error {
	if len(contacts) > MaxContacts {
		return plainError(KindTooManyContacts)
	}
	ids := make(map[Uuid]struct{}, len(contacts))
	addresses := make(map[string]struct{}, len(contacts))
	for _, c := range contacts {
		valid, err := validateDraft(DraftOf(c))
		if err != nil {
			return err
		}
		if valid != DraftOf(c) {
			return invalidStorageError("Contact fields are not normalized.")
		}
		if _, dup := ids[c.ID]; dup {
			return invalidStorageError("Duplicate contact identity.")
		}
		ids[c.ID] = struct{}{}
		key := addressKey(c.Address)
		if _, dup := addresses[key]; dup {
			return plainError(KindDuplicateAddress)
		}
		addresses[key] = struct{}{}
	}
	if csvByteLen(contacts, false) > MaxImportBytes {
		return plainError(KindTooLarge)
	}
	return nil
}

// csvByteLen computes len(csvForContacts(contacts, includeIDs)) without allocating the CSV string.
func csvByteLen(contacts []Contact, includeIDs bool) int {
	n := len("name,address,email,notes\r\n")
	if includeIDs {
		n = len("id,name,address,email,notes\r\n")
	}
	for _, c := range contacts {
		if includeIDs {
			n += 36 + 1 // canonical UUID + ','
		}
		// 4 quoted fields: 4*2 quotes + 3 commas + "\r\n" = 13 bytes plus field bytes and doubled '"'
		n += 13 + len(c.Name) + len(c.Address) + len(c.Email) + len(c.Notes) +
			strings.Count(c.Name, `"`) + strings.Count(c.Address, `"`) +
			strings.Count(c.Email, `"`) + strings.Count(c.Notes, `"`)
	}
	return n
}

// EncodeStorage: storage uses a version marker and identities; the interchange CSV intentionally contains no
// internal IDs.
func EncodeStorage(contacts []Contact) string {
	return StorageHeader + csvForContacts(contacts, true)
}

// DecodeStorage parses the app's own file. Anything unexpected is an error: never an empty address book.
func DecodeStorage(text string) ([]Contact, error) {
	if len(text) > MaxStorageBytes {
		return nil, plainError(KindTooLarge)
	}
	csv, ok := strings.CutPrefix(text, StorageHeader)
	if !ok {
		return nil, invalidStorageError("Missing or unsupported version.")
	}
	rows, err := parseCSV(csv, MaxContacts+1)
	if err != nil {
		return nil, err
	}
	want := [...]string{"id", "name", "address", "email", "notes"}
	if len(rows) == 0 || len(rows[0]) != len(want) {
		return nil, invalidStorageError("Unexpected columns.")
	}
	for i, w := range want {
		if rows[0][i] != w {
			return nil, invalidStorageError("Unexpected columns.")
		}
	}
	contacts := []Contact{}
	for _, row := range rows[1:] {
		if len(row) != 5 {
			return nil, invalidStorageError("Unexpected field count.")
		}
		id, ok := ParseUuid(row[0])
		if !ok {
			return nil, invalidStorageError("Invalid contact identity.")
		}
		contacts = append(contacts, Contact{ID: id, Name: row[1], Address: row[2], Email: row[3], Notes: row[4]})
	}
	if err := validateBook(contacts); err != nil {
		return nil, err
	}
	return contacts, nil
}

func csvForContacts(contacts []Contact, includeIDs bool) string {
	var b strings.Builder
	if includeIDs {
		b.WriteString("id,name,address,email,notes\r\n")
	} else {
		b.WriteString("name,address,email,notes\r\n")
	}
	for _, c := range contacts {
		if includeIDs {
			b.WriteString(c.ID.String())
			b.WriteByte(',')
		}
		for i, field := range [...]string{c.Name, c.Address, c.Email, c.Notes} {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('"')
			for _, r := range field {
				if r == '"' {
					b.WriteByte('"')
				}
				b.WriteRune(r)
			}
			b.WriteByte('"')
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

func parseImport(text string) ([]ContactDraft, error) {
	text, _ = strings.CutPrefix(text, "\ufeff")
	rows, err := parseCSV(text, MaxContacts+1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, csvError(1, "The file is empty; a header with name and address columns is required.")
	}
	header := rows[0]
	columns := make([]string, len(header))
	for i, h := range header {
		switch s := asciiLower(strings.TrimSpace(h)); s {
		case "phone", "number", "phone number", "sip", "sip address":
			columns[i] = "address"
		default:
			columns[i] = s
		}
	}
	seen := map[string]struct{}{}
	for _, c := range columns {
		if _, dup := seen[c]; c == "" || dup {
			return nil, csvError(1, "Column names must be nonempty and unique.")
		}
		seen[c] = struct{}{}
	}
	position := func(name string) int {
		for i, c := range columns {
			if c == name {
				return i
			}
		}
		return -1
	}
	name := position("name")
	if name < 0 {
		return nil, csvError(1, "Missing name column.")
	}
	address := position("address")
	if address < 0 {
		return nil, csvError(1, "Missing address (or phone/number) column.")
	}
	email, notes := position("email"), position("notes")
	drafts := []ContactDraft{}
	for index := 1; index < len(rows); index++ {
		row := rows[index]
		if len(row) != len(columns) {
			return nil, csvError(index+1, "The number of fields does not match the header.")
		}
		draft := ContactDraft{Name: row[name], Address: row[address]}
		if email >= 0 {
			draft.Email = row[email]
		}
		if notes >= 0 {
			draft.Notes = row[notes]
		}
		draft, err := validateDraft(draft)
		if err != nil {
			return nil, csvError(index+1, err.Error())
		}
		drafts = append(drafts, draft)
	}
	return drafts, nil
}

// parseCSV is a strict RFC-style comma-separated record parser. Embedded CR/LF and escaped quotes survive exactly.
// (Invalid UTF-8 bytes, impossible in a Rust &str, decode to U+FFFD.)
func parseCSV(text string, maxRows int) ([][]string, error) {
	rows := [][]string{}
	row := []string{}
	var field strings.Builder
	quoted, closedQuote, started := false, false, false
	for i := 0; i < len(text); {
		ch, n := utf8.DecodeRuneInString(text[i:])
		i += n
		if ch == 0 {
			return nil, csvError(len(rows)+1, "NUL characters are not allowed.")
		}
		if quoted {
			if ch == '"' {
				if i < len(text) && text[i] == '"' {
					i++
					field.WriteByte('"')
				} else {
					quoted = false
					closedQuote = true
				}
			} else {
				field.WriteRune(ch)
			}
			continue
		}
		switch {
		case ch == '"' && !started && field.Len() == 0:
			quoted = true
			started = true
		case ch == '"':
			return nil, csvError(len(rows)+1, "Unexpected quote in an unquoted field.")
		case ch == ',':
			row = append(row, field.String())
			field.Reset()
			if len(row) >= 64 {
				return nil, csvError(len(rows)+1, "At most 64 columns are supported.")
			}
			started, closedQuote = false, false
		case ch == '\r' || ch == '\n':
			if ch == '\r' && i < len(text) && text[i] == '\n' {
				i++
			}
			// Ignore physically blank lines, but never silently discard an explicit empty record.
			if started || len(row) > 0 || field.Len() > 0 {
				row = append(row, field.String())
				field.Reset()
				rows = append(rows, row)
				row = []string{}
				if len(rows) > maxRows {
					return nil, plainError(KindTooManyContacts)
				}
			}
			started, closedQuote = false, false
		case closedQuote:
			return nil, csvError(len(rows)+1, "Unexpected text after a closing quote.")
		default:
			field.WriteRune(ch)
			started = true
		}
	}
	if quoted {
		return nil, csvError(len(rows)+1, "Unclosed quoted field.")
	}
	if started || len(row) > 0 || field.Len() > 0 {
		row = append(row, field.String())
		rows = append(rows, row)
	}
	if len(rows) > maxRows {
		return nil, plainError(KindTooManyContacts)
	}
	return rows, nil
}

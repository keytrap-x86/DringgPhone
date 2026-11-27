package contacts

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// The expected outcomes below were derived by reading contacts.rs (parse_csv, parse_import, decode_storage,
// validate_draft, address_key) and dial.rs (sanitise_paste); there is no Rust test for them.

// new (no Rust test): nasty inputs for the strict CSV parser.
// Parity: CORE-119.
func TestNastyCsvParser(t *testing.T) {
	type want struct {
		rows   [][]string
		kind   ErrorKind
		row    int
		detail string
		failed bool
	}
	csvErr := func(row int, detail string) want { return want{failed: true, kind: KindCsv, row: row, detail: detail} }
	rows := func(r ...[]string) want { return want{rows: r} }
	r := func(f ...string) []string { return f }
	cases := []struct {
		name, in string
		want     want
	}{
		{"empty", "", rows()},
		{"only blank lines", "\n\r\n\r", rows()},
		{"explicit empty quoted record", `""`, rows(r(""))},
		{"two fields", `a,b`, rows(r("a", "b"))},
		{"trailing comma keeps an empty field", "a,\n", rows(r("a", ""))},
		{"lone comma", ",", rows(r("", ""))},
		{"embedded newline then CRLF", "\"a\nb\"\r\nc", rows(r("a\nb"), r("c"))},
		{"embedded CRLF preserved", "\"a\r\nb\"", rows(r("a\r\nb"))},
		{"escaped quote", `"a""b"`, rows(r(`a"b`))},
		{"only an escaped quote", `""""`, rows(r(`"`))},
		{"text after closing quote", `"a"b`, csvErr(1, "Unexpected text after a closing quote.")},
		{"space after closing quote", `"a" "b"`, csvErr(1, "Unexpected text after a closing quote.")},
		{"quote in unquoted field", `a"b`, csvErr(1, "Unexpected quote in an unquoted field.")},
		{"space before opening quote", `a, "b"`, csvErr(1, "Unexpected quote in an unquoted field.")},
		{"quote after a closed quote", `"a""`, csvErr(1, "Unclosed quoted field.")},
		{"unclosed quote", `"abc`, csvErr(1, "Unclosed quoted field.")},
		{"NUL", "a\x00", csvErr(1, "NUL characters are not allowed.")},
		{"NUL inside quotes", "\"a\x00\"", csvErr(1, "NUL characters are not allowed.")},
		{"NUL on the second record", "x\ny\x00", csvErr(2, "NUL characters are not allowed.")},
		{"64 columns accepted", strings.Repeat("a,", 63) + "a", rows(append(make([]string, 0, 64), strings.Split(strings.Repeat("a,", 63)+"a", ",")...))},
		{"65th comma rejected", strings.Repeat("a,", 64), csvErr(1, "At most 64 columns are supported.")},
		{"CR CR", "a\r\rb", rows(r("a"), r("b"))},
		{"final CR", "a\r", rows(r("a"))},
		{"many blank lines", "a\n\n\nb", rows(r("a"), r("b"))},
		{"BOM is data for parse_csv", "\xef\xbb\xbfa", rows(r("\xef\xbb\xbfa"))},
		{"quoted record per line", "\"a\"\n\"b\"", rows(r("a"), r("b"))},
		{"quote after a comma", `a,"b"`, rows(r("a", "b"))},
		{"very long field", strings.Repeat("é", 100000), rows(r(strings.Repeat("é", 100000)))},
	}
	// the BOM is written as an escape so the source stays readable
	for _, c := range cases {
		got, err := parseCSV(c.in, MaxContacts+1)
		if c.want.failed {
			ce, isCE := err.(ContactsError)
			if !isCE || ce.Kind != c.want.kind || ce.Row != c.want.row || ce.Detail != c.want.detail {
				t.Errorf("%s: got %v / %v, want %+v", c.name, got, err, c.want)
			}
			continue
		}
		if err != nil || !(len(got) == 0 && len(c.want.rows) == 0 || reflect.DeepEqual(got, c.want.rows)) {
			t.Errorf("%s: got %q / %v, want %q", c.name, got, err, c.want.rows)
		}
	}
	if _, err := parseCSV("a\nb\nc", 2); !IsKind(err, KindTooManyContacts) {
		t.Errorf("3 rows with max 2: %v", err)
	}
	if _, err := parseCSV("a\nb\nc", 1); !IsKind(err, KindTooManyContacts) {
		t.Errorf("3 rows with max 1: %v", err)
	}
	if got, err := parseCSV("a\nb", 2); err != nil || len(got) != 2 {
		t.Errorf("2 rows with max 2: %v %v", got, err)
	}
}

func bigName(n int) string { return strings.Repeat("n", n) }

// new (no Rust test): nasty inputs for ImportCSV; every failure leaves the book untouched.
// Parity: CORE-103, CORE-104, CORE-106, CORE-115, CORE-118.
func TestNastyImportCsv(t *testing.T) {
	const invalidName = "Enter a name of at most 256 UTF-8 bytes without control characters."
	const invalidAddress = "Enter a phone number or SIP address of at most 1024 UTF-8 bytes without whitespace or control characters."
	const invalidNotes = "Notes must be at most 4096 UTF-8 bytes without control characters other than line breaks or tabs."
	const mismatch = "The number of fields does not match the header."
	bom := "\xef\xbb\xbf"
	type outcome struct {
		summary ImportSummary
		err     string // "" = success; otherwise the exact error text
		kind    ErrorKind
	}
	okRes := func(imported, skipped int) outcome { return outcome{summary: ImportSummary{imported, skipped}} }
	csvFail := func(row int, detail string) outcome {
		return outcome{err: ContactsError{Kind: KindCsv, Row: row, Detail: detail}.Error(), kind: KindCsv}
	}
	cases := []struct {
		name, in string
		want     outcome
	}{
		{"empty file", "", csvFail(1, "The file is empty; a header with name and address columns is required.")},
		{"BOM only", bom, csvFail(1, "The file is empty; a header with name and address columns is required.")},
		{"header only", "name,address", okRes(0, 0)},
		{"header only CRLF", "name,address\r\n", okRes(0, 0)},
		{"BOM + header only", bom + "name,address\n", okRes(0, 0)},
		{"two BOMs: only one is stripped", bom + bom + "name,address\nA,600", csvFail(1, "Missing name column.")},
		{"header case and spaces", " NAME , Phone Number \nA,600", okRes(1, 0)},
		{"alias sip address", "name,SIP Address\nA,sip:a@x.org", okRes(1, 0)},
		{"duplicate header by case", "Name,name,address\nA,B,600", csvFail(1, "Column names must be nonempty and unique.")},
		{"duplicate through alias", "name,phone,number\nA,1,2", csvFail(1, "Column names must be nonempty and unique.")},
		{"empty column name", "name,,address\nA,B,600", csvFail(1, "Column names must be nonempty and unique.")},
		{"trailing comma header", "name,address,\nA,600,", csvFail(1, "Column names must be nonempty and unique.")},
		{"missing address", "name,email\nA,b", csvFail(1, "Missing address (or phone/number) column.")},
		{"empty quoted name", "name,address\n\"\",600", csvFail(2, invalidName)},
		{"name 256 bytes", "name,address\n" + bigName(256) + ",600", okRes(1, 0)},
		{"name 257 bytes", "name,address\n" + bigName(257) + ",600", csvFail(2, invalidName)},
		{"name 128 two-byte runes", "name,address\n" + strings.Repeat("é", 128) + ",600", okRes(1, 0)},
		{"name 129 two-byte runes", "name,address\n" + strings.Repeat("é", 129) + ",600", csvFail(2, invalidName)},
		{"newline in name", "name,address\n\"A\nB\",600", csvFail(2, invalidName)},
		{"tab in name", "name,address\n\"A\tB\",600", csvFail(2, invalidName)},
		{"address 1024 bytes", "name,address\nA," + strings.Repeat("a", 1024), okRes(1, 0)},
		{"address 1025 bytes", "name,address\nA," + strings.Repeat("a", 1025), csvFail(2, invalidAddress)},
		{"angle brackets in address", "name,address\nA,<600>", csvFail(2, invalidAddress)},
		{"inner space in a SIP address", "name,address\nA,sip:a b@x", csvFail(2, invalidAddress)},
		{"spaced number is normalized", "name,address\nA,\"6 00\"", okRes(1, 0)},
		{"notes 4096 bytes", "name,address,notes\nA,600," + strings.Repeat("x", 4096), okRes(1, 0)},
		{"notes 4097 bytes", "name,address,notes\nA,600," + strings.Repeat("x", 4097), csvFail(2, invalidNotes)},
		{"notes with CR LF TAB", "name,address,notes\nA,600,\"a\r\nb\tc\"", okRes(1, 0)},
		{"notes with bell", "name,address,notes\nA,600,\"a\x07b\"", csvFail(2, invalidNotes)},
		{"CR line endings", "name,address\rA,600\rB,601\r", okRes(2, 0)},
		{"short row", "name,address\nA", csvFail(2, mismatch)},
		{"row number counts records not lines", "name,address,notes\nA,600,\"x\ny\"\nB", csvFail(3, mismatch)},
		{"blank lines are not records", "name,address\n\nA,600\n\n", okRes(1, 0)},
		{"unclosed quote reports the record", "name,address\nA,\"600", csvFail(2, "Unclosed quoted field.")},
		{"duplicate within file via sip case", "name,address\nA,sip:u@HOST.org\nB,sip:u@host.ORG", okRes(1, 1)},
		{"tel prefix duplicates a number", "name,address\nA,600\nB,tel:600", okRes(1, 1)},
		{"too large", strings.Repeat("x", MaxImportBytes+1), outcome{err: ContactsError{Kind: KindTooLarge}.Error(), kind: KindTooLarge}},
	}
	for _, c := range cases {
		model, _ := newModel(t)
		before := model.Contacts()
		summary, err := model.ImportCSV(c.in)
		switch {
		case c.want.err == "" && err != nil:
			t.Errorf("%s: unexpected error %v", c.name, err)
		case c.want.err != "" && (err == nil || err.Error() != c.want.err || !IsKind(err, c.want.kind)):
			t.Errorf("%s: got %v, want %q", c.name, err, c.want.err)
		case err == nil && summary != c.want.summary:
			t.Errorf("%s: summary %+v, want %+v", c.name, summary, c.want.summary)
		}
		if err != nil {
			eqContacts(t, model.Contacts(), before)
		}
	}
	// the capacity boundary: exactly MaxContacts rows are fine, one more is TooManyContacts
	var b strings.Builder
	b.WriteString("name,address\n")
	for i := 0; i < MaxContacts; i++ {
		fmt.Fprintf(&b, "n,%d\n", 1000+i)
	}
	model, _ := newModel(t)
	if s, err := model.ImportCSV(b.String()); err != nil || s.Imported != MaxContacts {
		t.Errorf("%d rows: %+v %v", MaxContacts, s, err)
	}
	if _, err := model.ImportCSV("name,address\nx,1\n"); !IsKind(err, KindTooManyContacts) {
		t.Errorf("one more than the limit: %v", err)
	}
	if len(model.Contacts()) != MaxContacts {
		t.Errorf("contacts: %d", len(model.Contacts()))
	}
	if _, err := model.Create(draft("x", "1")); !IsKind(err, KindTooManyContacts) {
		t.Errorf("create at the limit: %v", err)
	}
}

// new (no Rust test): nasty inputs for DecodeStorage.
// Parity: CORE-114, CORE-121, CORE-122.
func TestNastyDecodeStorage(t *testing.T) {
	const h = "# dringg-contacts 1\n"
	const cols = "id,name,address,email,notes\r\n"
	id1, id2 := "00000000-0000-0000-0000-0000a0000001", "00000000-0000-0000-0000-0000a0000002"
	rec := func(id, name, addr string) string { return id + `,"` + name + `","` + addr + `","",""` + "\r\n" }
	storage := func(kind ErrorKind, detail string) ContactsError { return ContactsError{Kind: kind, Detail: detail} }
	cases := []struct {
		name, in string
		want     *ContactsError // nil = success
	}{
		{"empty file", "", &ContactsError{Kind: KindInvalidStorage, Detail: "Missing or unsupported version."}},
		{"BOM before the header", "\xef\xbb\xbf" + h + cols, &ContactsError{Kind: KindInvalidStorage, Detail: "Missing or unsupported version."}},
		{"CRLF after the version line", "# dringg-contacts 1\r\n" + cols, &ContactsError{Kind: KindInvalidStorage, Detail: "Missing or unsupported version."}},
		{"version line only", h, &ContactsError{Kind: KindInvalidStorage, Detail: "Unexpected columns."}},
		{"header only", h + cols, nil},
		{"LF terminated header", h + "id,name,address,email,notes\n", nil},
		{"extra column", h + "id,name,address,email,notes,x\r\n", &ContactsError{Kind: KindInvalidStorage, Detail: "Unexpected columns."}},
		{"columns in another order", h + "name,id,address,email,notes\r\n", &ContactsError{Kind: KindInvalidStorage, Detail: "Unexpected columns."}},
		{"four fields", h + cols + id1 + ",\"A\",\"600\",\"\"\r\n", &ContactsError{Kind: KindInvalidStorage, Detail: "Unexpected field count."}},
		{"bad identity", h + cols + rec("nope", "A", "600"), &ContactsError{Kind: KindInvalidStorage, Detail: "Invalid contact identity."}},
		{"upper-case identity", h + cols + rec(strings.ToUpper(id1), "A", "600"), nil},
		{"plain 32-digit identity", h + cols + rec(strings.ReplaceAll(id1, "-", ""), "A", "600"), nil},
		{"name not trimmed", h + cols + rec(id1, " A", "600"), &ContactsError{Kind: KindInvalidStorage, Detail: "Contact fields are not normalized."}},
		{"number not normalized", h + cols + rec(id1, "A", "(555) 123"), &ContactsError{Kind: KindInvalidStorage, Detail: "Contact fields are not normalized."}},
		{"empty name", h + cols + rec(id1, "", "600"), &ContactsError{Kind: KindInvalidName}},
		{"duplicate identity", h + cols + rec(id1, "A", "600") + rec(id1, "B", "601"), &ContactsError{Kind: KindInvalidStorage, Detail: "Duplicate contact identity."}},
		{"duplicate address", h + cols + rec(id1, "A", "600") + rec(id2, "B", "tel:600"), &ContactsError{Kind: KindDuplicateAddress}},
		{"unclosed quote", h + cols + id1 + ",\"A", &ContactsError{Kind: KindCsv, Row: 2, Detail: "Unclosed quoted field."}},
		{"too large", h + strings.Repeat("x", MaxStorageBytes), &ContactsError{Kind: KindTooLarge}},
	}
	_ = storage
	for _, c := range cases {
		got, err := DecodeStorage(c.in)
		if c.want == nil {
			if err != nil {
				t.Errorf("%s: unexpected error %v", c.name, err)
			}
			continue
		}
		if err != *c.want && !(err != nil && err.Error() == c.want.Error() && IsKind(err, c.want.Kind)) {
			t.Errorf("%s: got %v (%v), want %v", c.name, err, got, c.want)
		}
	}
	// upper-case and plain identities are re-encoded as lower-case hyphenated
	got, err := DecodeStorage(h + cols + rec(strings.ToUpper(id1), "A", "600"))
	if err != nil || got[0].ID.String() != id1 {
		t.Errorf("identity: %v %v", got, err)
	}
	// exactly MaxContacts records decode; one more is TooManyContacts
	build := func(n int) string {
		var b strings.Builder
		b.WriteString(h + cols)
		for i := 0; i < n; i++ {
			var u Uuid
			u[15], u[14] = byte(i+1), byte((i+1)>>8)
			b.WriteString(rec(u.String(), "n", fmt.Sprint(1000+i)))
		}
		return b.String()
	}
	if got, err := DecodeStorage(build(MaxContacts)); err != nil || len(got) != MaxContacts {
		t.Errorf("limit: %d %v", len(got), err)
	}
	if _, err := DecodeStorage(build(MaxContacts + 1)); !IsKind(err, KindTooManyContacts) {
		t.Errorf("limit+1: %v", err)
	}
}

// new (no Rust test): exact bytes written for storage and interchange (header, quoting, CRLF, ids unquoted).
// Parity: CORE-102, CORE-120.
func TestExactStorageAndInterchangeBytes(t *testing.T) {
	id := Uuid{15: 1}
	c := Contact{ID: id, Name: `a"b`, Address: "600", Email: "e@x", Notes: "l1\nl2\r\n"}
	if got, want := csvForContacts([]Contact{c}, false), "name,address,email,notes\r\n\"a\"\"b\",\"600\",\"e@x\",\"l1\nl2\r\n\"\r\n"; got != want {
		t.Errorf("interchange: %q", got)
	}
	if got, want := EncodeStorage([]Contact{c}), "# dringg-contacts 1\nid,name,address,email,notes\r\n00000000-0000-0000-0000-000000000001,\"a\"\"b\",\"600\",\"e@x\",\"l1\nl2\r\n\"\r\n"; got != want {
		t.Errorf("storage: %q", got)
	}
	if got := EncodeStorage(nil); got != "# dringg-contacts 1\nid,name,address,email,notes\r\n" {
		t.Errorf("empty storage: %q", got)
	}
	back, err := DecodeStorage(EncodeStorage([]Contact{c}))
	if err != nil || len(back) != 1 || back[0] != c {
		t.Errorf("round trip: %+v %v", back, err)
	}
}

// new (no Rust test): address_key.
// Parity: CORE-107.
func TestAddressKeyTable(t *testing.T) {
	for in, want := range map[string]string{
		"sip:Alice@EXAMPLE.org":           "sip:Alice@example.org",
		"SIP:Alice@EXAMPLE.org":           "sip:Alice@example.org",
		"Alice@Example.ORG":               "sip:Alice@example.org",
		"sips:bob@Host.com;transport=TCP": "sips:bob@host.com;transport=TCP",
		"sip:bob@Host.com?subject=X":      "sip:bob@host.com?subject=X",
		"sip:600":                         "sip:600",
		"SIPS:600":                        "sips:600",
		"sip:":                            "sip:",
		"tel:+33 (1) 23":                  "+33123",
		"TEL:600":                         "600",
		"(555) 123":                       "555123",
		"  600 ":                          "600",
		"foo:bar@Baz.COM":                 "sip:foo:bar@baz.com",
		"a@b@HOST":                        "sip:a@b@host",
		"sip:@x":                          "sip:@x",
		"ſip:600":                         "ſip:600", // long s is not "sip"
		"K@HOST":                          "sip:K@host",
		"sip:u@HÉ.org":                    "sip:u@hÉ.org", // only ASCII letters are lowercased in the host
		"te":                              "te",
		"tel":                             "tel",
	} {
		if got := addressKey(in); got != want {
			t.Errorf("addressKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// new (no Rust test): sanitise_paste.
func TestSanitisePasteTable(t *testing.T) {
	for in, want := range map[string]string{
		"(555) 123-4567":     "5551234567",
		"+33 1.23":           "+33123",
		"abc":                "abc",
		" sip:a@b ":          "sip:a@b",
		"()":                 "()",
		"+":                  "+",
		"1\n2":               "12",
		"1 2\t3":             "123",
		" 1234 ":             "1234",
		"12a":                "12a",
		"٣":                  "٣", // Arabic-Indic digit: numeric, but not in the telephone alphabet
		"":                   "",
		"\x00\x1f":           "",
		"*#21#":              "*#21#",
		"sip:+33 1 23@x.org": "sip:+33 1 23@x.org",
	} {
		if got := sanitisePaste(in); got != want {
			t.Errorf("sanitisePaste(%q) = %q, want %q", in, got, want)
		}
	}
}

// new (no Rust test): Rust str::to_lowercase special cases used for search and sort keys.
func TestRustToLower(t *testing.T) {
	for in, want := range map[string]string{
		"ABC É":    "abc é",
		"İstanbul": "i̇stanbul",
		"ΑΣ":       "ας", // word-final sigma
		"ΣΑ":       "σα",
		"ΑΣΑ":      "ασα",
		"Σ":        "σ",
		"Α.Σ":      "α.ς",
		"":         "",
	} {
		if got := rustToLower(in); got != want {
			t.Errorf("rustToLower(%q) = %q, want %q", in, got, want)
		}
	}
}

// new (no Rust test): sorting is by lower-cased name, then address, then identity, and search covers every field.
// Parity: CORE-112, CORE-113.
func TestSortOrderAndSearchFields(t *testing.T) {
	model, _ := newModel(t)
	for _, d := range []ContactDraft{
		{Name: "bob", Address: "602"}, {Name: "Bob", Address: "601"}, {Name: "alice", Address: "603", Email: "z@x.org", Notes: "needle"}, {Name: "Élodie", Address: "604"},
	} {
		must(model.Create(d))
	}
	var order []string
	for _, c := range model.Contacts() {
		order = append(order, c.Name+":"+c.Address)
	}
	if got := strings.Join(order, " "); got != "alice:603 Bob:601 bob:602 Élodie:604" {
		t.Errorf("order %q", got)
	}
	for q, n := range map[string]int{"NEEDLE": 1, "Z@X": 1, "603": 1, "BOB": 2, "": 4, "éLODIE": 1} {
		if got := len(model.Search(q)); got != n {
			t.Errorf("search %q: %d, want %d", q, got, n)
		}
	}
}

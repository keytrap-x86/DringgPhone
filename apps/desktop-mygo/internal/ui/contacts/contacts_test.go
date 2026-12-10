package contacts_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// fakePicker is the file chooser of a test: the answer is the one the test set, delivered on the UI goroutine.
type fakePicker struct {
	svc                 shell.Services
	openPath, savePath  string
	err                 error
	opened, saved       int
	lastTitle, lastName string
	lastFilter          string
	hold                bool
	pending             []func()
}

func (p *fakePicker) answer(fn func()) {
	if p.hold {
		p.pending = append(p.pending, fn)
		return
	}
	p.svc.Post(fn)
}

func (p *fakePicker) Open(title, filter string, done func(string, error)) {
	p.opened++
	p.lastTitle, p.lastFilter = title, filter
	path, err := p.openPath, p.err
	p.answer(func() { done(path, err) })
}

func (p *fakePicker) Save(title, name, filter string, done func(string, error)) {
	p.saved++
	p.lastTitle, p.lastName, p.lastFilter = title, name, filter
	path, err := p.savePath, p.err
	p.answer(func() { done(path, err) })
}

type env struct {
	h    *uitest.Harness
	d    *contacts.Dest
	a    domain.AccountID
	pick *fakePicker
	pres *intents.ContactsPresence
	loc  i18n.Localizer
}

func alice() ccontacts.ContactDraft {
	return ccontacts.ContactDraft{Name: "Alice Martin", Address: "602", Email: "alice@example.org", Notes: "Reception desk"}
}

func book() []ccontacts.ContactDraft {
	return []ccontacts.ContactDraft{
		alice(),
		{Name: "Alina Roy", Address: "710"},
		{Name: "Bob Durand", Address: "sip:b@sip.example.org"},
		{Name: "Carl Dupont", Address: "+33611223344"},
		{Name: "Élodie Faure", Address: "1003", Email: "elodie@example.com"},
	}
}

// open draws Contacts in a window of the given size over a book.
func open(t *testing.T, lang string, w, hh int, dark bool, list ...ccontacts.ContactDraft) *env {
	t.Helper()
	return openWith(t, lang, w, hh, dark, nil, list...)
}

func openWith(t *testing.T, lang string, w, hh int, dark bool, extra []contacts.Option, list ...ccontacts.ContactDraft) *env {
	t.Helper()
	h := uitest.New(t, uitest.Options{Lang: lang, W: w, H: hh, Dark: dark})
	a := uitest.Office(h)
	e := &env{h: h, a: a, loc: h.Fake.Localizer(), pres: &intents.ContactsPresence{}}
	e.pick = &fakePicker{svc: h.Win}
	e.d = contacts.New(h.Win, append([]contacts.Option{contacts.WithPicker(e.pick),
		contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return e.pres })}, extra...)...)
	h.Win.Register(e.d)
	h.Fake.SetContacts(list...)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	return e
}

func count(calls []string, prefix string) (n int) {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func (e *env) has(texts ...string) {
	e.h.T.Helper()
	for _, s := range texts {
		if !e.h.Has(s) {
			e.h.T.Errorf("missing %q in %v", s, e.h.TT.Texts())
		}
	}
}

func (e *env) hasNot(texts ...string) {
	e.h.T.Helper()
	for _, s := range texts {
		if e.h.Has(s) {
			e.h.T.Errorf("unexpected %q in %v", s, e.h.TT.Texts())
		}
	}
}

func (e *env) settle() { e.h.Settle() }

func TestListAndCount(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	e.has("Contacts", "5 contacts", "A", "B", "C", "É", "Alice Martin", "Alina Roy", "Bob Durand", "Carl Dupont", "Élodie Faure", "602", "710", "+33611223344", "Add contact", "Import CSV…", "Export CSV…")
	kittest.AssertAllNamed(t, e.h.TT)
	e.has("Select a contact to see the details")
}

func TestFrenchTexts(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, book()...)
	e.has("5 contacts", "Ajouter", "Importer un CSV…", "Exporter un CSV…", "Choisissez un contact pour voir ses détails")
}

// Parity rows: UI-187.
func TestEmptyBookSaysSo(t *testing.T) {
	e := open(t, "en", 1040, 800, false)
	e.has("No contacts yet. Add a contact or import a CSV file.", "CSV columns: name, address, email, notes. Email and notes are optional. Existing numbers are skipped during import.")
	e.hasNot("0 contacts")
}

// Parity rows: UI-168, UI-187.
func TestSearchFiltersAndSaysWhenNothingMatches(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Search contacts")
	h.Type("ali")
	h.Settle()
	e.has("2 contacts", "Alice Martin", "Alina Roy")
	e.hasNot("Bob Durand")
	// a number, however it is written
	h.Click("Clear search")
	h.Click("Search contacts")
	h.Type("33 6 11")
	h.Settle()
	e.has("Carl Dupont")
	e.hasNot("Alice Martin")
	h.Click("Clear search")
	h.Click("Search contacts")
	h.Type("zzzz")
	h.Settle()
	e.has("No contacts match your search.")
	e.hasNot("0 contacts")
	h.Click("Clear search")
	h.Settle()
	e.has("5 contacts")
}

// Only the last search is shown: an answer to an older text does not replace a newer one.
// Parity rows: UI-168.
func TestStaleSearchAnswersAreDropped(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Search contacts")
	h.Type("b")
	h.Type("o") // "bo": two searches are queued on the lane
	h.Lanes()
	h.Settle()
	e.has("Bob Durand", "1 contact")
	e.hasNot("Alice Martin")
}

// Parity rows: UI-178.
func TestDetailShowsTheContact(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	e.h.Click("Alice Martin, 602")
	e.has("Phone number or SIP address", "602", "Email", "alice@example.org", "Notes", "Reception desk", "Call", "Edit", "Delete")
	e.h.Click("Copy number for Alice Martin")
	if got := e.h.TT.Clipboard(); got != "602" {
		t.Fatalf("copied %q", got)
	}
	if n := len(e.h.Fake.Asked()); n != 0 {
		t.Fatalf("a copy asked the core for %v", e.h.Fake.Asked())
	}
}

// Parity rows: UI-172, UI-173, UI-175.
func TestCreateValidatesAndSaves(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Add contact")
	e.has("New contact", "Name and a phone number or SIP address are required.", "Enter a name and a number or address to save.")
	if a, _ := h.TT.Access("Save"); !a.Disabled {
		t.Fatal("Save is enabled on an empty form")
	}
	clickField(h, "Name")
	h.Type("Dave Noel")
	clickField(h, "Phone number or SIP address")
	h.Type("999")
	h.Elapse(50)
	if a, _ := h.TT.Access("Save"); a.Disabled {
		t.Fatalf("Save is disabled on a valid form: %v", h.TT.Texts())
	}
	e.hasNot("Enter a name and a number or address to save.")
	h.Click("Save")
	h.Lanes()
	h.Settle()
	e.has("Contact saved.", "6 contacts", "Dave Noel", "999")
	// the saved contact is the chosen one, its detail is shown
	e.has("Phone number or SIP address")
	if e.h.Has("New contact") {
		t.Fatal("the form is still open")
	}
	kittest.AssertAllNamed(t, h.TT)
}

func TestValidationMessagesInBothLanguages(t *testing.T) {
	cases := []struct {
		lang                        string
		name, address, email, notes string
	}{
		{"en", "Enter a valid contact name.", "Enter a valid phone number or SIP address.", "Enter a valid email address or leave it blank.", "The notes are too long or contain unsupported characters."},
		{"fr", "Saisissez un nom de contact valide.", "Saisissez un numéro de téléphone ou une adresse SIP valide.", "Saisissez une adresse e-mail valide ou laissez ce champ vide.", "Les notes sont trop longues ou contiennent des caractères non pris en charge."},
	}
	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			e := open(t, c.lang, 1040, 800, false, book()...)
			h := e.h
			add := "Add contact"
			if c.lang == "fr" {
				add = "Ajouter"
			}
			h.Click(add)
			addrLabel := e.loc.T(i18n.ContactAddress)
			clickField(h, e.loc.T(i18n.ContactName))
			h.Type("Zed")
			h.Key(0, ui.KeyBackspace)
			h.Key(0, ui.KeyBackspace)
			h.Key(0, ui.KeyBackspace) // a name that was typed and emptied: an error
			clickField(h, addrLabel)
			h.Type("a b")
			clickField(h, e.loc.T(i18n.ContactEmail))
			h.Type("x y")
			h.Elapse(50)
			e.has(c.name, c.address, c.email)
			// Required contact fields expose the localized required indicator in their accessible name
			// and link their inline alert via ErrorMessage.
			for _, check := range []struct {
				name string
				msg  string
			}{
				{contacts.RequiredName(e.loc, e.loc.T(i18n.ContactName)), c.name},
				{contacts.RequiredName(e.loc, addrLabel), c.address},
				{e.loc.T(i18n.ContactEmail), c.email},
			} {
				fld, ok := h.TT.AccessByRole(ui.RoleTextField, check.name)
				if !ok {
					t.Fatalf("missing text field %q in %v", check.name, h.TT.Texts())
				}
				if !fld.Invalid {
					t.Fatalf("field %q is not marked invalid", check.name)
				}
				if !slices.Contains(fld.ErrorMessage, check.msg) {
					t.Fatalf("field %q ErrorMessage = %v, want %q", check.name, fld.ErrorMessage, check.msg)
				}
			}
			if a, _ := h.TT.Access(e.loc.T(i18n.Save)); !a.Disabled {
				t.Fatal("Save is enabled with errors")
			}
			// the notes: a control character is refused by the model
			clickField(h, e.loc.T(i18n.ContactNotes))
			h.Type("ok")
			h.Elapse(50)
			e.hasNot(c.notes)
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

func TestDuplicateAddressIsTheBooksAnswer(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Add contact")
	clickField(h, "Name")
	h.Type("Someone Else")
	clickField(h, "Phone number or SIP address")
	h.Type("602")
	h.Click("Save")
	h.Lanes()
	h.Settle()
	e.has("A contact already uses this number or SIP address.", "New contact")
	e.hasNot("Contact saved.")
	clickField(h, "Phone number or SIP address")
	h.Type("1")
	h.Elapse(50)
	e.hasNot("A contact already uses this number or SIP address.")
}

// Parity rows: UI-176.
func TestEditKeepsTheIDAndUpdates(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Alice Martin, 602")
	h.Click("Edit Alice Martin")
	e.has("Edit contact")
	clickField(h, "Name")
	h.Key(ui.Super, ui.KeyA)
	h.Type("Alice Bernard")
	h.Click("Save")
	h.Lanes()
	h.Settle()
	e.has("Contact saved.", "Alice Bernard", "5 contacts")
	e.hasNot("Alice Martin")
}

// Parity rows: UI-173.
func TestUnsavedChangesAreGuarded(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	// a clean form closes at once
	h.Click("Add contact")
	h.Key(0, ui.KeyEscape)
	if h.Has("New contact") || h.Has("Discard your changes?") {
		t.Fatalf("a clean form did not close: %v", h.TT.Texts())
	}
	// Mod+N opens it too
	h.Key(ui.Super, ui.KeyN)
	e.has("New contact")
	clickField(h, "Name")
	h.Type("Zed")
	h.Key(0, ui.KeyEscape)
	h.Elapse(200)
	e.has("Discard your changes?", "New contact")
	// Escape closes the question and keeps the form
	h.Key(0, ui.KeyEscape)
	h.Elapse(200)
	e.hasNot("Discard your changes?")
	e.has("New contact")
	// Cancel asks too; "Discard changes" throws them away
	h.Click("Cancel")
	h.Elapse(200)
	e.has("Discard your changes?")
	h.Click("Keep editing")
	h.Elapse(200)
	e.has("New contact")
	h.Click("Cancel")
	h.Elapse(200)
	h.Click("Discard changes")
	h.Elapse(200)
	e.hasNot("New contact", "Discard your changes?")
	e.has("5 contacts")
}

// Parity rows: UI-177, UI-242.
func TestDeleteAsksFirst(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Bob Durand, sip:b@sip.example.org")
	h.Click("Delete Bob Durand")
	e.has("Delete Bob Durand?", "sip:b@sip.example.org")
	h.Click("Cancel")
	h.Settle()
	e.has("Bob Durand", "5 contacts")
	if n := len(h.Fake.Asked()); n != 0 {
		t.Fatal(n)
	}
	// Escape keeps it
	h.Click("Delete Bob Durand")
	h.Key(0, ui.KeyEscape)
	h.Settle()
	e.has("5 contacts")
	e.hasNot("Delete Bob Durand?")
	h.Click("Delete Bob Durand")
	h.Click("Delete")
	h.Lanes()
	h.Settle()
	e.has("Contact deleted.", "4 contacts")
	e.hasNot("Bob Durand")
}

// Delete and Mod+C act on the list's row only; typed in a field they are the field's.
func TestKeysActOnTheListNotOnTheFields(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	field := func() string {
		a, ok := h.TT.AccessByRole(ui.RoleTextField, "Search contacts")
		if !ok {
			t.Fatal("no search field")
		}
		return a.Value
	}
	h.Click("Search contacts")
	h.Type("alx")
	h.Key(0, ui.KeyBackspace) // erases a letter of the field, deletes no contact
	if got := field(); got != "al" {
		t.Fatalf("Backspace in the field left %q", got)
	}
	h.Key(0, ui.KeyDelete)
	h.Key(ui.Super, ui.KeyA)
	h.Key(ui.Super, ui.KeyC) // copies the field's text, not a number
	if got := h.TT.Clipboard(); got != "al" {
		t.Fatalf("Mod+C in the field copied %q", got)
	}
	e.hasNot("Delete Alice Martin?", "Delete Alina Roy?")
	h.Click("Clear search")
	h.Settle()
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	if !focusedList(h) {
		t.Fatal("the list never took the focus")
	}
	h.Key(0, ui.KeyDown)
	h.Key(ui.Super, ui.KeyC)
	if got := h.TT.Clipboard(); got != "602" {
		t.Fatalf("clipboard %q", got)
	}
	h.Key(0, ui.KeyBackspace) // the Delete key of a Mac asks first
	h.Elapse(200)
	e.has("Delete Alice Martin?")
}

// clickField focuses the text field with this accessible name (its label above is text too, which a click by name would find first).
func clickField(h *uitest.Harness, name string) {
	h.T.Helper()
	a, ok := h.TT.AccessByRole(ui.RoleTextField, name)
	if !ok {
		a, ok = h.TT.AccessByRole(ui.RoleTextField, contacts.RequiredName(h.Fake.Localizer(), name))
	}
	if !ok {
		h.T.Fatalf("no text field %q", name)
	}
	h.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
	h.Step()
}

func focusedList(h *uitest.Harness) bool {
	for _, a := range h.TT.AccessAll() {
		if a.Name == "Contacts" && a.Focused && a.Role == ui.RoleList {
			return true
		}
	}
	return false
}

func TestModFFocusesSearch(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	e.h.Key(ui.Super, ui.KeyF)
	e.h.Elapse(50)
	if !e.h.TT.Focused("Search contacts") {
		t.Fatal("the search field has no focus")
	}
}

// Parity rows: UI-183.
func TestTypedKeysAreSwallowed(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	f := e.h.Win.Frame()
	if !e.d.Typed(f, '5') || !e.d.Typed(f, 'a') {
		t.Fatal("Contacts must take typed keys (never a tone, never a dial)")
	}
}

// ---- calls ----

// Parity rows: UI-181.
func TestCallFromARowPlacesOneCall(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Call Bob Durand")
	h.Click("Call Bob Durand")
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"place sip:b@sip.example.org"}) {
		t.Fatalf("asked %v", got)
	}
	if count(h.Fake.EngineCalls(), "makeCall") != 0 {
		t.Fatal("the engine was reached on the UI goroutine")
	}
	h.Lanes()
	if got := count(h.Fake.EngineCalls(), "makeCall"); got != 1 {
		t.Fatalf("engine %v", h.Fake.EngineCalls())
	}
	h.CallAppears()
	if h.Win.Current() != shell.DestCalls {
		t.Errorf("a placed call shows Calls, on %v", h.Win.Current())
	}
}

func TestEnterOnARowCalls(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyDown) // Alina
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"place 710"}) {
		t.Fatalf("asked %v", got)
	}
	h.TT.KeyRepeat(0, ui.KeyEnter)
	if got := h.Fake.Asked(); len(got) != 1 {
		t.Fatalf("auto repeat placed again: %v", got)
	}
}

func TestCallWithoutAccountExplainsAndStaysOnContacts(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	d := contacts.New(h.Win, contacts.WithPicker(&fakePicker{svc: h.Win}), contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return &intents.ContactsPresence{} }))
	h.Win.Register(d)
	h.Fake.SetContacts(book()...)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Click("Call Alice Martin")
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("asked %v", got)
	}
	if h.Win.Current() != shell.DestContacts {
		t.Fatal("left Contacts")
	}
	s := h.Win.Snapshot().State
	reason, ok := present.CallDisabledReason(h.Fake.Localizer(), s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, "602", false, 0).Get()
	if !ok || !h.Has(reason) {
		t.Fatalf("the reason (%q) is not shown: %v", reason, h.TT.Texts())
	}
}

// An engine that refuses the call: the failure stays on Contacts as a line, the button works again.
// Parity rows: UI-182.
func TestCallRefusedByTheEngineIsInlineAndCanBeRetried(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Fake.Rig.Engine.FailNext("makeCall", domain.NewEngineError(domain.ErrSip, "refused by the server"), 1)
	h.Click("Call Alina Roy")
	h.Lanes()
	h.Settle()
	if h.Win.Current() != shell.DestContacts {
		t.Fatal("a refused call left Contacts")
	}
	if len(h.TT.Alerts()) == 0 && !h.Has("Dismiss") {
		t.Fatalf("no line for the failure: %v", h.TT.Texts())
	}
	h.Click("Call Alina Roy")
	h.Lanes()
	h.CallAppears()
	if h.Win.Current() != shell.DestCalls {
		t.Fatalf("the retry did not place the call: %v", h.Fake.EngineCalls())
	}
}

// ---- import and export ----

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// Parity rows: UI-184.
func TestImportPortableFile(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	e.pick.openPath = fixture(t, "portable.csv")
	h.Click("Import CSV…")
	h.Settle()
	if e.pick.opened != 1 || e.pick.lastTitle != "Import contacts" {
		t.Fatalf("picker %+v", e.pick)
	}
	e.has("Imported 3 contacts; skipped 0 duplicates.", "8 contacts", "Élodie, support")
	// the same file again: everything is a duplicate, the book does not change
	h.Click("Import CSV…")
	h.Settle()
	e.has("Imported 0 contacts; skipped 3 duplicates.", "8 contacts")
}

// Parity rows: UI-184.
func TestMalformedImportChangesNothing(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, book()...)
	h := e.h
	e.pick.openPath = fixture(t, "malformed.csv")
	h.Click("Importer un CSV…")
	h.Settle()
	if !h.Has("5 contacts") || h.Has("Valid first record") || h.Has("1001") {
		t.Fatalf("a malformed file changed the book: %v", h.TT.Texts())
	}
	found := false
	for _, s := range h.TT.Texts() {
		if strings.HasPrefix(s, "Ligne CSV") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no CSV error with its row: %v", h.TT.Texts())
	}
	kittest.AssertAllNamed(t, h.TT)
}

// Parity rows: UI-184.
func TestImportCancelledAndPickerFailure(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Import CSV…") // the user closes the dialog: openPath is ""
	h.Settle()
	e.has("5 contacts")
	if e.pick.opened != 1 {
		t.Fatal("the picker was not asked")
	}
	e.pick.err = fmt.Errorf("no dialog available")
	h.Click("Import CSV…")
	h.Settle()
	e.has("Contacts could not be read or saved: no dialog available")
}

// Parity rows: UI-185.
func TestExportWritesTheCSV(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	out := filepath.Join(t.TempDir(), "out.csv")
	e.pick.savePath = out
	h.Click("Export CSV…")
	h.Settle()
	if e.pick.saved != 1 || e.pick.lastName != "contacts-export.csv" {
		t.Fatalf("picker %+v", e.pick)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.HasPrefix(s, "name,address,email,notes") || !strings.Contains(s, `"Alice Martin","602","alice@example.org","Reception desk"`) {
		t.Fatalf("export:\n%s", s)
	}
	e.has("Contacts exported.")
}

// Parity rows: UI-185.
func TestExportRefusesTheBooksOwnFile(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	own := filepath.Join(t.TempDir(), "contacts.dat")
	if err := os.WriteFile(own, []byte(ccontacts.StorageHeader+"x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.pick.savePath = own
	h.Click("Export CSV…")
	h.Settle()
	raw, _ := os.ReadFile(own)
	if string(raw) != ccontacts.StorageHeader+"x\n" {
		t.Fatalf("the book's own file was overwritten: %q", raw)
	}
	e.has("Contacts could not be read or saved: Choose an export file outside the app's contacts data file.")
	e.hasNot("Contacts exported.")
}

// While the dialog is open (or the book is busy) the buttons cannot start a second one.
func TestNoSecondPickerWhileOneIsOpen(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	e.pick.hold = true
	h.Click("Import CSV…")
	if a, _ := h.TT.Access("Export CSV…"); !a.Disabled {
		t.Fatal("Export is enabled while a file is being chosen")
	}
	h.Click("Import CSV…")
	if e.pick.opened != 1 {
		t.Fatalf("opened %d pickers", e.pick.opened)
	}
}

// ---- presence ----

// Parity rows: UI-169, UI-170.
func TestPresenceFollowsTheListAndTheEvents(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	db := func() []string { return h.Fake.Rig.Engine.DBCalls() }
	if n := count(db(), "subscribePresence:"); n != 5 {
		t.Fatalf("subscriptions %v", db())
	}
	// nothing is claimed before the server says it
	e.hasNot("Available", "Busy", "Away", "Offline")
	// the first contact (lowest id) is subscription 1
	h.Fake.Submit(func(en *app.Env) {
		e.pres.Apply(en.Store, domain.NewPresenceEvent(1, e.a, domain.PresenceAvailable, "sip:602@sip.example.org", 200, ""))
		e.pres.Apply(en.Store, domain.NewPresenceEvent(2, e.a, domain.PresenceBusy, "sip:710@sip.example.org", 200, ""))
	})
	h.Fake.RunLanes()
	h.Fake.BumpPresence() // the core publishes Snapshot.PresenceRevision after it folded the event into the watches
	h.Settle()
	e.has("Alice Martin, 602, Available", "Alina Roy, 710, Busy")
	// a narrower list watches fewer contacts
	h.Click("Search contacts")
	h.Type("bob")
	h.Settle()
	if n := count(db(), "unsubscribePresence"); n == 0 {
		t.Fatalf("watches of contacts that left the list were kept: %v", db())
	}
	// leaving drops everything
	before := count(db(), "unsubscribePresence")
	h.Win.Go(shell.DestDial)
	h.Settle()
	if got := count(db(), "unsubscribePresence"); got <= before {
		t.Fatalf("leaving Contacts kept the watches: %v", db())
	}
	h.Win.Go(shell.DestContacts)
	h.Settle()
	e.hasNot("Available", "Busy")
}

func TestSuggestionsCarryTheAvailability(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Fake.Submit(func(en *app.Env) {
		e.pres.Apply(en.Store, domain.NewPresenceEvent(1, e.a, domain.PresenceAvailable, "sip:602@sip.example.org", 200, ""))
		e.pres.Apply(en.Store, domain.NewPresenceEvent(2, e.a, domain.PresenceRinging, "sip:710@sip.example.org", 200, ""))
	})
	h.Fake.RunLanes()
	h.Fake.BumpPresence()
	h.Settle()
	inner := &stubSource{svc: h.Win, items: []shell.Suggestion{
		{Kind: shell.SuggestContact, Name: "Alice Martin", Address: "602"},
		{Kind: shell.SuggestContact, Name: "Alina Roy", Address: "710"},
		{Kind: shell.SuggestRecent, Name: "Zed", Address: "602"},
		{Kind: shell.SuggestContact, Name: "Nobody", Address: "000"},
	}}
	src := contacts.NewSuggestions(inner, e.d)
	var got []shell.Suggestion
	called := false
	src.Query("a", 5, func(text string, items []shell.Suggestion) { called, got = true, items })
	if called {
		t.Fatal("answered inline")
	}
	h.Step()
	if !called || len(got) != 4 {
		t.Fatalf("answer %v", got)
	}
	if got[0].Presence != kit.StatusAvailable || got[1].Presence != kit.StatusRinging || got[2].Presence != kit.StatusNone || got[3].Presence != kit.StatusNone {
		t.Fatalf("presence %v %v %v %v", got[0].Presence, got[1].Presence, got[2].Presence, got[3].Presence)
	}
	wantAvail, wantRing := e.loc.T(i18n.ContactAvailable), e.loc.P(i18n.PickupRinging)
	if got[0].PresenceLabel != wantAvail || got[1].PresenceLabel != wantRing || got[2].PresenceLabel != "" || got[3].PresenceLabel != "" {
		t.Fatalf("presence labels %q %q %q %q, want %q %q \"\" \"\"", got[0].PresenceLabel, got[1].PresenceLabel, got[2].PresenceLabel, got[3].PresenceLabel, wantAvail, wantRing)
	}
}

type stubSource struct {
	svc   shell.Services
	items []shell.Suggestion
}

func (s *stubSource) Query(text string, limit int, done func(string, []shell.Suggestion)) {
	items := slices.Clone(s.items)
	s.svc.Post(func() { done(text, items) })
}

// ---- layouts ----

func TestCompactTapOpensTheContactAndBackReturns(t *testing.T) {
	e := open(t, "en", 360, 800, false, book()...)
	h := e.h
	if e.d.ShowsDetail() {
		t.Fatal("detail first")
	}
	h.Click("Alice Martin, 602")
	if !e.d.ShowsDetail() {
		t.Fatalf("a tap does not open the contact: %v", h.TT.Texts())
	}
	e.has("Reception desk", "Edit", "Delete")
	h.Key(0, ui.KeyEscape)
	if e.d.ShowsDetail() {
		t.Fatal("escape did not pop")
	}
	h.Click("Alice Martin, 602") // the contact already chosen opens again
	if !e.d.ShowsDetail() {
		t.Fatal("tapping the chosen row does not open it")
	}
	h.Click("Back to contacts")
	if e.d.ShowsDetail() {
		t.Fatal("back did nothing")
	}
	// the form is a screen of its own, and Back asks first when it holds changes
	h.Click("Add contact")
	if !e.d.ShowsDetail() {
		t.Fatal("the form is not on top")
	}
	clickField(h, "Name")
	h.Type("Zed")
	h.Key(0, ui.KeyEscape)
	h.Elapse(200)
	e.has("Discard your changes?")
	kittest.AssertAllNamed(t, h.TT)
}

func many(n int) []ccontacts.ContactDraft {
	out := make([]ccontacts.ContactDraft, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, ccontacts.ContactDraft{Name: fmt.Sprintf("Person %04d", i), Address: fmt.Sprintf("%d", 20000+i)})
	}
	return out
}

func TestThousandContactsBuildTheVisibleRows(t *testing.T) {
	seen := map[int]bool{}
	e := openWith(t, "en", 1040, 800, false, []contacts.Option{contacts.WithRowObserver(func(i int) { seen[i] = true })}, many(1000)...)
	h := e.h
	e.has("1000 contacts")
	distinct := func(what string) {
		t.Helper()
		if n := len(seen); n == 0 || n > 30 {
			t.Fatalf("%s: a frame of a 1000-contact book asked for %d different rows", what, n)
		}
		clear(seen)
	}
	clear(seen)
	h.TT.Frame()
	distinct("idle")
	for _, dy := range []float32{100, 20000, -50000} {
		h.TT.Scroll(330, 400, 0, dy)
		clear(seen)
		h.TT.Frame()
		if dy == 20000 { // the scroll really moved the list: rows far from the top are built
			far := false
			for i := range seen {
				far = far || i > 30
			}
			if !far {
				t.Fatalf("scrolling %v built only the rows near the top: %v", dy, seen)
			}
		}
		distinct(fmt.Sprintf("scrolling %v", dy))
		h.Elapse(800)
		clear(seen)
		h.TT.Frame()
		distinct(fmt.Sprintf("after scrolling %v", dy))
	}
	// only the first 64 are watched
	if n := count(h.Fake.Rig.Engine.DBCalls(), "subscribePresence:"); n != intents.MaxContactPresence {
		t.Fatalf("%d subscriptions", n)
	}
	e.has("Availability is shown for the first 64 matches.")
}

func TestStringsHaveBothLanguages(t *testing.T) {
	for i, e := range contacts.Table() {
		if e[0] == "" || e[1] == "" {
			t.Errorf("key %d lacks a language: %v", i, e)
		}
	}
}

func TestShortcutsAreListedForEveryOS(t *testing.T) {
	e := open(t, "en", 1040, 800, false)
	for _, os := range []kit.OS{kit.Darwin, kit.Windows, kit.Linux} {
		sc := e.d.Shortcuts(os, e.loc)
		if len(sc) != 4 {
			t.Fatalf("%s: %d shortcuts", os, len(sc))
		}
		for _, s := range sc {
			if s.Label == "" || len(s.Caps) == 0 || s.Run == nil {
				t.Errorf("%s: incomplete shortcut %+v", os, s)
			}
		}
	}
}

// The form is not replaced behind the user's back: Mod+N and Add leave what is typed alone.
func TestAnOpenFormIsNotReplaced(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Add contact")
	clickField(h, "Name")
	h.Type("Typed with care")
	h.Key(ui.Super, ui.KeyN)
	h.Click("Add contact")
	h.Elapse(100)
	e.has("New contact")
	if a, ok := h.TT.AccessByRole(ui.RoleTextField, contacts.RequiredName(e.loc, "Name")); !ok || a.Value != "Typed with care" {
		t.Fatalf("the draft was lost: %+v", a)
	}
	// nor is an edit replaced by an empty form
	h.Click("Cancel")
	h.Elapse(200)
	h.Click("Discard changes")
	h.Elapse(200)
	h.Click("Alice Martin, 602")
	h.Click("Edit Alice Martin")
	h.Key(ui.Super, ui.KeyN)
	h.Elapse(100)
	e.has("Edit contact")
}

// Home and End move the choice; Enter on them calls.
func TestHomeEndAndEnter(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyEnd)
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"place 1003"}) {
		t.Fatalf("End then Enter: %v", got)
	}
	h2 := open(t, "en", 1040, 800, false, book()...)
	for i := 0; i < 30 && !focusedList(h2.h); i++ {
		kittest.Tab(h2.h.TT)
	}
	h2.h.Key(0, ui.KeyEnd)
	h2.h.Key(0, ui.KeyHome)
	h2.h.Key(0, ui.KeyEnter)
	if got := h2.h.Fake.Asked(); !slices.Equal(got, []string{"place 602"}) {
		t.Fatalf("Home then Enter: %v", got)
	}
}

// What the list saw of the keyboard does not outlive it: after a tap in the compact layout the contact is shown and the list is not
// built.
func TestCompactDetailTakesNoListKeysAndNoSearchFocus(t *testing.T) {
	e := open(t, "en", 360, 800, false, book()...)
	h := e.h
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyDown)
	h.Click("Alice Martin, 602")
	if !e.d.ShowsDetail() {
		t.Fatal("no detail")
	}
	h.Key(0, ui.KeyBackspace)
	h.Key(0, ui.KeyDelete)
	h.Key(ui.Super, ui.KeyC)
	h.Elapse(200)
	e.hasNot("Delete Alice Martin?")
	if h.TT.Clipboard() != "" {
		t.Fatalf("Mod+C copied %q in the detail", h.TT.Clipboard())
	}
	h.Key(ui.Super, ui.KeyF) // there is no field here
	h.Click("Back to contacts")
	h.Elapse(100)
	if h.TT.Focused("Search contacts") {
		t.Fatal("the search field took a focus asked for while it was not on screen")
	}
}

// svcWithRepo is the window's services with a file repository in the Env of every job, as the real core has: the fake core has none.
type svcWithRepo struct {
	shell.Services
	repo ccontacts.ContactsRepository
}

func (s svcWithRepo) SlowJob(work func(*app.Env), apply func()) {
	s.Services.SlowJob(func(e *app.Env) {
		c := *e
		c.ContactsRepo = s.repo
		work(&c)
	}, apply)
}

// An export onto the path of the book's own file is refused, even before that file exists (the model's protected-path check).
// Parity rows: UI-185.
func TestExportRefusesTheProtectedPath(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	own := filepath.Join(t.TempDir(), "contacts.dat")
	repo := ccontacts.NewFileContactsRepository(own)
	pick := &fakePicker{svc: h.Win, savePath: own}
	d := contacts.New(svcWithRepo{Services: h.Win, repo: repo}, contacts.WithPicker(pick),
		contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return &intents.ContactsPresence{} }))
	h.Win.Register(d)
	h.Fake.SetContacts(book()...)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Click("Export CSV…")
	h.Settle()
	if _, err := os.Stat(own); err == nil {
		t.Fatal("the protected path was written")
	}
	if !h.Has("Contacts could not be read or saved: Choose an export file outside the app's contacts data file.") || h.Has("Contacts exported.") {
		t.Fatalf("texts %v", h.TT.Texts())
	}
	// another path is fine, with the same services
	other := filepath.Join(t.TempDir(), "out.csv")
	pick.savePath = other
	h.Click("Export CSV…")
	h.Settle()
	if _, err := os.Stat(other); err != nil || !h.Has("Contacts exported.") {
		t.Fatalf("export elsewhere: %v %v", err, h.TT.Texts())
	}
}

func TestEmptyBookInlineActions(t *testing.T) {
	e := open(t, "en", 1040, 800, false)
	kittest.Snapshot(t, e.h.TT, "desktop_contacts_empty")
	var addBtns, importBtns []ui.AccessInfo
	for _, n := range e.h.TT.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "Add contact" {
			addBtns = append(addBtns, n)
		}
		if n.Role == ui.RoleButton && n.Name == "Import CSV…" {
			importBtns = append(importBtns, n)
		}
	}
	if len(addBtns) < 2 || len(importBtns) < 2 {
		t.Fatalf("expected inline Add contact (%d) and Import CSV (%d) buttons in empty state", len(addBtns), len(importBtns))
	}
	// Click the inline EmptyState Add contact button (the second one, after the header button).
	b := addBtns[len(addBtns)-1].Bounds
	e.h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	e.h.Settle()
	if !e.h.Has("New contact") {
		t.Fatalf("inline Add contact button did not open the form: %v", e.h.TT.Texts())
	}
}


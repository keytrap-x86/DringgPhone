package contacts_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func focusList(h *uitest.Harness) {
	h.T.Helper()
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	if !focusedList(h) {
		h.T.Fatal("the list never took the focus")
	}
}

// The default button of the delete dialog and of the discard dialog is the safe one: Enter and Space on a dialog that has just
// opened keep the contact and the typed changes, and ask the core for nothing. (They fail if the focus moves to the danger button.)
func TestDialogsEnterAndSpaceTakeTheSafePath(t *testing.T) {
	for _, k := range []struct {
		name string
		key  ui.Key
	}{{"Enter", ui.KeyEnter}, {"Space", ui.KeySpace}} {
		for _, settle := range []bool{true, false} { // false: the key comes in the very frames of the click
			name := fmt.Sprintf("%s settled %v", k.name, settle)
			t.Run("delete "+name, func(t *testing.T) {
				e := open(t, "en", 1040, 800, false, book()...)
				h := e.h
				h.Click("Bob Durand, sip:b@sip.example.org")
				h.Click("Delete Bob Durand")
				if settle {
					h.Elapse(300)
				}
				e.has("Delete Bob Durand?")
				h.Key(0, k.key)
				h.Lanes()
				h.Settle()
				e.hasNot("Delete Bob Durand?", "Contact deleted.")
				e.has("Bob Durand", "5 contacts")
			})
			t.Run("discard "+name, func(t *testing.T) {
				e := open(t, "en", 1040, 800, false, book()...)
				h := e.h
				h.Click("Add contact")
				clickField(h, "Name")
				h.Type("Zed")
				h.Click("Cancel") // the form's, with a change in it: asks first
				if settle {
					h.Elapse(300)
				}
				e.has("Discard your changes?")
				h.Key(0, k.key)
				h.Settle()
				e.hasNot("Discard your changes?")
				e.has("New contact") // the form is still open
				if a, ok := h.TT.AccessByRole(ui.RoleTextField, contacts.RequiredName(e.loc, "Name")); !ok || a.Value != "Zed" {
					t.Fatalf("the typed name is gone: %v %q", ok, a.Value)
				}
			})
		}
	}
}

// The Delete key asks per PRESS: the auto-repeat of a held key asks nothing (the dialog is a question to answer, and a key that is
// still down must not put it back as soon as it is answered).
func TestDeleteKeyRepeatAsksNothing(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	focusList(h)
	h.Key(0, ui.KeyDown)
	for i := 0; i < 3; i++ {
		h.TT.KeyRepeat(0, ui.KeyBackspace)
		h.Step()
	}
	h.Elapse(200)
	e.hasNot("Delete Alice Martin?")
	h.Key(0, ui.KeyBackspace) // a press asks
	h.Elapse(200)
	e.has("Delete Alice Martin?")
}

func shownRows(t *testing.T, e *env, seen map[int]bool) (max int) {
	t.Helper()
	h := e.h
	clear(seen)
	h.TT.Scroll(330, 400, 0, 100000)
	h.Elapse(800)
	clear(seen)
	h.TT.Frame()
	max = -1
	for i := range seen {
		if i > max {
			max = i
		}
	}
	return max
}

// Show more (UI-186): 50 contacts to begin with, 50 more at each press (or when the keys reach the last row), back to 50 when the
// search changes.
// Parity rows: UI-168.
func TestShowMoreAddsFiftyRowsAndSearchResetsThem(t *testing.T) {
	seen := map[int]bool{}
	e := openWith(t, "en", 1040, 800, false, []contacts.Option{contacts.WithRowObserver(func(i int) { seen[i] = true })}, many(120)...)
	h := e.h
	e.has("120 contacts", "Show more contacts")
	if m := shownRows(t, e, seen); m != 49 {
		t.Fatalf("the last row built is %d, want 49 (50 shown)", m)
	}
	h.Click("Show more contacts")
	h.Settle()
	if m := shownRows(t, e, seen); m != 99 {
		t.Fatalf("after one press the last row is %d, want 99", m)
	}
	e.has("Show more contacts", "120 contacts")
	h.Click("Show more contacts")
	h.Settle()
	if m := shownRows(t, e, seen); m != 119 {
		t.Fatalf("after two presses the last row is %d, want 119", m)
	}
	e.hasNot("Show more contacts")
	// a search puts the count back to 50
	h.Click("Search contacts")
	h.Type("Person")
	h.Settle()
	e.has("120 contacts", "Show more contacts")
	if m := shownRows(t, e, seen); m != 49 {
		t.Fatalf("after a search the last row is %d, want 49", m)
	}
	// a search with fewer matches than a page has no button
	h.Click("Clear search")
	h.Click("Search contacts")
	h.Type("Person 001")
	h.Settle()
	e.has("10 contacts")
	e.hasNot("Show more contacts")
}

// End on the list reaches the last row shown, and shows the next page.
func TestEndOnTheLastRowShowsTheNextPage(t *testing.T) {
	seen := map[int]bool{}
	e := openWith(t, "en", 1040, 800, false, []contacts.Option{contacts.WithRowObserver(func(i int) { seen[i] = true })}, many(120)...)
	h := e.h
	focusList(h)
	h.Key(0, ui.KeyEnd)
	h.Settle()
	if m := shownRows(t, e, seen); m != 99 {
		t.Fatalf("End did not show the next page: last row %d", m)
	}
}

func TestShowMoreInFrench(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, many(80)...)
	e.has("Afficher plus de contacts", "80 contacts")
}

// The deleted contact's page: a contact saved far down the book is shown (its page is added), not lost under a closed page.
func TestSavedContactOnALaterPageIsShown(t *testing.T) {
	e := open(t, "en", 1040, 800, false, many(120)...)
	h := e.h
	h.Click("Add contact")
	clickField(h, "Name")
	h.Type("Zzz Last")
	clickField(h, "Phone number or SIP address")
	h.Type("99999")
	h.Click("Save")
	h.Lanes()
	h.Settle()
	e.has("Contact saved.")
	if !h.TT.Focused("Zzz Last, 99999") && !selectedNamed(h, "Zzz Last") {
		t.Fatalf("the saved contact, on the last page, is not chosen: %v", h.TT.Texts())
	}
}

func selectedNamed(h *uitest.Harness, name string) bool {
	for _, a := range h.TT.AccessAll() {
		if a.Selected && a.Role == ui.RoleListItem && strings.Contains(a.Name, name) {
			return true
		}
	}
	return false
}

// holdSvc runs the jobs of the slow lane as the harness does, but keeps the answer of the jobs started while hold is set until
// release.
type holdSvc struct {
	shell.Services
	hold bool
	held []func()
	jobs int // jobs started
}

func (s *holdSvc) SlowJob(work func(*app.Env), apply func()) {
	s.jobs++
	if !s.hold {
		s.Services.SlowJob(work, apply)
		return
	}
	s.Services.SlowJob(work, func() { s.held = append(s.held, apply) })
}

// The availability read is one at a time, also across a visit that ends: the answer of a read started before the user left must
// not clear the flag of the read of the next visit. A read is started by a new Snapshot.PresenceRevision, never by a timer.
func TestPresenceReadNeverOverlapsAcrossAVisit(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	svc := &holdSvc{Services: h.Win}
	pres := &intents.ContactsPresence{}
	d := contacts.New(svc, contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return pres }))
	h.Win.Register(d)
	h.Fake.SetContacts(book()...)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	if n := count(h.Fake.Rig.Engine.DBCalls(), "subscribePresence:"); n != 5 {
		t.Fatalf("not watching: %v", h.Fake.Rig.Engine.DBCalls())
	}
	// no timer: time passing starts no read
	before := svc.jobs
	h.Elapse(10000)
	if svc.jobs != before {
		t.Fatalf("a read started with no new presence revision (%d jobs): the view polls", svc.jobs-before)
	}
	// a read goes out in the first visit and its answer is held
	read := func(what string) {
		t.Helper()
		h.Fake.RunLanes()
		h.Fake.PumpUI()
		before, held := svc.jobs, len(svc.held)
		svc.hold = true
		h.Fake.BumpPresence()
		h.Step()
		if svc.jobs != before+1 {
			t.Fatalf("%s: %d jobs started, want the one read", what, svc.jobs-before)
		}
		h.Fake.RunLanes()
		h.Fake.PumpUI()
		svc.hold = false
		if len(svc.held) != held+1 {
			t.Fatalf("%s: the answer was not held", what)
		}
	}
	read("first visit")
	// the user leaves and comes back
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Win.Go(shell.DestContacts)
	h.Settle()
	read("second visit")
	// the answer of the first visit's read comes now; a new revision would start a second read if the flag were cleared
	svc.held[0]()
	before = svc.jobs
	h.Fake.BumpPresence()
	h.Step()
	if svc.jobs != before {
		t.Fatalf("a read started while the one of this visit is not answered")
	}
	// its own answer frees the flag, and the revision that came meanwhile is read
	svc.held[1]()
	h.Step()
	if svc.jobs != before+1 {
		t.Fatalf("after its answer the pending revision is read: %d jobs started", svc.jobs-before)
	}
}

// The availability follows Snapshot.PresenceRevision: a change of the revision shows what the lane holds, a stand still does not
// read.
func TestAvailabilityIsReadWhenThePresenceRevisionChanges(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	e.hasNot("Available")
	h.Fake.Submit(func(en *app.Env) {
		e.pres.Apply(en.Store, domain.NewPresenceEvent(1, e.a, domain.PresenceAvailable, "sip:602@sip.example.org", 200, ""))
	})
	h.Fake.RunLanes()
	h.Elapse(20000) // time alone shows nothing: no poll
	h.Settle()
	e.hasNot("Alice Martin, 602, Available")
	h.Fake.BumpPresence()
	h.Settle()
	e.has("Alice Martin, 602, Available")
}

// goSource answers from a goroutine of its own, as a source that searches elsewhere may.
type goSource struct{ items []shell.Suggestion }

func (s *goSource) Query(text string, limit int, done func(string, []shell.Suggestion)) {
	items := slices.Clone(s.items)
	go func() { // another goroutine than the UI's
		done(text, items)
	}()
}

// The wrapper reads the screen on the UI goroutine only: its answer may come from another goroutine while the UI goes on (run
// with -race), and it still carries the availability that was known when the question was asked.
func TestSuggestionsDoNotTouchTheScreenFromTheAnswersGoroutine(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Fake.Submit(func(en *app.Env) {
		e.pres.Apply(en.Store, domain.NewPresenceEvent(1, e.a, domain.PresenceAvailable, "sip:602@sip.example.org", 200, ""))
	})
	h.Fake.RunLanes()
	h.Fake.BumpPresence() // the core publishes Snapshot.PresenceRevision after it folded the event into the watches
	h.Settle()
	src := contacts.NewSuggestions(&goSource{items: []shell.Suggestion{{Kind: shell.SuggestContact, Name: "Alice Martin", Address: "602"}}}, e.d)
	got := make(chan []shell.Suggestion, 1)
	src.Query("a", 5, func(_ string, items []shell.Suggestion) { got <- items })
	// the UI goes on, changing the screen's state, while the answer is on its way
	for i := 0; i < 5; i++ {
		h.Win.Go(shell.DestDial)
		h.Settle()
		h.Win.Go(shell.DestContacts)
		h.Settle()
		h.Elapse(600)
	}
	items := <-got
	if len(items) != 1 || items[0].Presence != kit.StatusAvailable {
		t.Fatalf("answer %+v", items)
	}
}

// The suggestions find a contact among the WHOLE book, whatever the Contacts search shows.
func TestSuggestionLookupIsTheWholeBookNotTheSearch(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	if n := e.d.KnownAddresses(); n != 5 {
		t.Fatalf("known addresses %d", n)
	}
	h.Click("Search contacts")
	h.Type("bob")
	h.Settle()
	if e.d.ListedRows() != 1 {
		t.Fatalf("the search shows %d contacts", e.d.ListedRows())
	}
	if n := e.d.KnownAddresses(); n != 5 {
		t.Fatalf("with the search on Bob the lookup holds %d addresses, want the whole book (5)", n)
	}
	// and a book of more than a page, more than the watched 64
	big := open(t, "en", 1040, 800, false, many(200)...)
	if n := big.d.KnownAddresses(); n != 200 {
		t.Fatalf("a book of 200 holds %d addresses", n)
	}
}

// Before the Contacts screen was ever shown, the suggestions pass through unchanged.
func TestSuggestionsWorkBeforeContactsWasEverShown(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	d := contacts.New(h.Win)
	h.Win.Register(d)
	h.Fake.SetContacts(book()...)
	items := []shell.Suggestion{{Kind: shell.SuggestContact, Name: "Alice Martin", Address: "602"}, {Kind: shell.SuggestRecent, Name: "Zed", Address: "1"}}
	src := contacts.NewSuggestions(&stubSource{svc: h.Win, items: items}, d)
	var got []shell.Suggestion
	src.Query("a", 5, func(_ string, s []shell.Suggestion) { got = s })
	h.Step()
	if !slices.Equal(got, items) {
		t.Fatalf("answer %+v, want %+v", got, items)
	}
}

// The wide and the compact list keep the revealed call button out of the 8 DIP scroll bar the list lays over the rows' right edge.
func TestRevealedCallButtonClearsTheScrollBar(t *testing.T) {
	for _, w := range []int{760, 1040} {
		e := open(t, "fr", w, 800, false, bigBook()...)
		e.h.Click("Alice Martin, 602")
		var list, btn ui.Rect
		for _, a := range e.h.TT.AccessAll() {
			switch {
			case a.Role == ui.RoleList && a.Name == "Contacts":
				list = a.Bounds
			case strings.HasPrefix(a.Name, "Appeler Alice Martin") && a.Role == ui.RoleButton && btn.W == 0 && a.Bounds.Y < 600:
				btn = a.Bounds
			}
		}
		if list.W == 0 || btn.W == 0 {
			t.Fatalf("%d: list %v button %v", w, list, btn)
		}
		if gap := list.X + list.W - (btn.X + btn.W); gap < 8+4 {
			t.Errorf("%d: the call button ends %.1f DIPs from the list's edge: the scroll bar (8) is on it or touches it", w, gap)
		}
	}
}

// French typography: a non-breaking space before : ; ! ? and the typographic apostrophe.
func TestFrenchTypography(t *testing.T) {
	for i, e := range contacts.Table() {
		fr := e[1]
		for _, p := range []string{" :", " ;", " !", " ?"} {
			if strings.Contains(fr, p) {
				t.Errorf("key %d: a breaking space before %q in %q", i, p[1:], fr)
			}
		}
		if strings.Contains(fr, "'") {
			t.Errorf("key %d: a straight apostrophe in %q", i, fr)
		}
	}
}

// ---- the delete question and the keyboard (kit Dialog.Opener, RowListState.Focus) ----

// focusButton tabs to the focusable control with this name.
func focusButton(t *testing.T, h *uitest.Harness, name string) {
	t.Helper()
	for i := 0; i < 40 && !h.TT.Focused(name); i++ {
		kittest.Tab(h.TT)
	}
	if !h.TT.Focused(name) {
		t.Fatalf("Tab never reached %q", name)
	}
}

// Asked with the Delete button of the detail, the question gives the keyboard back to that button when it closes without a delete.
func TestDeleteQuestionReturnsTheKeyboardToTheDeleteButton(t *testing.T) {
	for _, how := range []string{"Cancel", "Escape"} {
		t.Run(how, func(t *testing.T) {
			e := open(t, "en", 360, 800, false, book()...)
			h := e.h
			h.Click("Alice Martin, 602")
			focusButton(t, h, "Delete Alice Martin")
			h.Key(0, ui.KeyEnter)
			h.Elapse(300)
			e.has("Delete Alice Martin?")
			if how == "Cancel" {
				h.Click("Cancel")
			} else {
				h.Key(0, ui.KeyEscape)
			}
			h.Elapse(300)
			h.Settle()
			e.hasNot("Delete Alice Martin?")
			if !h.TT.Focused("Delete Alice Martin") {
				t.Errorf("the keyboard is not on the Delete button: %v", h.TT.Texts())
			}
		})
	}
}

// Confirmed from the compact detail, the contact is gone with its button: the keyboard goes to the row now at its index.
func TestDeleteFromTheCompactDetailReturnsTheKeyboardToTheList(t *testing.T) {
	e := open(t, "en", 360, 800, false, book()...)
	h := e.h
	h.Click("Alice Martin, 602")
	focusButton(t, h, "Delete Alice Martin")
	h.Key(0, ui.KeyEnter)
	h.Elapse(300)
	h.Click("Delete") // the confirmation of the question
	h.Lanes()
	h.Settle()
	e.hasNot("Alice Martin, 602")
	if e.d.ShowsDetail() {
		t.Fatal("the detail of a deleted contact stays")
	}
	// the row now at the index (Alice was first: Alina Roy is) holds the keyboard
	if !h.TT.Focused("Alina Roy, 710") {
		t.Fatalf("the keyboard is not on the row now at the index: %v", h.TT.Texts())
	}
	h.Key(0, ui.KeyDown)
	if got := selectedRowName(h); got == "Alina Roy, 710" || got == "" {
		t.Fatalf("the arrows do not move the choice after the delete: %q", got)
	}
}

// Asked with the Delete key of the list, the question returns the keyboard to the list, not to the button of the detail.
func TestDeleteKeyQuestionReturnsTheKeyboardToTheList(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	for i := 0; i < 30 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyBackspace)
	h.Elapse(300)
	e.has("Delete Alice Martin?")
	h.Key(0, ui.KeyEscape)
	h.Elapse(300)
	h.Settle()
	if !h.TT.Focused("Alice Martin, 602") {
		t.Fatalf("the keyboard did not go back to the row: %v", h.TT.Texts())
	}
}

func selectedRowName(h *uitest.Harness) string {
	for _, a := range h.TT.AccessAll() {
		if a.Selected && a.Role == ui.RoleListItem {
			return a.Name
		}
	}
	return ""
}

// The search field keeps the keyboard when the list under it appears and disappears with the matches (the header moves into the
// list and out of it).
func TestSearchKeepsTheKeyboardAcrossNoMatchesAndMatches(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Click("Search contacts")
	h.Type("zzz")
	h.Settle()
	e.has("No contacts match")
	h.Type("z")
	h.Settle()
	a, ok := h.TT.AccessByRole(ui.RoleTextField, "Search contacts")
	if !ok || a.Value != "zzzz" || !h.TT.Focused("Search contacts") {
		t.Fatalf("the field lost the keyboard or the typed text: %+v ok=%v", a, ok)
	}
	for i := 0; i < 4; i++ {
		h.Key(0, ui.KeyBackspace)
	}
	h.Type("al")
	h.Settle()
	a, _ = h.TT.AccessByRole(ui.RoleTextField, "Search contacts")
	if a.Value != "al" || !h.TT.Focused("Search contacts") {
		t.Fatalf("after the list came back: %+v", a)
	}
}

package contacts_test

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/shell"
)

// recentsInner is a suggestion source that has recent calls, as shell.CoreSuggestions does.
type recentsInner struct{ asked int }

func (r *recentsInner) Query(text string, _ int, done func(string, []shell.Suggestion)) {
	done(text, nil)
}
func (r *recentsInner) Recents(limit int, done func([]shell.Recent)) {
	r.asked++
	done([]shell.Recent{{Name: "Carl Dupont", Address: "710"}})
}

// queryOnly has no recent calls.
type queryOnly struct{}

func (queryOnly) Query(text string, _ int, done func(string, []shell.Suggestion)) { done(text, nil) }

// The wrapper that adds the availability to the suggestions of Dial must not hide the recent calls of the source it wraps: Dial finds
// them through shell.RecentSource.
func TestSuggestionsForwardTheRecentCalls(t *testing.T) {
	e := open(t, "en", 1040, 800, false)
	inner := &recentsInner{}
	var src shell.SuggestionSource = contacts.NewSuggestions(inner, e.d)
	rs, ok := src.(shell.RecentSource)
	if !ok {
		t.Fatal("the wrapper is not a shell.RecentSource")
	}
	var got []shell.Recent
	rs.Recents(5, func(r []shell.Recent) { got = r })
	if inner.asked != 1 || len(got) != 1 || got[0].Name != "Carl Dupont" {
		t.Fatalf("recents not forwarded: asked %d, got %v", inner.asked, got)
	}
}

// A wrapped source without recent calls answers an empty list, later (never inline), so the pane can say it has none.
func TestSuggestionsWithoutRecentsAnswerLater(t *testing.T) {
	e := open(t, "en", 1040, 800, false)
	rs := contacts.NewSuggestions(queryOnly{}, e.d)
	answered, n := false, -1
	rs.Recents(5, func(r []shell.Recent) { answered, n = true, len(r) })
	if answered {
		t.Fatal("answered inline")
	}
	e.h.Fake.Settle()
	if !answered || n != 0 {
		t.Fatalf("answered %v with %d recents", answered, n)
	}
}

// New and FocusSearch report whether they did something (shell.Newer and shell.SearchFocuser): Mod+N opens the form once; with the
// form open (the compact layout shows it alone) there is no search field to focus.
func TestNewAndFocusSearchReport(t *testing.T) {
	e := open(t, "en", 360, 800, false, book()...)
	var n shell.Newer = e.d
	var f shell.SearchFocuser = e.d
	if !f.FocusSearch() {
		t.Fatal("the list shows the search field")
	}
	if !n.New() {
		t.Fatal("New did not open the form")
	}
	e.settle()
	if f.FocusSearch() {
		t.Fatal("FocusSearch claims a field while the form covers the list")
	}
	if !e.h.Has(i18n.NewLocalizer(i18n.LanguageFor("en")).T(i18n.ContactName)) {
		t.Fatalf("no form: %v", e.h.TT.Texts())
	}
}

// CanLeave is true with no form or a clean one, false (and a question) with changes; proceed is called once, only by the Discard.
func TestCanLeaveAsksOnlyForChanges(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	calls := 0
	proceed := func() { calls++ }
	if !e.d.CanLeave(proceed) {
		t.Fatal("no form: must be able to leave")
	}
	e.d.AddContact()
	e.settle()
	if !e.d.CanLeave(proceed) {
		t.Fatal("an empty form is not unsaved work")
	}
	e.h.Type("Zed")
	if e.d.CanLeave(proceed) {
		t.Fatal("a form with changes must not be left")
	}
	e.settle()
	if calls != 0 || !e.h.Has("Discard your changes?") {
		t.Fatalf("calls %d, question shown %v", calls, e.h.Has("Discard your changes?"))
	}
	e.h.Click("Keep editing")
	if calls != 0 {
		t.Fatal("Keep editing went on")
	}
	e.d.CanLeave(proceed)
	e.settle()
	e.h.Click("Discard changes")
	if calls != 1 {
		t.Fatalf("Discard called proceed %d times", calls)
	}
}

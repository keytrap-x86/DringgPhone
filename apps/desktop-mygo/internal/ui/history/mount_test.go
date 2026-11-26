package history_test

import (
	"testing"

	"dringgphone/desktop/internal/ui/shell"
)

// FocusSearch reports whether it had a field to focus (shell.SearchFocuser): the list has it, the compact detail of a call covers it.
func TestFocusSearchReports(t *testing.T) {
	e := open(t, "en", 360, 800, false, people())
	var f shell.SearchFocuser = e.d
	if !f.FocusSearch() {
		t.Fatal("the list shows the search field")
	}
	e.h.Click("Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted")
	if !e.d.ShowsDetail() {
		t.Fatalf("no detail: %v", e.h.TT.Texts())
	}
	if f.FocusSearch() {
		t.Fatal("FocusSearch claims a field while the detail covers the list")
	}
}

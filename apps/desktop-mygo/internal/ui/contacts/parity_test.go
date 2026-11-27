package contacts_test

import (
	"testing"

	"dringgphone/desktop/internal/ui/shell"
)

// A call from Contacts places one call and leaves the Dial draft alone (UI-180). Contacts passes no explicit account; the application
// resolves that to the Dial selection (UI-085, UI-179), as checked by the application and mounted-window account tests.
func TestContactCallKeepsTheDialDraft(t *testing.T) {
	e := open(t, "en", 1040, 800, false, book()...)
	h := e.h
	h.Win.Go(shell.DestDial)
	h.Settle()
	h.Dial.Prefill("123")
	h.Settle()
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Click("Call Bob Durand")
	h.Lanes()
	if got := count(h.Fake.EngineCalls(), "makeCall"); got != 1 {
		t.Fatalf("engine calls %v", h.Fake.EngineCalls())
	}
	if got := h.Dial.Text(); got != "123" {
		t.Fatalf("the Dial draft is %q, want 123", got)
	}
}

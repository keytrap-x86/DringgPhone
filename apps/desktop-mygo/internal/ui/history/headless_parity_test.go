package history_test

import (
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
	"slices"
	"testing"
)

// Two actual pointer presses on the row activate its call-back path, rather
// than merely opening a detail or relying on the keyboard activation callback.
// Parity rows: UI-157.
func TestDoubleClickHistoryPlacesTheRowsCall(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	name := "Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted"
	r, ok := h.TT.Find(name)
	if !ok {
		t.Fatal("no Alice row")
	}
	h.TT.ClickAt(r.X+r.W/3, r.Y+4)
	h.Step()
	if len(h.Fake.Asked()) != 0 {
		t.Fatalf("single click dialed: %v", h.Fake.Asked())
	}
	h.TT.ClickAt(r.X+r.W/3, r.Y+4)
	h.Step()
	h.Lanes()
	if !slices.Equal(h.Fake.Asked(), []string{"place sip:602@sip.example.org"}) {
		t.Fatalf("double click asked %v", h.Fake.Asked())
	}
}

// The loading state is drawn before the queued database read answers.
// Parity rows: UI-164.
func TestHistoryLoadingBeforeItsLaneAnswers(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	h.Win.Register(history.New(h.Win))
	h.Win.Go(shell.DestHistory)
	h.Step()
	if a, ok := h.TT.AccessByRole(ui.RoleStatus, "Loading…"); !ok || a.Bounds.W == 0 {
		t.Fatalf("no pending-read status: %v", h.TT.Texts())
	}
	h.Lanes()
	h.Settle()
	if h.Has("Loading…") || !h.Has("No calls yet") {
		t.Fatalf("read did not replace loading: %v", h.TT.Texts())
	}
	stopped := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	stopped.Fake.Rig.Store.Shutdown()
	stopped.Fake.Publish()
	stopped.Win.Register(history.New(stopped.Win))
	stopped.Win.Go(shell.DestHistory)
	stopped.Step()
	if _, ok := stopped.TT.AccessByRole(ui.RoleStatus, "Call history is available once the phone engine has started."); !ok {
		t.Fatalf("stopped engine lacks loading caption: %v", stopped.TT.Texts())
	}
}

// The list scrolls independently; the search field remains fixed while rows far
// from the top become visible.
// Parity rows: UI-166.
func TestHistoryScrollKeepsItsHeaderFixed(t *testing.T) {
	seen := map[int]bool{}
	e := openWith(t, "en", 1040, 800, false, many(50), history.WithRowObserver(func(i int) { seen[i] = true }))
	h := e.h
	before, ok := h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if !ok {
		t.Fatal("search absent")
	}
	clear(seen)
	h.TT.Scroll(330, 400, 0, 10000)
	h.Elapse(800)
	after, ok := h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if !ok || before.Bounds != after.Bounds {
		t.Fatalf("main header scrolled: %+v -> %+v", before.Bounds, after.Bounds)
	}
	far := false
	for i := range seen {
		far = far || i > 20
	}
	if !far {
		t.Fatalf("list did not scroll: %v", seen)
	}
}

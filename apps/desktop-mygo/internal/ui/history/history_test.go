package history_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// noon is the instant the tests start at: 2025-03-12 12:00 UTC. The zone of the machine is never read (WithUTCOffset).
const noon = int64(1741780800)

func utc(domain.Timestamp) int32 { return 0 }

type env struct {
	h *uitest.Harness
	d *history.Dest
	a domain.AccountID
}

func ts(secs int64) domain.Option[domain.Timestamp] {
	return domain.Some(domain.TimestampFromSecs(secs))
}

// entry builds a history row.
func entry(id int64, dir domain.CallDirection, answered, missed bool, uri, display string, at int64) domain.HistoryEntry {
	e := domain.HistoryEntry{ID: id, Direction: dir, Answered: answered, Missed: missed, RemoteURI: uri, RemoteDisplay: display, StartedAt: ts(at), Srtp: answered,
		AccountLabel: "alice@sip.example.org"}
	if answered {
		e.DurationSecs = 134
	}
	return e
}

func people() []domain.HistoryEntry {
	return []domain.HistoryEntry{
		entry(9, domain.DirectionIncoming, false, true, "sip:+33456789012@sip.example.org", "Bob Durand", noon-3*3600),
		entry(8, domain.DirectionOutgoing, true, false, "sip:602@sip.example.org", "Alice Martin", noon-4*3600),
		entry(7, domain.DirectionIncoming, true, false, "sip:710@sip.example.org", "Carl Dupont", noon-5*3600),
		entry(6, domain.DirectionIncoming, false, true, "sip:+33123456789@sip.example.org", "", noon-26*3600),
		entry(5, domain.DirectionIncoming, false, false, "sip:999@sip.example.org", "Dave Noel", noon-27*3600),
		entry(4, domain.DirectionIncoming, true, false, "sip:602@sip.example.org", "Alice Martin", noon-7*24*3600),
	}
}

// open draws History in a window of the given size with the given rows.
func open(t *testing.T, lang string, w, hh int, dark bool, rows []domain.HistoryEntry) *env {
	t.Helper()
	return openWith(t, lang, w, hh, dark, rows)
}

func openWith(t *testing.T, lang string, w, hh int, dark bool, rows []domain.HistoryEntry, opts ...history.Option) *env {
	t.Helper()
	return openUI(t, uitest.Options{Lang: lang, W: w, H: hh, Dark: dark}, rows, opts...)
}

// openUI is openWith with every option of the harness (the OS of the chrome, for one).
func openUI(t *testing.T, o uitest.Options, rows []domain.HistoryEntry, opts ...history.Option) *env {
	t.Helper()
	h := uitest.New(t, o)
	a := uitest.Office(h)
	h.Fake.Advance(noon - 1000)
	d := history.New(h.Win, append([]history.Option{history.WithUTCOffset(utc)}, opts...)...)
	h.Win.Register(d)
	h.Fake.Rig.Engine.SetHistory(rows)
	h.Win.Go(shell.DestHistory)
	h.Settle()
	return &env{h: h, d: d, a: a}
}

func (e *env) loc() i18n.Localizer { return e.h.Fake.Localizer() }

func count(calls []string, prefix string) (n int) {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// Parity rows: UI-154.
func TestRowsGroupsAndWords(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	for _, want := range []string{"History", "Today", "Yesterday", "March 5, 2025", "Bob Durand", "Alice Martin", "Carl Dupont", "Missed", "Not answered", "Dave Noel"} {
		if !e.h.Has(want) {
			t.Errorf("missing %q in %v", want, e.h.TT.Texts())
		}
	}
	if !e.h.Has("09:00") || !e.h.Has("08:00") {
		t.Errorf("times missing: %v", e.h.TT.Texts())
	}
	// the call without a name is read from its number (a row's own text, not only its accessible name)
	if !e.h.Has("+33 1 23 45 67 89") && !e.h.Has("+33123456789") {
		t.Errorf("the call without a name is not listed under its number: %v", e.h.TT.Texts())
	}
	kittest.AssertAllNamed(t, e.h.TT)
}

func TestFrenchTexts(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, people())
	for _, want := range []string{"Historique", "Aujourd’hui", "Hier", "Manqué", "Sans réponse", "Tous", "Manqués"} {
		if !e.h.Has(want) {
			t.Errorf("missing %q in %v", want, e.h.TT.Texts())
		}
	}
}

func TestFilterAndSearch(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Click("Missed") // the segment, not the row word: the segment is the control
	if h.Has("Carl Dupont") || h.Has("Alice Martin") || !h.Has("Bob Durand") {
		t.Fatalf("missed filter: %v", h.TT.Texts())
	}
	h.Click("All")
	if !h.Has("Carl Dupont") {
		t.Fatalf("all: %v", h.TT.Texts())
	}
	h.Click("Search history")
	h.Type("alice")
	h.Elapse(50)
	if h.Has("Bob Durand") || !h.Has("Alice Martin") {
		t.Fatalf("search by name: %v", h.TT.Texts())
	}
	// a number, with or without the spaces
	h.Click("Clear search")
	h.Click("Search history")
	h.Type("33 4 56")
	h.Elapse(50)
	if !h.Has("Bob Durand") || h.Has("Alice Martin") {
		t.Fatalf("search by number: %v", h.TT.Texts())
	}
	h.Click("Clear search")
	h.Click("Search history")
	h.Type("zzz")
	h.Elapse(50)
	if !h.Has("No calls match your search.") {
		t.Fatalf("no match: %v", h.TT.Texts())
	}
	// the missed filter says so when there is none
	h.Click("Clear search")
	h.Click("Missed")
	e.h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{people()[1]})
	h.Fake.Send(domain.NewHistoryChangedEvent())
	h.Settle()
	if !h.Has("No missed calls.") {
		t.Fatalf("no missed: %v", h.TT.Texts())
	}
}

func many(n int) []domain.HistoryEntry {
	out := make([]domain.HistoryEntry, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, entry(int64(n-i), domain.DirectionOutgoing, i%3 != 0, false, fmt.Sprintf("sip:%04d@sip.example.org", i), fmt.Sprintf("Person %04d", i), noon-int64(i)*600))
	}
	return out
}

// Parity rows: UI-152, UI-153.
func TestPagingAndShowOlder(t *testing.T) {
	e := open(t, "en", 1040, 800, false, many(120))
	h := e.h
	if n := count(h.Fake.Rig.Engine.DBCalls(), "history:"); n == 0 {
		t.Fatal("the history was not read")
	}
	older := e.loc().Tr(i18n.ShowOlderCallsCount, i18n.A("shown", 50), i18n.A("total", 120))
	if !h.Has("Show older calls") || !h.Has("50 of 120 calls shown") {
		t.Fatalf("no paging button: %v", h.TT.Texts())
	}
	if err := h.TT.Click(older); err != nil {
		t.Fatal(err)
	}
	h.Settle()
	if !h.Has("100 of 120 calls shown") {
		t.Fatalf("second page: %v", h.TT.Texts())
	}
	if !slices.Contains(h.Fake.Rig.Engine.DBCalls(), "history:50:50") {
		t.Fatalf("the second page was not asked for: %v", h.Fake.Rig.Engine.DBCalls())
	}
	h.Click(e.loc().Tr(i18n.ShowOlderCallsCount, i18n.A("shown", 100), i18n.A("total", 120)))
	h.Settle()
	if h.Has("Show older calls") {
		t.Fatalf("all pages are read, the button stays: %v", h.TT.Texts())
	}
}

// A long history builds the rows in view only, never the whole list. (A frame may build the same rows several times, layout passes
// of the toolkit's list: what counts is how many different rows it asks for.)
func TestThousandRowsBuildTheVisibleOnes(t *testing.T) {
	seen := map[int]bool{}
	e := openWith(t, "en", 1040, 800, false, many(1000), history.WithRowObserver(func(i int) { seen[i] = true }))
	h := e.h
	for i := 0; i < 19; i++ {
		shown := 50 * (i + 1)
		name := e.loc().Tr(i18n.ShowOlderCallsCount, i18n.A("shown", shown), i18n.A("total", 1000))
		if err := h.TT.Click(name); err != nil {
			t.Fatalf("page %d: %v", i, err)
		}
		h.Settle()
	}
	if h.Has("Show older calls") {
		t.Fatalf("not all pages: %v", h.TT.Texts())
	}
	distinct := func(what string) {
		t.Helper()
		if n := len(seen); n == 0 || n > 30 {
			t.Fatalf("%s: a frame of a 1000-call history asked for %d different rows", what, n)
		}
		clear(seen)
	}
	clear(seen)
	h.TT.Frame()
	distinct("idle")
	for _, dy := range []float32{100, 4000, 20000, -50000} {
		h.TT.Scroll(330, 400, 0, dy)
		clear(seen)
		h.TT.Frame()
		if dy == 20000 { // the scroll really moved the list: rows far from the top are built
			far := false
			for i := range seen {
				far = far || i > 100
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
	kittest.AssertAllNamed(t, h.TT)
}

// Parity rows: UI-156.
func TestCallBackPlacesOneCallOnTheEntrysAccount(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	uitest.Office(h)
	home, homeUUID := h.Fake.AddAccount("Home", "bob", "home.example.org")
	h.Fake.Register(home)
	h.Fake.Advance(noon - 1000)
	d := history.New(h.Win, history.WithUTCOffset(utc))
	h.Win.Register(d)
	rows := people()
	rows[0].AccountUUID = domain.Some(homeUUID)
	h.Fake.Rig.Engine.SetHistory(rows)
	h.Win.Go(shell.DestHistory)
	h.Settle()

	h.Click("Call back Bob Durand")
	h.Click("Call back Bob Durand")
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"place sip:+33456789012@sip.example.org"}) {
		t.Fatalf("asked %v", got)
	}
	if n := count(h.Fake.EngineCalls(), "makeCall"); n != 0 {
		t.Fatalf("the engine was reached from the UI goroutine: %v", h.Fake.EngineCalls())
	}
	h.Lanes()
	calls := h.Fake.EngineCalls()
	want := fmt.Sprintf("makeCall:%d:sip:+33456789012@sip.example.org", home)
	if !slices.Contains(calls, want) || count(calls, "makeCall") != 1 {
		t.Fatalf("engine calls %v, want %q once", calls, want)
	}
	h.CallAppears()
	if h.Win.Current() != shell.DestCalls {
		t.Errorf("a placed call shows Calls, on %v", h.Win.Current())
	}
}

// Parity rows: UI-158, UI-247.
func TestEnterOnARowCallsBack(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	for i := 0; i < 20 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	if !focusedList(h) {
		t.Fatal("the list never took the focus")
	}
	h.Key(0, ui.KeyDown) // the list holds the choice: Bob first
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); len(got) != 1 || got[0] != "place sip:+33456789012@sip.example.org" {
		t.Fatalf("asked %v", got)
	}
	// a held Enter (auto repeat) is not a second call
	h.TT.KeyRepeat(0, ui.KeyEnter)
	if got := h.Fake.Asked(); len(got) != 1 {
		t.Fatalf("auto repeat placed again: %v", got)
	}
}

// Parity rows: UI-156.
func TestCallBackReasonWhenItCannot(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	h.Fake.AddAccount("Office", "alice", "sip.example.org") // saved, never registered
	h.Fake.Advance(noon - 1000)
	d := history.New(h.Win, history.WithUTCOffset(utc))
	h.Win.Register(d)
	h.Fake.Rig.Engine.SetHistory(people())
	h.Win.Go(shell.DestHistory)
	h.Settle()
	h.Click(`Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted`) // choose the row
	s := h.Win.Snapshot().State
	reason, ok := present.CallDisabledReason(h.Fake.Localizer(), s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, "sip:602@sip.example.org", false, 0).Get()
	if !ok || !h.Has(reason) {
		t.Fatalf("the detail does not say why Call back is off (%q): %v", reason, h.TT.Texts())
	}
	// the row's own button says it as a warning, and asks nothing
	if _, ok := h.TT.AccessByRole(ui.RoleAlert, reason); ok {
		t.Fatal("the warning was there before anything was pressed")
	}
	h.Click("Call back Alice Martin") // the first one is the row's: the detail's is disabled
	if got := h.Fake.Asked(); len(got) != 0 {
		t.Fatalf("asked %v", got)
	}
	if _, ok := h.TT.AccessByRole(ui.RoleAlert, reason); !ok {
		t.Fatalf("the refusal is not an alert: %v", h.TT.Texts())
	}
}

// Parity rows: UI-162, UI-242.
func TestClearAllAsksFirst(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Click("Clear history…")
	if !h.Has("Clear call history?") {
		t.Fatalf("no confirmation: %v", h.TT.Texts())
	}
	h.Click("Cancel")
	h.Settle()
	if h.Has("Clear call history?") || count(h.Fake.Rig.Engine.DBCalls(), "clearHistory") != 0 || !h.Has("Bob Durand") {
		t.Fatal("Cancel did not keep the calls")
	}
	// Escape keeps them as well
	h.Click("Clear history…")
	h.Key(0, ui.KeyEscape)
	h.Settle()
	if h.Has("Clear call history?") || count(h.Fake.Rig.Engine.DBCalls(), "clearHistory") != 0 {
		t.Fatal("Escape did not keep the calls")
	}
	h.Click("Clear history…")
	h.Click("Clear history")
	h.Lanes()
	h.Settle()
	if count(h.Fake.Rig.Engine.DBCalls(), "clearHistory") != 1 {
		t.Fatalf("db %v", h.Fake.Rig.Engine.DBCalls())
	}
	if !h.Has("No calls yet") || h.Has("Bob Durand") {
		t.Fatalf("empty state: %v", h.TT.Texts())
	}
}

// Parity rows: UI-152.
func TestReloadOnRevisionChange(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	n := count(h.Fake.Rig.Engine.DBCalls(), "history:")
	rows := append([]domain.HistoryEntry{entry(10, domain.DirectionIncoming, true, false, "sip:777@sip.example.org", "Zoe Petit", noon-60)}, people()...)
	h.Fake.Rig.Engine.SetHistory(rows)
	h.Fake.Send(domain.NewHistoryChangedEvent())
	h.Settle()
	if !h.Has("Zoe Petit") {
		t.Fatalf("a changed history is not read again: %v", h.TT.Texts())
	}
	if count(h.Fake.Rig.Engine.DBCalls(), "history:") <= n {
		t.Fatal("no read")
	}
}

// Parity rows: UI-163.
func TestNotRecordedWithoutDatabase(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	h.Fake.Rig = wiring.NewUnstartedRigIn(h.Fake.Localizer()) // a database that is not configured, known from the start
	h.Fake.Rig.Engine.SetPersistence(domain.PersistenceDisabled())
	h.Fake.Rig.Store.Start()
	uitest.Office(h)
	d := history.New(h.Win, history.WithUTCOffset(utc))
	h.Win.Register(d)
	h.Win.Go(shell.DestHistory)
	h.Settle()
	loc := h.Fake.Localizer()
	if !h.Has(loc.T(i18n.CallsNotRecorded)) || !h.Has(loc.T(i18n.HistoryNoDatabase)) {
		t.Fatalf("texts %v", h.TT.Texts())
	}
	if h.Has("No calls yet") || h.Has("Search name or number") {
		t.Fatal("a list or an empty state next to the explanation")
	}
	kittest.AssertAllNamed(t, h.TT)
}

// Parity rows: UI-165.
func TestEmptyState(t *testing.T) {
	e := open(t, "fr", 1040, 800, false, nil)
	if !e.h.Has("Aucun appel pour le moment") {
		t.Fatalf("texts %v", e.h.TT.Texts())
	}
}

// The keys: Delete and Mod+C act on the list's row only; typed in the search field they are the field's.
func TestKeysActOnTheListNotOnTheField(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	field := func() string {
		a, ok := h.TT.AccessByRole(ui.RoleTextField, "Search history")
		if !ok {
			t.Fatal("no search field")
		}
		return a.Value
	}
	h.Click("Search history")
	h.Type("bob")
	h.Key(0, ui.KeyBackspace) // erases a letter of the field, deletes no call
	if got := field(); got != "bo" {
		t.Fatalf("Backspace in the field left %q", got)
	}
	h.Key(0, ui.KeyDelete)
	h.Key(ui.Super, ui.KeyA)
	h.Key(ui.Super, ui.KeyC) // copies the field's text, not a number
	if got := h.TT.Clipboard(); got != "bo" {
		t.Fatalf("Mod+C in the field copied %q", got)
	}
	if count(h.Fake.Rig.Engine.DBCalls(), "deleteHistoryEntry") != 0 {
		t.Fatalf("a key typed in the search field deleted a call: %v", h.Fake.Rig.Engine.DBCalls())
	}
	h.Click("Clear search")
	// choose a row and press the keys on the list
	for i := 0; i < 20 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyDown)
	h.Key(ui.Super, ui.KeyC)
	if got := h.TT.Clipboard(); got != "+33456789012@sip.example.org" {
		t.Fatalf("clipboard %q, want the number of the first call", got)
	}
	h.Key(0, ui.KeyBackspace) // the Delete key of a Mac
	h.Lanes()
	h.Settle()
	if !slices.Contains(h.Fake.Rig.Engine.DBCalls(), "deleteHistoryEntry:9") {
		t.Fatalf("the focused row was not deleted: %v", h.Fake.Rig.Engine.DBCalls())
	}
}

func focusedList(h *uitest.Harness) bool {
	for _, a := range h.TT.AccessAll() {
		if a.Name == "Call history" && a.Focused {
			return true
		}
	}
	return false
}

func TestModFFocusesSearch(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	e.h.Key(ui.Super, ui.KeyF)
	e.h.Elapse(50)
	if !e.h.TT.Focused("Search history") {
		t.Fatalf("the search field has no focus")
	}
}

func TestCompactTapOpensTheCallAndBackReturns(t *testing.T) {
	e := open(t, "en", 360, 800, false, people())
	h := e.h
	if e.d.ShowsDetail() {
		t.Fatal("detail first")
	}
	h.Click("Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted")
	if !e.d.ShowsDetail() || !h.Has("Call back") || !h.Has("Delete") {
		t.Fatalf("a tap does not open the call: %v", h.TT.Texts())
	}
	// Escape pops the stack
	h.Key(0, ui.KeyEscape)
	if e.d.ShowsDetail() || !h.Has("Bob Durand") {
		t.Fatalf("escape: %v", h.TT.Texts())
	}
	h.Click("Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted")
	h.Click("Back to history")
	if e.d.ShowsDetail() {
		t.Fatal("back did nothing")
	}
	// the keys move the choice and never open a call
	h.Key(0, ui.KeyDown)
	if e.d.ShowsDetail() {
		t.Fatal("a key opened the detail")
	}
	kittest.AssertAllNamed(t, h.TT)
}

func TestCompactCallBackButtonDoesNotOpenTheDetail(t *testing.T) {
	e := open(t, "en", 360, 800, false, people())
	e.h.Click("Call back Bob Durand")
	if e.d.ShowsDetail() {
		t.Fatal("the call-back press also opened the call")
	}
	if got := e.h.Fake.Asked(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
}

// Parity rows: UI-155, UI-160.
func TestDetailShowsWhoWhenAndAccount(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Click("Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted")
	for _, want := range []string{"Address", "Account", "Date and time", "Duration", "02:14", "Today at 08:00", "Encrypted (SRTP)", "Call back", "Copy number", "Delete"} {
		if !h.Has(want) {
			t.Errorf("detail lacks %q: %v", want, h.TT.Texts())
		}
	}
	h.Click("Copy number")
	if got := h.TT.Clipboard(); got != "602@sip.example.org" {
		t.Fatalf("copied %q", got)
	}
	if !h.Has(e.loc().T(i18n.NumberCopied)) {
		t.Fatalf("clipboard confirmation missing: %v", h.TT.Texts())
	}
}

func TestStringsHaveBothLanguages(t *testing.T) {
	for i, e := range history.Table() {
		if e[0] == "" || e[1] == "" {
			t.Errorf("key %d lacks a language: %v", i, e)
		}
	}
}

func TestWindowAndMacShortcutsAreListed(t *testing.T) {
	e := open(t, "en", 1040, 800, false, nil)
	loc := e.loc()
	for _, os := range []string{"darwin", "windows", "linux"} {
		sc := e.d.Shortcuts(kit.OS(os), loc)
		if len(sc) != 3 {
			t.Fatalf("%s: %d shortcuts", os, len(sc))
		}
		for _, s := range sc {
			if s.Label == "" || len(s.Caps) == 0 || s.Run == nil {
				t.Errorf("%s: incomplete shortcut %+v", os, s)
			}
		}
	}
}

// Home and End move the choice to the first and the last row; Enter on them calls them back. End on the last loaded row reads
// the next page.
// Parity rows: UI-153, UI-158, UI-247.
func TestHomeEndAndTheNextPageOnEnd(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	for i := 0; i < 20 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	h.Key(0, ui.KeyEnd)
	h.Key(0, ui.KeyEnter)
	if got := h.Fake.Asked(); !slices.Equal(got, []string{"place sip:602@sip.example.org"}) {
		t.Fatalf("End then Enter: %v", got)
	}
	h.Lanes() // the call is placed and Calls shows; come back
	h.Win.Go(shell.DestHistory)
	h.Settle()
	h2 := open(t, "en", 1040, 800, false, people())
	for i := 0; i < 20 && !focusedList(h2.h); i++ {
		kittest.Tab(h2.h.TT)
	}
	h2.h.Key(0, ui.KeyEnd)
	h2.h.Key(0, ui.KeyHome)
	h2.h.Key(0, ui.KeyEnter)
	if got := h2.h.Fake.Asked(); !slices.Equal(got, []string{"place sip:+33456789012@sip.example.org"}) {
		t.Fatalf("Home then Enter: %v", got)
	}

	// a long history: End reaches the last loaded row, which reads the next page
	m := open(t, "en", 1040, 800, false, many(120))
	for i := 0; i < 20 && !focusedList(m.h); i++ {
		kittest.Tab(m.h.TT)
	}
	if slices.Contains(m.h.Fake.Rig.Engine.DBCalls(), "history:50:50") {
		t.Fatal("the second page was read before it was needed")
	}
	m.h.Key(0, ui.KeyEnd)
	m.h.Settle()
	if !slices.Contains(m.h.Fake.Rig.Engine.DBCalls(), "history:50:50") || !m.h.Has("100 of 120 calls shown") {
		t.Fatalf("End on the last loaded row did not read the next page: %v", m.h.Fake.Rig.Engine.DBCalls())
	}
}

// Showing History acknowledges the missed calls (the shell does it: the badge goes).
func TestShowingHistoryClearsTheMissedBadge(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	a := uitest.Office(h)
	h.Fake.Advance(noon - 1000)
	d := history.New(h.Win, history.WithUTCOffset(utc))
	h.Win.Register(d)
	h.Fake.Incoming(20, a, uitest.Bob)
	h.Fake.End(20, a, uitest.Bob, domain.DirectionIncoming, 487, "Request Terminated")
	h.Settle()
	if n := len(h.Win.Snapshot().State.MissedCalls); n != 1 {
		t.Fatalf("missed calls %d", n)
	}
	h.Win.Go(shell.DestHistory)
	h.Settle()
	if n := len(h.Win.Snapshot().State.MissedCalls); n != 0 {
		t.Fatalf("the missed calls were not acknowledged: %d", n)
	}
}

// What the list saw of the keyboard does not outlive it: in the compact layout a tap shows the call and the list is not built.
func TestCompactDetailTakesNoListKeysAndNoSearchFocus(t *testing.T) {
	e := open(t, "en", 360, 800, false, people())
	h := e.h
	for i := 0; i < 20 && !focusedList(h); i++ {
		kittest.Tab(h.TT) // the list has the keyboard focus when the tap comes
	}
	h.Key(0, ui.KeyDown)
	h.Click("Missed, Bob Durand, account alice@sip.example.org, Today at 09:00")
	if !e.d.ShowsDetail() {
		t.Fatal("no detail")
	}
	h.Key(0, ui.KeyBackspace)
	h.Key(0, ui.KeyDelete)
	h.Key(ui.Super, ui.KeyC)
	h.Lanes()
	if count(h.Fake.Rig.Engine.DBCalls(), "deleteHistoryEntry") != 0 {
		t.Fatalf("a key deleted the call being viewed: %v", h.Fake.Rig.Engine.DBCalls())
	}
	if h.TT.Clipboard() != "" {
		t.Fatalf("Mod+C copied %q in the detail", h.TT.Clipboard())
	}
	h.Key(ui.Super, ui.KeyF) // there is no field here
	h.Click("Back to history")
	h.Elapse(100)
	if h.TT.Focused("Search history") {
		t.Fatal("the search field took the focus asked for while it was not on screen")
	}
}

// Mod+F with no field on screen (an empty history) is not kept for later.
func TestSearchFocusIsNotKeptWithoutAField(t *testing.T) {
	e := open(t, "en", 1040, 800, false, nil)
	e.h.Key(ui.Super, ui.KeyF)
	e.h.Elapse(50)
	e.h.Fake.Rig.Engine.SetHistory(people())
	e.h.Fake.Send(domain.NewHistoryChangedEvent())
	e.h.Settle()
	if e.h.TT.Focused("Search history") {
		t.Fatal("a Mod+F asked for while there was no field took the focus later")
	}
}

func TestEmptyStateActionOpensDial(t *testing.T) {
	e := open(t, "en", 1040, 800, false, nil)
	kittest.Snapshot(t, e.h.TT, "desktop_history_empty")
	if !e.h.Has("Open Keypad") {
		t.Fatalf("missing Open Keypad button in empty history: %v", e.h.TT.Texts())
	}
	e.h.Click("Open Keypad")
	e.h.Settle()
	if e.h.Win.Current() != shell.DestDial {
		t.Fatalf("current destination = %v, want DestDial", e.h.Win.Current())
	}
}

func TestDeleteButtonDisablesWhileDeleting(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	loc := e.loc()
	h.Click("Bob Durand")
	h.Settle()
	delLabel := loc.Tr(i18n.DeleteCallFromHistory, i18n.A("name", "Bob Durand"))
	n, ok := h.TT.AccessByRole(ui.RoleButton, delLabel)
	if !ok {
		t.Fatalf("missing delete button %q", delLabel)
	}
	if n.Disabled {
		t.Fatal("delete button should start enabled")
	}
	// Click without draining the slow lane so deleting stays in flight.
	h.TT.ClickAt(n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2)
	h.Step()
	h.Step()
	n2, ok := h.TT.AccessByRole(ui.RoleButton, delLabel)
	if !ok {
		t.Fatalf("delete button disappeared while deleting")
	}
	if !n2.Disabled {
		t.Fatal("delete button should be disabled while deleting is in flight")
	}
	// A second click while deleting does not queue a second delete.
	h.TT.ClickAt(n2.Bounds.X+n2.Bounds.W/2, n2.Bounds.Y+n2.Bounds.H/2)
	h.Lanes()
	h.Settle()
	if got := count(h.Fake.Rig.Engine.DBCalls(), "deleteHistoryEntry"); got != 1 {
		t.Fatalf("deleteHistoryEntry called %d times, want 1", got)
	}
}


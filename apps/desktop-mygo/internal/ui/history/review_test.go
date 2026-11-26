package history_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/wiring"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

func focusList(h *uitest.Harness) {
	h.T.Helper()
	for i := 0; i < 20 && !focusedList(h); i++ {
		kittest.Tab(h.TT)
	}
	if !focusedList(h) {
		h.T.Fatal("the list never took the focus")
	}
}

// selectedRow is the accessible name of the row the list has chosen ("" when none).
func selectedRow(h *uitest.Harness) string {
	for _, a := range h.TT.AccessAll() {
		if a.Selected && a.Role == ui.RoleListItem {
			return a.Name
		}
	}
	return ""
}

func deletes(e *env) int { return count(e.h.Fake.Rig.Engine.DBCalls(), "deleteHistoryEntry") }

// A held Delete key repeats; the list chooses the neighbour after every delete, so a repeat used to delete call after call with
// no confirmation. One PRESS deletes one call, on every OS's key.
func TestHeldDeleteKeyDeletesOneCall(t *testing.T) {
	for _, c := range []struct {
		os  kit.OS
		key ui.Key
	}{{kit.Darwin, ui.KeyBackspace}, {kit.Windows, ui.KeyDelete}, {kit.Linux, ui.KeyDelete}} {
		t.Run(string(c.os), func(t *testing.T) {
			e := openUI(t, uitest.Options{Lang: "en", W: 1040, H: 800, OS: c.os}, people())
			h := e.h
			focusList(h)
			h.Key(0, ui.KeyDown)
			h.TT.KeyDown(c.key)
			h.Step()
			for i := 0; i < 6; i++ {
				h.Lanes() // the delete is done and shown, the neighbour is chosen: the next repeat would delete it
				h.TT.KeyRepeat(0, c.key)
				h.Step()
			}
			h.Lanes()
			h.TT.KeyUp(c.key)
			h.Step()
			if n := deletes(e); n != 1 {
				t.Fatalf("a held key deleted %d calls: %v", n, h.Fake.Rig.Engine.DBCalls())
			}
			// the next PRESS is a new decision: it deletes the call the list moved to
			h.Key(0, c.key)
			h.Lanes()
			if n := deletes(e); n != 2 {
				t.Fatalf("a second press deleted %d calls in all, want 2", n)
			}
		})
	}
}

// Two presses while the first delete is still on the lane delete once.
func TestDeletePressedTwiceBeforeTheLaneAnswersDeletesOnce(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	focusList(h)
	h.Key(0, ui.KeyDown)
	h.Key(0, ui.KeyBackspace)
	h.Key(0, ui.KeyBackspace)
	h.Lanes()
	if n := deletes(e); n != 1 {
		t.Fatalf("%d deletes: %v", n, h.Fake.Rig.Engine.DBCalls())
	}
}

// After a delete the list chooses the call now at the index and keeps the keyboard; the detail pane follows in the same frame:
// never the deleted call, never the "select a call" placeholder while calls are listed.
// Parity rows: UI-161, UI-276.
func TestDeleteOneThenTheSelectionMoves(t *testing.T) {
	const bobRow = "Missed, Bob Durand, account alice@sip.example.org, Today at 09:00"
	const aliceRow = "Outgoing, Alice Martin, account alice@sip.example.org, Today at 08:00, duration 02:14, encrypted"
	const placeholder = "Select a call to see its details"
	check := func(t *testing.T, e *env, when string) {
		t.Helper()
		h := e.h
		if got := selectedRow(h); got != aliceRow {
			t.Errorf("%s: the chosen row is %q, want Alice Martin's", when, got)
		}
		if h.Has("Bob Durand") || h.Has("Delete call with Bob Durand from history") {
			t.Errorf("%s: the deleted call is still on screen: %v", when, h.TT.Texts())
		}
		if h.Has(placeholder) {
			t.Errorf("%s: the detail shows the placeholder next to a chosen call", when)
		}
	}
	t.Run("wide, keyboard", func(t *testing.T) {
		e := open(t, "en", 1040, 800, false, people())
		h := e.h
		focusList(h)
		h.Key(0, ui.KeyDown)
		if got := selectedRow(h); got != bobRow {
			t.Fatalf("before: %q", got)
		}
		h.Key(0, ui.KeyBackspace)
		// the frame that shows the result of the delete, and nothing else
		h.Fake.RunLanes()
		h.Fake.PumpUI()
		h.TT.Frame()
		check(t, e, "first frame after the delete")
		if !h.Has("Delete call with Alice Martin from history") {
			t.Errorf("the detail pane does not show Alice Martin: %v", h.TT.Texts())
		}
		if !h.TT.Focused(aliceRow) {
			t.Error("the keyboard is not on the row now at the index in the first frame")
		}
		h.Settle()
		check(t, e, "settled")
		if !h.TT.Focused(aliceRow) {
			t.Errorf("the focus is not on the row now at the index")
		}
	})
	t.Run("wide, detail button", func(t *testing.T) {
		e := open(t, "en", 1040, 800, false, people())
		h := e.h
		h.Click(bobRow)
		h.Click("Delete call with Bob Durand from history")
		h.Fake.RunLanes()
		h.Fake.PumpUI()
		h.TT.Frame()
		check(t, e, "first frame after the delete")
		h.Settle()
		check(t, e, "settled")
	})
	t.Run("compact, keyboard", func(t *testing.T) {
		e := open(t, "en", 360, 800, false, people())
		h := e.h
		focusList(h)
		h.Key(0, ui.KeyDown)
		h.Key(0, ui.KeyBackspace)
		h.Lanes()
		h.Settle()
		check(t, e, "settled")
		if e.d.ShowsDetail() {
			t.Error("a key opened the detail")
		}
		if !h.TT.Focused(aliceRow) {
			t.Errorf("the focus is not on the row now at the index")
		}
	})
	// The keyboard is not on the list when the delete is a press on the detail's button (nothing of the list is built behind the
	// detail): the screen asks for it back (RowListState.Focus), on the row now at the index.
	t.Run("compact, detail button", func(t *testing.T) {
		e := open(t, "en", 360, 800, false, people())
		h := e.h
		h.Click(bobRow)
		if !e.d.ShowsDetail() {
			t.Fatal("the tap did not open the call")
		}
		h.Click("Delete call with Bob Durand from history")
		h.Fake.RunLanes()
		h.Fake.PumpUI()
		h.TT.Frame()
		if e.d.ShowsDetail() && h.Has("Bob Durand") {
			t.Error("the detail of the deleted call is still shown")
		}
		h.Settle()
		if e.d.ShowsDetail() {
			t.Error("the compact detail stays on a call that is gone")
		}
		check(t, e, "settled")
		if !h.TT.Focused(aliceRow) {
			t.Error("the keyboard did not go back to the row now at the index")
		}
	})
	t.Run("compact, detail button, keyboard", func(t *testing.T) {
		e := open(t, "en", 360, 800, false, people())
		h := e.h
		h.Click(bobRow)
		for i := 0; i < 12 && !h.TT.Focused("Delete call with Bob Durand from history"); i++ {
			kittest.Tab(h.TT)
		}
		if !h.TT.Focused("Delete call with Bob Durand from history") {
			t.Fatal("Tab never reached the Delete button")
		}
		h.Key(0, ui.KeyEnter)
		h.Lanes()
		h.Settle()
		check(t, e, "settled")
		if !h.TT.Focused(aliceRow) {
			t.Error("the keyboard did not go back to the row now at the index")
		}
		h.Key(0, ui.KeyDown) // and the arrows work from there
		if selectedRow(h) == aliceRow {
			t.Error("the arrows do not move the choice after the delete")
		}
	})
	t.Run("the last call", func(t *testing.T) {
		e := open(t, "en", 1040, 800, false, people())
		h := e.h
		focusList(h)
		h.Key(0, ui.KeyEnd)
		h.Key(0, ui.KeyBackspace)
		h.Lanes()
		h.Settle()
		// the call before it is chosen: Alice Martin, a week ago, is gone; Dave Noel (row 5) comes next to the end
		if got := selectedRow(h); !strings.Contains(got, "Dave Noel") {
			t.Errorf("the chosen row after deleting the last call is %q, want the one before it", got)
		}
		if h.Has(placeholder) {
			t.Error("placeholder next to a chosen call")
		}
	})
	t.Run("the only missed call", func(t *testing.T) {
		rows := []domain.HistoryEntry{people()[0], people()[1]}
		e := open(t, "en", 1040, 800, false, rows)
		h := e.h
		h.Click("Missed") // the filter
		h.Click(bobRow)
		h.Click("Delete call with Bob Durand from history")
		h.Lanes()
		h.Settle()
		if !h.Has("No missed calls.") {
			t.Fatalf("texts %v", h.TT.Texts())
		}
		if h.Has("Bob Durand") {
			t.Errorf("the deleted call is on screen: %v", h.TT.Texts())
		}
		if selectedRow(h) != "" {
			t.Errorf("a row is chosen in an empty list: %q", selectedRow(h))
		}
	})
}

// The Clear button gets the keyboard back when its question closes without clearing (Escape, Cancel).
func TestClearDialogReturnsTheKeyboardToTheClearButton(t *testing.T) {
	for _, closeWith := range []string{"Escape", "Cancel"} {
		t.Run(closeWith, func(t *testing.T) {
			e := open(t, "en", 1040, 800, false, people())
			h := e.h
			for i := 0; i < 20 && !h.TT.Focused("Clear history…"); i++ {
				kittest.Tab(h.TT)
			}
			if !h.TT.Focused("Clear history…") {
				t.Fatal("Tab never reached the Clear button")
			}
			h.Key(0, ui.KeyEnter)
			h.Elapse(300)
			if !h.Has("Clear call history?") {
				t.Fatal("no question")
			}
			if closeWith == "Escape" {
				h.Key(0, ui.KeyEscape)
			} else {
				h.Click("Cancel")
			}
			h.Elapse(300)
			h.Settle()
			if h.Has("Clear call history?") {
				t.Fatal("the question stays")
			}
			if !h.TT.Focused("Clear history…") {
				t.Errorf("the keyboard is not on the Clear button: %v", h.TT.Texts())
			}
		})
	}
}

// openClearDialog opens the clear dialog; settle says whether the motion is let finish first (false: the key comes in the very
// frames of the click).
func openClearDialog(t *testing.T, settle bool) *env {
	t.Helper()
	e := open(t, "en", 1040, 800, false, people())
	e.h.Click("Clear history…")
	if settle {
		e.h.Elapse(300)
	}
	if !e.h.Has("Clear call history?") {
		t.Fatalf("no confirmation: %v", e.h.TT.Texts())
	}
	return e
}

// The default button of the clear dialog is Cancel: Enter and Space on a dialog that has just opened keep the calls and ask the
// core for nothing. (They fail if the focus moves to "Clear history".)
func TestClearDialogEnterAndSpaceKeepTheCalls(t *testing.T) {
	for _, k := range []struct {
		name string
		key  ui.Key
	}{{"Enter", ui.KeyEnter}, {"Space", ui.KeySpace}} {
		for _, settle := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s settled %v", k.name, settle), func(t *testing.T) {
				e := openClearDialog(t, settle)
				h := e.h
				h.Key(0, k.key)
				h.Lanes()
				h.Settle()
				if h.Has("Clear call history?") {
					t.Error("the dialog is still open: Cancel did not run")
				}
				if n := count(h.Fake.Rig.Engine.DBCalls(), "clearHistory"); n != 0 {
					t.Fatalf("%s cleared the history: %v", k.name, h.Fake.Rig.Engine.DBCalls())
				}
				if !h.Has("Bob Durand") {
					t.Error("the calls are gone")
				}
			})
		}
	}
}

// Clear history is on screen and disabled while there is nothing to clear (UI-162), and works when there is.
func TestClearHistoryIsDisabledWhenThereIsNothingToClear(t *testing.T) {
	clearButton := func(h *uitest.Harness) (ui.AccessInfo, bool) {
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == "Clear history…" {
				return a, true
			}
		}
		return ui.AccessInfo{}, false
	}
	e := open(t, "en", 1040, 800, false, nil)
	a, ok := clearButton(e.h)
	if !ok {
		t.Fatalf("no Clear history button on an empty history: %v", e.h.TT.Texts())
	}
	if !a.Disabled {
		t.Error("the button is enabled with nothing to clear")
	}
	_ = e.h.TT.Click("Clear history…")
	e.h.Step()
	if e.h.Has("Clear call history?") {
		t.Error("a disabled button opened the confirmation")
	}
	e = open(t, "en", 1040, 800, false, people())
	if a, ok := clearButton(e.h); !ok || a.Disabled {
		t.Errorf("the button with calls to clear: found %v, disabled %v", ok, a.Disabled)
	}
	// compact: icon only, same name, same rule
	e = open(t, "en", 360, 800, false, nil)
	if a, ok := clearButton(e.h); !ok || !a.Disabled {
		t.Errorf("compact: found %v, disabled %v", ok, a.Disabled)
	}
}

func tonesAsked(h *uitest.Harness) []string {
	var out []string
	for _, s := range h.Fake.Asked() {
		if strings.HasPrefix(s, "dtmf") {
			out = append(out, s)
		}
	}
	return out
}

// While a call is live, digits typed with the search field focused go into the field: no tone reaches the core.
func TestDigitsTypedInTheSearchFieldAreNotTones(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Fake.Connect(20, e.a, "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	h.Click("Search history")
	h.Type("0123456789")
	h.Lanes()
	a, ok := h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if !ok || a.Value != "0123456789" {
		t.Fatalf("the field holds %q", a.Value)
	}
	if got := tonesAsked(h); len(got) != 0 {
		t.Fatalf("tones were sent while typing in the search field: %v", got)
	}
	if n := count(h.Fake.EngineCalls(), "dtmf"); n != 0 {
		t.Fatalf("the engine got tones: %v", h.Fake.EngineCalls())
	}
	// control: with the focus on the list, the same digit IS a tone, so the check above can fail
	h.Click("Clear search")
	focusList(h)
	h.Key(0, ui.Key5)
	if got := tonesAsked(h); len(got) != 1 || got[0] != "dtmf 20 5" {
		t.Fatalf("the control digit was not sent as a tone: %v", h.Fake.Asked())
	}
}

// "*", "#" and "+" have no Key: the shell reads them from the text events, and its guard (c.FocusTakesText) is asked from an
// input observer, where MyGo answers false whatever the focus is (the context is only valid while a frame is built), so the
// shell alone sends them as tones from any text field during a live call (SHELL DEFECT, reported: shell/shortcuts.go observeText).
// History answers Typed for the field it knows has the keyboard, which keeps the tones out of its own search field.
func TestSymbolsTypedInTheSearchFieldAreNotTones(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Fake.Connect(20, e.a, "sip:602@sip.example.org", domain.DirectionOutgoing)
	h.Settle()
	h.Click("Search history")
	h.Type("*#+")
	h.Lanes()
	a, _ := h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if a.Value != "*#+" {
		t.Fatalf("the field holds %q", a.Value)
	}
	if got := tonesAsked(h); len(got) != 0 {
		t.Fatalf("%v sent while typing in the search field", got)
	}
}

// A held Enter or Space on the focused button of the detail presses it once: after a delete the detail shows the next call with the
// same button under the same focus, and every repeat used to delete it.
func TestHeldEnterOnTheDetailsDeleteButtonDeletesOneCall(t *testing.T) {
	for _, k := range []struct {
		name string
		key  ui.Key
	}{{"Enter", ui.KeyEnter}, {"Space", ui.KeySpace}} {
		t.Run(k.name, func(t *testing.T) {
			e := open(t, "en", 1040, 800, false, people())
			h := e.h
			h.Click("Missed, Bob Durand, account alice@sip.example.org, Today at 09:00")
			const del = "Delete call with Bob Durand from history"
			for i := 0; i < 40 && !h.TT.Focused(del); i++ {
				kittest.Tab(h.TT)
			}
			if !h.TT.Focused(del) {
				t.Fatal("the delete button never took the focus")
			}
			h.TT.KeyDown(k.key)
			h.Step()
			for i := 0; i < 4; i++ {
				h.Lanes()
				h.TT.KeyRepeat(0, k.key)
				h.Step()
			}
			h.Lanes()
			h.TT.KeyUp(k.key)
			h.Step()
			if n := deletes(e); n != 1 {
				t.Fatalf("a held %s deleted %d calls: %v", k.name, n, h.Fake.Rig.Engine.DBCalls())
			}
		})
	}
}

// The description of the clear dialog and its buttons are apart (V4): at least the gap of a stack of dialog blocks.
func TestClearDialogKeepsItsButtonsApartFromTheText(t *testing.T) {
	for _, w := range []int{480, 1040} {
		e := openUI(t, uitest.Options{Lang: "en", W: w, H: 800}, people())
		e.h.Click("Clear history…")
		e.h.Elapse(300)
		var desc, cancel ui.Rect
		for _, a := range e.h.TT.AccessAll() {
			if a.Role == ui.RoleText && strings.HasPrefix(a.Name, "Clear the whole call history?") {
				desc = a.Bounds
			}
			if a.Role == ui.RoleButton && a.Name == "Cancel" {
				cancel = a.Bounds
			}
		}
		if desc.H == 0 || cancel.H == 0 {
			t.Fatalf("%d: description %v, cancel %v: %v", w, desc, cancel, e.h.TT.Texts())
		}
		if gap := cancel.Y - (desc.Y + desc.H); gap < 16 {
			t.Errorf("%d: %.1f DIPs between the description and the buttons, want 16 or more", w, gap)
		}
	}
}

// The unavailable state keeps the message and shows no file path.
// Parity rows: UI-163.
func TestUnavailableStateShowsNoPath(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		e := unavailable(t, lang, 1040)
		for _, s := range e.h.TT.Texts() {
			if strings.Contains(s, "/data/dringg.sqlite") || strings.Contains(s, "dringg.sqlite") {
				t.Errorf("%s: the path is on screen: %q", lang, s)
			}
		}
		if !e.h.Has("disk is full") {
			t.Errorf("%s: the reason is gone: %v", lang, e.h.TT.Texts())
		}
	}
	e := unavailable(t, "fr", 1040)
	if !e.h.Has("L’historique des appels est désactivé, car la base de données n’a pas pu être ouverte : disk is full") {
		t.Errorf("the French sentence: %v", e.h.TT.Texts())
	}
}

// A reason that carries the path itself loses it too.
func TestUnavailableReasonWithThePathInItLosesIt(t *testing.T) {
	h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	h.Fake.Rig = wiring.NewUnstartedRigIn(h.Fake.Localizer())
	h.Fake.Rig.Engine.SetPersistence(domain.PersistenceUnavailable("/Users/me/secret-dir/dringg.sqlite", "unable to open /Users/me/secret-dir/dringg.sqlite: locked"))
	h.Fake.Rig.Store.Start()
	uitest.Office(h)
	h.Win.Register(history.New(h.Win, history.WithUTCOffset(utc)))
	h.Win.Go(shell.DestHistory)
	h.Settle()
	for _, s := range h.TT.Texts() {
		if strings.Contains(s, "secret-dir") && strings.Contains(s, "History") {
			t.Errorf("the path is on screen in the history pane: %q", s)
		}
	}
	if !h.Has("Call history is off because the database could not be opened: unable to open …: locked") {
		t.Errorf("texts %v", h.TT.Texts())
	}
}

// In a wide row the duration stays, and the account address is what gives way.
func TestWideRowKeepsTheDurationWhenTheLineIsCut(t *testing.T) {
	rows := people()
	rows[1].AccountLabel = "an.extremely.long.account.name.that.does.not.fit@a-very-long-sip-domain.example.organization.org"
	e := openUI(t, uitest.Options{Lang: "en", W: 760, H: 800}, rows)
	for _, a := range e.h.TT.AccessAll() {
		if a.Role == ui.RoleText && strings.Contains(a.Name, "02:14") && strings.Contains(a.Name, "an.extremely") {
			if !strings.HasPrefix(a.Name, "02:14") {
				t.Errorf("the duration is not first on its line: %q", a.Name)
			}
			return
		}
	}
	t.Fatalf("no detail line with the duration: %v", e.h.TT.Texts())
}

// French typography: a non-breaking space before : ; ! ? and the typographic apostrophe.
func TestFrenchTypography(t *testing.T) {
	for i, e := range history.Table() {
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

// The call button a selected row reveals stays out of the 8 DIP scroll bar the list lays over its rows' right edge, with room to
// spare, at the widths where the list is narrow.
func TestRevealedCallButtonClearsTheScrollBar(t *testing.T) {
	for _, w := range []int{760, 1040} {
		e := openUI(t, uitest.Options{Lang: "fr", W: w, H: 800}, busyDay())
		e.h.Click("Sortant, Alice Martin, compte alice@sip.example.org, Aujourd’hui à 08:00, durée 02:14, chiffré")
		var list, btn ui.Rect
		for _, a := range e.h.TT.AccessAll() {
			switch {
			case a.Name == "Call history" || a.Name == "Historique des appels":
				list = a.Bounds
			case strings.HasPrefix(a.Name, "Rappeler Alice Martin") && a.Bounds.Y < 600 && a.Bounds.X < float32(w)/2+100 && btn.W == 0:
				btn = a.Bounds
			}
		}
		if list.W == 0 || btn.W == 0 {
			t.Fatalf("%d: list %v button %v: %v", w, list, btn, e.h.TT.Texts())
		}
		if gap := list.X + list.W - (btn.X + btn.W); gap < 8+4 {
			t.Errorf("%d: the call button ends %.1f DIPs from the list's edge: the scroll bar (8) is on it or touches it", w, gap)
		}
	}
}

func TestSearchKeepsTheKeyboardAcrossNoMatchesAndMatches(t *testing.T) {
	e := open(t, "en", 1040, 800, false, people())
	h := e.h
	h.Click("Search history")
	h.Type("zzz")
	h.Settle()
	h.Type("z")
	h.Settle()
	a, ok := h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if !ok || a.Value != "zzzz" || !h.TT.Focused("Search history") {
		t.Fatalf("the field lost the keyboard or the typed text: %+v ok=%v", a, ok)
	}
	for i := 0; i < 4; i++ {
		h.Key(0, ui.KeyBackspace)
	}
	h.Type("al")
	h.Settle()
	a, _ = h.TT.AccessByRole(ui.RoleTextField, "Search history")
	if a.Value != "al" || !h.TT.Focused("Search history") {
		t.Fatalf("after the list came back: %+v", a)
	}
}

package kit

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// RowListState.Focus gives the keyboard to the list on the row asked for: the row is chosen, in view, and the arrows work
// at once (Down moves from it). A request with no rows is dropped, not kept for later.
func TestRowListStateFocusGivesTheKeyboardToARow(t *testing.T) {
	h, tt := newRowListHarness(t, "history", 40, kittest.Options{W: 360, H: 400, ReduceMotion: true})
	kittest.Settle(tt)
	if h.st.Selected() != -1 {
		t.Fatalf("selected %d before any request", h.st.Selected())
	}
	h.st.Focus(7)
	tt.Frame()
	kittest.Settle(tt)
	if got := h.st.Selected(); got != 7 {
		t.Fatalf("Focus(7) chose row %d", got)
	}
	if first, last := h.st.Visible(); 7 < first || 7 > last {
		t.Errorf("row 7 is not in view (%d..%d)", first, last)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	kittest.Settle(tt)
	if got := h.st.Selected(); got != 8 {
		t.Errorf("Down after Focus(7) chose row %d, want 8: the list does not hold the keyboard", got)
	}
	// a negative row keeps the row chosen
	h.st.Focus(-1)
	tt.Frame()
	if got := h.st.Selected(); got != 8 {
		t.Errorf("Focus(-1) moved the choice to %d", got)
	}
	// beyond the last row: clamped
	h.st.Focus(500)
	tt.Frame()
	if got := h.st.Selected(); got != 39 {
		t.Errorf("Focus(500) chose %d, want 39", got)
	}
}

func TestRowListStateFocusWithNoRowsIsDropped(t *testing.T) {
	h, tt := newRowListHarness(t, "history", 0, kittest.Options{W: 360, H: 400, ReduceMotion: true})
	kittest.Settle(tt)
	h.st.Focus(0)
	tt.Frame()
	h.n = 5
	tt.Frame()
	kittest.Settle(tt)
	if got := h.st.Selected(); got != -1 {
		t.Errorf("a request made with no rows chose row %d later", got)
	}
}

// RowListProps.Header is built above the list, outside it: it does not scroll, its control comes first in Tab order, and
// the list takes the room left.
func TestRowListHeaderSlot(t *testing.T) {
	var st RowListState
	var res RowListResult
	built := map[int]bool{}
	tt := stretchView(t, kittest.Options{W: 360, H: 400, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			res = RowList(c, RowListProps{State: &st, Count: 500, ListLabel: "Historique",
				Header: func() {
					Text(c, "Titre de la liste", tokens.PageTitle)
					Button(c, ButtonProps{Key: "entete", Label: "Ajouter"})
				},
				Label: func(i int) string { return fmt.Sprintf("Contact %d", i) },
				Row: func(r RowListRow) {
					built[r.Index] = true
					HistoryRow(c, HistoryRowProps{Key: r.Index, Name: fmt.Sprintf("Contact %d", r.Index), Time: "14:02", List: &r})
				}})
		})
	})
	kittest.Settle(tt)
	head, ok := tt.Find("Titre de la liste")
	if !ok {
		t.Fatal("no header")
	}
	if res.Rect.Y < head.Y+head.H-0.5 {
		t.Errorf("the list starts at %.1f, inside the header (ends %.1f)", res.Rect.Y, head.Y+head.H)
	}
	if res.Rect.H <= 0 || res.Rect.Y+res.Rect.H > 400.5 {
		t.Errorf("the list rect %+v does not fit the window under its header", res.Rect)
	}
	if len(built) > 40 {
		t.Errorf("%d rows built: a header must not make the list build them all", len(built))
	}
	kittest.Tab(tt)
	if !tt.Focused("Ajouter") {
		t.Error("the first Tab stop is not the header's button")
	}
	kittest.Tab(tt)
	kittest.Settle(tt)
	if st.Selected() < 0 && !tt.Focused("Historique") {
		t.Error("the second Tab stop is not the list")
	}
}

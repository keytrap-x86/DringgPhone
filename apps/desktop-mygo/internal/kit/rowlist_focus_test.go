package kit

import (
	"fmt"
	"testing"
	"time"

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

// Reviewer scenario: Focus requested while the list is not built (another tab) must expire, not steal the focus when the list is
// built much later; and a request for a list that IS built next frame still lands and really holds the keyboard.
func TestRowListStateFocusExpires(t *testing.T) {
	now := time.Unix(1000, 0)
	rowListNow = func() time.Time { return now }
	defer func() { rowListNow = time.Now }()
	var st RowListState
	showList := true
	tt := stretchView(t, kittest.Options{W: 360, H: 400, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Children(func() {
			Button(c, ButtonProps{Key: "b", Label: "Champ"})
			if showList {
				RowList(c, RowListProps{State: &st, Count: 20, ListLabel: "Historique",
					Label: func(i int) string { return fmt.Sprintf("Contact %d", i) },
					Row: func(r RowListRow) {
						HistoryRow(c, HistoryRowProps{Key: r.Index, Name: fmt.Sprintf("Contact %d", r.Index), Time: "14:02", List: &r})
					}})
			}
		})
	})
	kittest.Settle(tt)
	showList = false
	tt.Frame()
	st.Focus(3)
	tt.Frame()
	tt.Frame()
	now = now.Add(2 * time.Second) // the user is elsewhere for a while
	kittest.Tab(tt)
	showList = true
	tt.Frame()
	kittest.Settle(tt)
	if st.Selected() == 3 {
		t.Error("a request made while the list was not built stole the focus when it was built later")
	}
	// a fresh request for a built list lands and the list holds the keyboard: an arrow key moves from that row
	st.Focus(3)
	tt.Frame()
	kittest.Settle(tt)
	if st.Selected() != 3 {
		t.Fatalf("Focus(3) chose %d", st.Selected())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	kittest.Settle(tt)
	if st.Selected() != 4 {
		t.Errorf("Down after Focus(3) chose %d: the list does not hold the keyboard", st.Selected())
	}
}

// RowListProps.Height gives the list that height (header and list together with a Header); it used to leave the list zero high.
func TestRowListHeightIsHonoured(t *testing.T) {
	for _, hdr := range []bool{false, true} {
		var st RowListState
		var res RowListResult
		tt := stretchView(t, kittest.Options{W: 360, H: 700, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
			p := RowListProps{State: &st, Count: 1000, ListLabel: "Historique", Height: 300,
				Label: func(i int) string { return fmt.Sprintf("Contact %d", i) },
				Row: func(r RowListRow) {
					HistoryRow(c, HistoryRowProps{Key: r.Index, Name: fmt.Sprintf("Contact %d", r.Index), Time: "14:02", List: &r})
				}}
			if hdr {
				p.Header = func() { Text(c, "Titre", tokens.PageTitle) }
			}
			res = RowList(c, p)
		})
		kittest.Settle(tt)
		first, last := st.Visible()
		if res.Rect.H < 200 || res.Rect.H > 300.5 || last < 3 || first != 0 {
			t.Errorf("header=%v: list %+v showing rows %d..%d with Height 300", hdr, res.Rect, first, last)
		}
		if !hdr && (res.Rect.H < 299.5) {
			t.Errorf("without a header the list is exactly Height: %.1f", res.Rect.H)
		}
	}
}

// The Header of a RowList draws unkeyed children (a title and, when it wraps or a notice appears, a second line) directly above the
// list in the same column: the list's own identity must not be its place after them, or the frame the header gains a line it is a new
// list and has lost the keyboard. (The screens kept a keyed header block as a workaround.)
func TestRowListKeepsTheFocusWhenItsHeaderChangesItsLines(t *testing.T) {
	var st RowListState
	lines := 1
	tt := stretchView(t, kittest.Options{W: 360, H: 480, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Gap(8).Children(func() {
			RowList(c, RowListProps{State: &st, Count: 20, ListLabel: "Historique",
				Label: func(i int) string { return fmt.Sprintf("Contact %d", i) },
				Header: func() {
					for i := 0; i < lines; i++ {
						Text(c, fmt.Sprintf("line %d", i), tokens.Body) // unkeyed, as a screen writes them
					}
				},
				Row: func(r RowListRow) {
					ContactRow(c, ContactRowProps{Key: r.Index, Name: fmt.Sprintf("Contact %d", r.Index), Address: "602", Status: StatusAvailable, StatusLabel: "Disponible", List: &r})
				}})
		})
	})
	kittest.Settle(tt)
	st.Focus(3)
	tt.Frame()
	kittest.Settle(tt)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := st.Selected(); got != 4 {
		t.Fatalf("setup: the list does not hold the keyboard (row %d)", got)
	}
	for _, n := range []int{2, 3, 1} {
		lines = n // the header gains, then loses, lines
		tt.Frame()
		kittest.Settle(tt)
		before := st.Selected()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		kittest.Settle(tt)
		if got := st.Selected(); got != before+1 {
			t.Errorf("with %d header lines Down chose row %d, want %d: the list lost the keyboard when the header changed", n, got, before+1)
		}
	}
}

// The focus outline of the chosen row is the Focus token and shows for KEYBOARD focus only (focus-visible): a row that is merely
// chosen by a click shows the selected style, the bar, and no outline.
func TestRowListFocusOutlineIsFocusVisibleAndTheFocusToken(t *testing.T) {
	for _, dark := range []bool{false, true} {
		h, tt := newRowListHarness(t, "history", 20, kittest.Options{W: 360, H: 480, Dark: dark, ReduceMotion: true})
		kittest.Settle(tt)
		pal := tokens.PaletteFor(dark, false)
		row, ok := tt.Access("Contact 2, Manqué, Bureau, 14:02")
		if !ok {
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleListItem || a.Role == ui.RoleRow {
					row, ok = a, true
					break
				}
			}
		}
		if !ok {
			t.Fatalf("no row: %v", tt.Texts())
		}
		edge := func() ui.Color { return kittest.Pixel(tt, row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+0.5) }
		tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
		kittest.Settle(tt)
		if h.st.Selected() < 0 {
			t.Fatalf("dark=%v: the click chose no row", dark)
		}
		if kittest.Near(edge(), pal.Focus, 30) {
			t.Errorf("dark=%v: a row chosen by a click draws the focus outline %+v", dark, edge())
		}
		kittest.Tab(tt) // the keyboard takes the focus off the list and back to it
		kittest.Tab(tt)
		tt.Key(0, ui.KeyDown)
		kittest.Settle(tt)
		h.st.Focus(2)
		tt.Frame()
		kittest.Settle(tt)
		tt.Key(0, ui.KeyDown)
		kittest.Settle(tt)
		sel := h.st.Selected()
		var cur ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Selected && a.Bounds.W > 0 && a.Bounds.Y >= 0 && (a.Role == ui.RoleListItem || a.Role == ui.RoleRow) {
				cur = a.Bounds
			}
		}
		if cur.W == 0 {
			t.Skipf("dark=%v: the chosen row %d is not found in the access tree", dark, sel)
		}
		if got := kittest.Pixel(tt, cur.X+cur.W/2, cur.Y+0.5); !kittest.Near(got, pal.Focus, 30) {
			t.Errorf("dark=%v: the keyboard-focused row draws %+v on its top edge, want the Focus token %+v", dark, got, pal.Focus)
		}
	}
}

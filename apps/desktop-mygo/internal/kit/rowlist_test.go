package kit

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type rowListHarness struct {
	st      RowListState
	n       int
	ids     []int // row i shows ids[i]; nil is identity
	built   map[int]bool
	res     RowListResult
	activ   []int
	changed int
	called  []int // call-back buttons pressed (row ids)
	after   int   // presses of the button after the list
	kind    string
}

func (h *rowListHarness) id(i int) int {
	if h.ids != nil {
		return h.ids[i]
	}
	return i
}

func newRowListHarness(t testing.TB, kind string, n int, o kittest.Options) (*rowListHarness, *ui.Tester) {
	h := &rowListHarness{n: n, built: map[int]bool{}, kind: kind}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Gap(8).Children(func() {
			h.res = RowList(c, RowListProps{State: &h.st, Count: h.n, ListLabel: "Historique",
				Key:   func(i int) any { return h.id(i) },
				Label: func(i int) string { return fmt.Sprintf("Contact %d", h.id(i)) },
				Row: func(r RowListRow) {
					h.built[r.Index] = true
					id := h.id(r.Index)
					name := fmt.Sprintf("Contact %d", id)
					switch h.kind {
					case "contact":
						if ContactRow(c, ContactRowProps{Key: id, Name: name, Address: "602", Status: StatusAvailable, StatusLabel: "Disponible", CanCall: true, CallLabel: fmt.Sprint("Appeler ", name), List: &r}).Call {
							h.called = append(h.called, id)
						}
					case "call":
						res := CallRow(c, CallRowProps{Key: id, Name: name, Status: CallStatus{Tone: ToneHeld, Icon: IconPause, Text: "En attente"}, List: &r,
							Actions: []RowAction{{Icon: IconPhoneOff, AccessLabel: fmt.Sprint("Raccrocher ", name), Kind: RowActionDanger}}})
						if res.ActionPressed {
							h.called = append(h.called, id)
						}
					case "transfer":
						TransferResultRow(c, TransferResultProps{Key: id, Name: name, Detail: "710", List: &r})
					default:
						if HistoryRow(c, HistoryRowProps{Key: id, Direction: DirMissed, DirectionLabel: "Manqué", Name: name, Detail: "Bureau", Time: "14:02", CanCallBack: true,
							CallBackLabel: fmt.Sprint("Rappeler ", name), List: &r}).CallBack {
							h.called = append(h.called, id)
						}
					}
				}})
			h.activated()
			if Button(c, ButtonProps{Key: "after", Label: "Après"}).Clicked() {
				h.after++
			}
		})
	})
	return h, tt
}

func (h *rowListHarness) activated() {
	if h.res.Activated >= 0 {
		h.activ = append(h.activ, h.res.Activated)
	}
	if h.res.Changed {
		h.changed++
	}
}

func TestRowListBuildsOnlyTheVisibleRows(t *testing.T) {
	for _, kind := range []string{"history", "contact", "call", "transfer"} {
		h, tt := newRowListHarness(t, kind, 1000, kittest.Options{W: 400, H: 600})
		if len(h.built) == 0 || len(h.built) > 40 {
			t.Errorf("%s: %d rows built for a list of 1000 (the window shows about 10)", kind, len(h.built))
		}
		// Scrolling to the end builds the end, not everything on the way.
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Key(0, ui.KeyEnd)
		tt.Frame()
		tt.Frame()
		if !h.built[999] || len(h.built) > 80 {
			t.Errorf("%s: after End built[999]=%v, %d rows built in all", kind, h.built[999], len(h.built))
		}
		if h.st.Selected() != 999 {
			t.Errorf("%s: End chose %d", kind, h.st.Selected())
		}
	}
}

func TestRowListKeysChooseAndActivate(t *testing.T) {
	h, tt := newRowListHarness(t, "history", 50, kittest.Options{W: 400, H: 600})
	step := func(k ui.Key) {
		tt.Key(0, k)
		tt.Frame()
		tt.Frame()
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("Historique") && len(focusedNames(tt)) == 0 {
		t.Fatalf("Tab did not enter the list: %v", focusedNames(tt))
	}
	step(ui.KeyDown) // the first Down chooses the first row
	step(ui.KeyDown)
	step(ui.KeyDown)
	step(ui.KeyUp)
	if h.st.Selected() != 1 {
		t.Errorf("Down x3, Up: row %d, want 1", h.st.Selected())
	}
	step(ui.KeyEnd)
	if h.st.Selected() != 49 {
		t.Errorf("End: %d", h.st.Selected())
	}
	step(ui.KeyHome)
	if h.st.Selected() != 0 {
		t.Errorf("Home: %d", h.st.Selected())
	}
	step(ui.KeyPageDown)
	pd := h.st.Selected()
	if pd < 5 || pd > 15 {
		t.Errorf("PageDown from the first row chose row %d, want about a page (the window shows about 10 rows)", pd)
	}
	step(ui.KeyPageUp)
	if h.st.Selected() != 0 {
		t.Errorf("PageUp back chose row %d, want 0", h.st.Selected())
	}
	step(ui.KeyHome)
	step(ui.KeyDown)
	step(ui.KeyEnter)
	if len(h.activ) != 1 || h.activ[0] != 1 {
		t.Errorf("Enter activated %v, want [1]", h.activ)
	}
	// Enter is held: one key press, however long.
	h.activ = nil
}

func TestRowListTypeToSelect(t *testing.T) {
	names := []string{"Alice Martin", "Bob Durand", "Carl Dupont", "Carole Roy", "David Lee"}
	var st RowListState
	tt := stretchView(t, kittest.Options{W: 400, H: 400}, func(c *ui.Context, env theme.Env) {
		RowList(c, RowListProps{State: &st, Count: len(names), ListLabel: "Contacts", Label: func(i int) string { return names[i] }, Key: func(i int) any { return names[i] },
			Row: func(r RowListRow) {
				ContactRow(c, ContactRowProps{Key: names[r.Index], Name: names[r.Index], List: &r})
			}})
	})
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.TypeKey(0, ui.KeyD, "d")
	tt.Frame()
	tt.Frame()
	if st.Selected() != 4 {
		t.Errorf("typing d chose row %d, want David (4)", st.Selected())
	}
	tt.Advance(3 * time.Second) // the type-ahead buffer times out
	tt.TypeKey(0, ui.KeyC, "c")
	tt.Frame()
	tt.Frame()
	if got := st.Selected(); got != 2 && got != 3 {
		t.Errorf("typing c chose row %d, want a C row", got)
	}
}

func TestRowListIsOneTabStopThenTheCurrentRowsActions(t *testing.T) {
	for _, kind := range []string{"history", "contact", "call"} {
		h, tt := newRowListHarness(t, kind, 30, kittest.Options{W: 400, H: 600})
		var order []string
		for i := 0; i < 4; i++ {
			tt.Key(0, ui.KeyTab)
			tt.Frame()
			order = append(order, focusedNames(tt)...)
			if i == 0 {
				tt.Key(0, ui.KeyDown) // the first Down chooses row 0
				tt.Frame()
				tt.Frame()
			}
		}
		_ = h
		var act string
		switch kind {
		case "contact":
			act = "Appeler Contact 0"
		case "call":
			act = "Raccrocher Contact 0"
		default:
			act = "Rappeler Contact 0"
		}
		// stop 1 the list (row), stop 2 the current row's action, stop 3 the button after the list.
		if len(order) < 3 || order[1] != act || order[2] != "Après" {
			t.Errorf("%s: Tab order %q, want [list/row, %q, Après, ...]", kind, order, act)
		}
	}
}

func TestRowListRowsAreNamedAndPositioned(t *testing.T) {
	_, tt := newRowListHarness(t, "history", 500, kittest.Options{W: 400, H: 600})
	n := 0
	for _, a := range tt.AccessAll() {
		if a.SetSize == 500 && strings.HasPrefix(a.Name, "Contact") {
			n++
			if a.PosInSet < 1 || a.PosInSet > 500 {
				t.Errorf("row %q: position %d of %d", a.Name, a.PosInSet, a.SetSize)
			}
		}
	}
	if n < 5 {
		t.Errorf("only %d rows report their place among 500", n)
	}
	if _, ok := tt.Access("Contact 0"); !ok {
		t.Error("rows are not named by Label")
	}
}

func TestRowListClickChoosesAndDoubleClickActivates(t *testing.T) {
	for _, kind := range []string{"history", "contact", "call", "transfer"} {
		h, tt := newRowListHarness(t, kind, 20, kittest.Options{W: 400, H: 600})
		a, ok := tt.Access("Contact 3")
		if !ok {
			t.Fatalf("%s: no row 3", kind)
		}
		x, y := a.Bounds.X+30, a.Bounds.Y+a.Bounds.H/2
		tt.ClickAt(x, y)
		tt.Frame()
		tt.Frame()
		if h.st.Selected() != 3 || len(h.activ) != 0 {
			t.Fatalf("%s: a click chose %d and activated %v, want row 3 and no activation", kind, h.st.Selected(), h.activ)
		}
		a, _ = tt.Access("Contact 5")
		x, y = a.Bounds.X+30, a.Bounds.Y+a.Bounds.H/2
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		tt.Frame()
		tt.Frame()
		if len(h.activ) != 1 || h.activ[0] != 5 {
			t.Errorf("%s: a double click activated %v, want [5]", kind, h.activ)
		}
	}
	// The trailing action takes its own click and does not choose another row.
	h, tt := newRowListHarness(t, "history", 20, kittest.Options{W: 400, H: 600})
	a, _ := tt.Access("Contact 3")
	tt.ClickAt(a.Bounds.X+30, a.Bounds.Y+a.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	b, ok := tt.Access("Rappeler Contact 3")
	if !ok {
		t.Fatal("no call-back button on the chosen row")
	}
	clickRect(tt, b.Bounds)
	if len(h.called) != 1 || h.called[0] != 3 || h.st.Selected() != 3 {
		t.Errorf("call back: %v, choice %d", h.called, h.st.Selected())
	}
}

func TestRowListWithNoRowChosenStillShowsTheFocus(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, hc := range []bool{false, true} {
			_, tt := newRowListHarness(t, "history", 20, kittest.Options{W: 400, H: 600, Dark: dark, HighContrast: hc})
			before := kittest.ImageOf(tt)
			kittest.Tab(tt)
			var f ui.AccessInfo
			for _, a := range tt.AccessAll() {
				if a.Focused {
					f = a
				}
			}
			if f.Name != "Historique" {
				t.Fatalf("Tab did not focus the list: %q", f.Name)
			}
			count, best := focusIndicator(before, kittest.ImageOf(tt), f.Bounds)
			if need := int(1.5 * (f.Bounds.W + f.Bounds.H)); count < need {
				t.Errorf("dark=%v hc=%v: the list with the focus and no chosen row shows %d indicator pixels (best %.2f:1), want >= %d", dark, hc, count, best, need)
			}
		}
	}
}

func TestRowListRestoresTheChoiceAndFocusWhenRowsChange(t *testing.T) {
	h, tt := newRowListHarness(t, "history", 10, kittest.Options{W: 400, H: 600})
	h.ids = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	for i := 0; i < 5; i++ {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	tt.Frame()
	if h.st.Selected() != 4 {
		t.Fatalf("choice %d, want 4", h.st.Selected())
	}
	// Row with id 4 is deleted: the choice and the focus go to its neighbour, not nowhere.
	h.ids = []int{0, 1, 2, 3, 5, 6, 7, 8, 9}
	h.n = 9
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if got := h.st.Selected(); got != 4 {
		t.Errorf("after deleting the chosen row the choice is %d, want its neighbour at 4", got)
	}
	if len(focusedNames(tt)) == 0 {
		t.Error("the keyboard focus was dropped when the chosen row went")
	}
	// Rows added above: the choice follows its item (id 5 is now at 5).
	h.ids = []int{100, 0, 1, 2, 3, 5, 6, 7, 8, 9}
	h.n = 10
	tt.Frame()
	tt.Frame()
	if got := h.id(h.st.Selected()); got != 5 {
		t.Errorf("after a row was added above, the choice shows id %d, want 5", got)
	}
	// Every row removed: nothing chosen, no panic.
	h.n = 0
	tt.Frame()
	tt.Frame()
	if h.st.Selected() != -1 {
		t.Errorf("empty list has the choice %d", h.st.Selected())
	}
}

func TestRowListSelectedRowIsTheSoftAccentNotTheSolidOne(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		h, tt := newRowListHarness(t, "history", 20, kittest.Options{W: 400, H: 600, Dark: dark})
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Frame()
		kittest.Settle(tt)
		a, ok := tt.Access("Contact 0")
		if !ok {
			t.Fatal("no row 0")
		}
		_ = h
		// A pixel of the row away from its text, past the bar.
		x, y := a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H-6
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, pal.AccentSoft, 6) {
			t.Errorf("dark=%v: the chosen row is filled %+v, want the soft accent %+v", dark, got, pal.AccentSoft)
		}
	}
}

func TestRowListEmptyStateShowsWhenThereAreNoRows(t *testing.T) {
	var st RowListState
	tt := stretchView(t, kittest.Options{W: 400, H: 300}, func(c *ui.Context, env theme.Env) {
		RowList(c, RowListProps{State: &st, Count: 0, ListLabel: "Historique", Empty: func() { Text(c, "Aucun appel", tokens.CallCaption) }, Row: func(r RowListRow) {}})
	})
	if !tt.HasText("Aucun appel") {
		t.Error("the empty state is not shown")
	}
}

func TestRowListHeldEnterActivatesOnce(t *testing.T) {
	for _, kind := range []string{"history", "contact", "call", "transfer"} {
		h, tt := newRowListHarness(t, kind, 20, kittest.Options{W: 400, H: 600})
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		tt.Frame()
		h.activ = nil
		tt.KeyDown(ui.KeyEnter)
		tt.Frame()
		for i := 0; i < 10; i++ {
			tt.Advance(40 * time.Millisecond)
			tt.KeyRepeat(0, ui.KeyEnter)
			tt.Frame()
		}
		tt.KeyUp(ui.KeyEnter)
		tt.Frame()
		if len(h.activ) != 1 {
			t.Errorf("%s: a held Enter activated the row %d times, want 1 (it places a call)", kind, len(h.activ))
		}
	}
}

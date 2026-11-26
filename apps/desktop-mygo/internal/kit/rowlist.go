package kit

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// RowListState is the state of a RowList: keep one per list in the window's
// state (its zero value is an empty list with no row chosen) and give it to
// RowList every frame. Start it afresh (state = kit.RowListState{}) when the
// list shows another set of rows (another account's history), so it forgets
// the row chosen and the place it scrolled to.
type RowListState struct {
	list ui.ListState
	// row is the chosen row, -1 for none; set is false until the first build.
	row int
	set bool
	// focusRow is a pending request of Focus: the row to choose and give the keyboard focus to in the next build; -1 for none.
	focusRow  int
	focusWant bool
	focusAt   time.Time
	// restore memory: the index and the focus the list had in the last frame.
	lastRow     int
	lastFocused bool
	// enter bookkeeping, written by the input observer between frames: an Enter
	// key was seen since the last build, and one of them was a fresh press (not
	// an auto-repeat).
	sawEnter, freshEnter bool
	// page is a Page Up (-1) or Page Down (1) seen since the last build, pageFrom
	// the row the choice was on when the key came.
	page, pageFrom int
}

// Selected returns the row chosen, -1 for none. With a Key it follows its item
// as rows come and go; the list writes it as it builds, so what a screen builds
// after the list (a detail pane) must read it after RowList returns.
func (s *RowListState) Selected() int {
	if !s.set {
		return -1
	}
	return s.row
}

// Choose chooses a row (and moves the focus' place to it) without the user.
func (s *RowListState) Choose(row int) {
	s.row, s.set = row, true
	s.list.Choose(row)
}

// Focus asks the list for the keyboard focus on row (clamped to the rows there are; a negative row keeps the row chosen, or
// the first one) in the next build: the row is chosen, scrolled into view and the list holds the keyboard, so the arrows,
// Enter and the typed letters work at once. A screen calls it from an event handler (a search field's Down arrow, a
// delete that leaves a neighbour, Escape from a detail pane). It is asked for once and forgotten; with no rows in that
// build the request is dropped, and a request not consumed within rowListFocusTTL (250 ms: the list was not built, as on another
// tab) expires, so a stale one never moves the focus later.
func (s *RowListState) Focus(row int) {
	s.focusWant, s.focusRow, s.focusAt = true, row, rowListNow()
}

// rowListNow is the clock of Focus requests (a variable for tests).
var rowListNow = time.Now

// rowListFocusTTL is how long a Focus request waits for the list to be built: a request is for the next frame, so one made while
// the list is not on screen (another tab) expires instead of stealing the focus when the list comes back much later.
const rowListFocusTTL = 250 * time.Millisecond

// ScrollIntoView scrolls as little as shows the row; Visible returns the first
// and last rows in view in the last frame.
func (s *RowListState) ScrollIntoView(row int)     { s.list.ScrollIntoView(row) }
func (s *RowListState) Visible() (first, last int) { return s.list.Visible() }

// RowListRow is what a row builder gets: the context to build in, the row, and
// how the list shows it. Hand it to HistoryRowProps.List, ContactRowProps.List,
// CallRowProps.List or TransferResultProps.List, which then draw as the row of a
// list: no select button of their own (the list chooses and activates), the
// row's look from Current, Hovered and ListFocused, and trailing action buttons
// that are tab stops only on the current row.
type RowListRow struct {
	C     *ui.Context
	Index int
	// Current: the row is the chosen one (the one the keys moved to). Hovered:
	// the pointer is over it. ListFocused: the list has the keyboard focus (so
	// the current row shows the focus outline).
	Current, Hovered, ListFocused bool
}

// RowListProps describes a list of rows with one tab stop and roving focus.
type RowListProps struct {
	// State is required.
	State *RowListState
	// Count is the number of rows. Row builds row i; it is called for the rows
	// in view only (and the row that holds the focus), so a history of a
	// thousand rows builds about twenty a frame: pass Count and build lazily,
	// never loop over all the rows.
	Count int
	Row   func(r RowListRow)
	// Key returns a stable identity for the row i (its id): the choice and the
	// focus follow the item when rows come, go or move. nil makes a row its index.
	Key func(i int) any
	// Label returns the accessible name of row i, which is also what typing the
	// first letters of a row chooses ("Alice Martin, missed, 14:02"). Required
	// for names; without it the list has none.
	Label func(i int) string
	// ListLabel names the list ("Call history").
	ListLabel string
	// Height fixes the list's height; zero grows it in its parent (give a list
	// with no Height a parent with a height) .
	Height float32
	// Empty is built while there are no rows (an EmptyState).
	Empty func()
	// Header builds a block above the rows, outside the list: it does not scroll with them and is not a row of the list's
	// roving focus (a title with its buttons, a search field). The list takes the room that is left; Height, when set, is
	// the height of header and list together. Its controls are tab stops BEFORE the list, in tree order.
	Header func()
}

// RowListResult is what a RowList reports for one frame.
type RowListResult struct {
	// Selected is the row chosen, -1 for none; Changed reports a new choice (a
	// click or a key). Activated is the row Enter or a double click chose to
	// open (call back, open the contact), -1 when none in this frame.
	Selected  int
	Changed   bool
	Activated int
	Rect      ui.Rect
}

// RowList draws a long list of rows as ONE tab stop with roving focus, on
// MyGo's virtual list.
//
// Keyboard (ARIA listbox practice, the one MyGo's list implements): Tab
// enters the list on the chosen row (the first Tab stop) and leaves it at the
// next; Up and Down move the choice, Home and End go to the first and last row,
// Page Up and Page Down by a page (Linux and Windows), typing the first letters
// of Label chooses the row; Enter activates the chosen row. The choice follows
// the focus (a list of rows is a single-selection listbox: MyGo does not
// separate the two). Left and Right do nothing: the trailing actions of a row
// (call back, call) are reached with Tab, after the list stop and before the
// next control, on the CURRENT row only, as the row's own tab stops (a grid's
// "Tab within the row"); Shift+Tab walks back. A press on a row chooses it, a
// double click activates it. Roles and positions come from the list: each row
// reports PosInSet and SetSize among all rows, built or not.
//
// Row painting: MyGo fills the chosen row with the theme accent, so the list is
// built under a copy of the theme whose accent is the soft accent (the kit's
// selected-row fill) and whose accent text is the text colour. Rows draw their
// own leading bar and focus outline.
func RowList(c *ui.Context, p RowListProps) RowListResult {
	res := RowListResult{Selected: -1, Activated: -1}
	st := p.State
	if st == nil {
		return res
	}
	env := theme.Of(c)
	if !st.set {
		st.row, st.set, st.lastRow = -1, true, -1
	}
	t := *c.Theme()
	t.Accent, t.AccentHover, t.AccentPressed, t.InactiveAccent = env.P.AccentSoft, env.P.AccentSoft, env.P.AccentSoft, env.P.AccentSoft
	t.AccentText = env.P.Text
	header := p.Header != nil
	build := func() {
		var box ui.Element
		// keyed: the list is not "the child after the header's last one", so a header that gains or loses a line (children it draws
		// unkeyed) leaves the list, and the keyboard it holds, where it is
		box = ui.Themed(c.Key("rowlist-box"), &t).Background(ui.Transparent).AlignSelf(ui.Stretch).MinHeight(0).Grow(1).Shrink(1)
		box.Children(func() { rowListRows(c, env, p, st, &res) })
	}
	content := build
	if header {
		content = func() {
			ui.Column(c.Key("rowlist-header")).AlignSelf(ui.Stretch).MinHeight(0).Grow(1).Shrink(1).Children(func() {
				p.Header()
				build()
			})
		}
	}
	if p.Height > 0 {
		// A fixed height (header and list together) is a column of that height holding the rest; setting Height on the list itself
		// or on the themed box left the list with no height at all.
		ui.Column(c.Key("rowlist-fixed")).AlignSelf(ui.Stretch).Height(p.Height).Shrink(0).Children(content)
	} else {
		content()
	}
	res.Selected = st.row
	// The choice vanished with its item (a row removed): choose the neighbour at
	// the same place and keep the focus in the list, so the keyboard user is not
	// dropped on the window.
	if st.row < 0 && st.lastRow >= 0 && p.Count > 0 {
		to := min(st.lastRow, p.Count-1)
		st.list.Choose(to)
		st.row, res.Selected = to, to
		if st.lastFocused {
			st.list.Focus(c)
		}
	}
	if p.Count == 0 {
		st.row, res.Selected = -1, -1
	}
	st.lastRow = res.Selected
	st.lastFocused = st.list.Focused(c) || st.list.FocusWithin(c)
	return res
}

// rowListRows builds the list itself inside the themed box and writes what it reports into res.
func rowListRows(c *ui.Context, env theme.Env, p RowListProps, st *RowListState, res *RowListResult) {
	st.list.Key = p.Key
	st.list.Label = p.Label
	st.list.Selected = &st.row
	l := ui.List(c.Key("rows"), &st.list, p.Count).Grow(1).FocusRing(false).Label(p.ListLabel).MinHeight(0)
	fv := l.FocusVisible() // the keyboard brought the focus here: after a click the row is only selected, it shows no focus outline
	l = l.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputKeyDown || ev.Mods != 0 {
			return
		}
		switch ev.Key {
		case ui.KeyEnter:
			st.sawEnter = true
			st.freshEnter = st.freshEnter || !ev.Repeat
		case ui.KeyPageDown:
			st.page, st.pageFrom = 1, st.row
		case ui.KeyPageUp:
			st.page, st.pageFrom = -1, st.row
		}
	})
	l = l.Rows(func(r ui.ListRow) {
		if p.Row == nil {
			return
		}
		p.Row(RowListRow{C: r.Context, Index: r.Index, Current: r.Selected(), Hovered: r.Hovered(), ListFocused: r.ListFocused() && fv})
	})
	if p.Count == 0 && p.Empty != nil {
		l.Children(p.Empty)
	}
	res.Changed = l.Changed()
	if st.focusWant && rowListNow().Sub(st.focusAt) > rowListFocusTTL {
		st.focusWant = false // stale: made while the list was not built
	}
	if st.focusWant {
		// Focus: choose the row asked for, bring it into view and give the list the keyboard (once).
		st.focusWant = false
		if p.Count > 0 {
			row := st.focusRow
			if row < 0 {
				row = max(st.row, 0)
			}
			row = min(row, p.Count-1)
			if row != st.row {
				res.Changed = true
			}
			st.list.Choose(row)
			st.row = row
			st.list.ScrollIntoView(row)
			st.list.Focus(c)
		}
	}
	// Enter submits at every auto-repeat of a held key, which would place a call
	// again and again: an Enter counts once per press; a double click always counts.
	if l.Submitted() && (!st.sawEnter || st.freshEnter) {
		res.Activated = st.row
	}
	st.sawEnter, st.freshEnter = false, false
	// Page Up and Page Down choose a page away on every platform (MyGo's list
	// only does on Linux and Windows).
	if pg := st.page; pg != 0 {
		st.page = 0
		first, last := st.list.Visible()
		n := max(last-first, 1)
		to := max(0, min(max(st.row, 0)+pg*n, p.Count-1))
		if p.Count > 0 && to != st.row && st.row == st.pageFrom { // MyGo's own paging (Linux, Windows) already moved it otherwise
			st.list.Choose(to)
			st.row = to
			st.list.ScrollIntoView(to)
			res.Changed = true
		}
	}
	// A list with the focus and no row chosen has no row to show it on: outline the list.
	if p.Count > 0 && st.row < 0 && st.list.Focused(c) && l.FocusVisible() {
		ui.Box(c.Key("focus")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(tokens.Radius).
			Border(tokens.RowFocusWidth, env.P.Focus).IgnoreInput(true).AccessHidden(true).ZIndex(2)
	}
	res.Rect = l.Bounds()
}

// rowListLook paints the row of a list: the chosen row's leading bar and the
// focus outline when the list has the focus. The fill is the list's (the
// soft accent), a hover fill for the others.
func rowListLook(c *ui.Context, env theme.Env, r *RowListRow) (bg ui.Color) {
	bg = ui.Transparent
	if r.Hovered && !r.Current {
		bg = env.P.Hover.Alpha(tokens.HoverRowAlpha)
	}
	return bg
}

// rowListDecor draws, inside a row of a list, the selection bar and the focus
// outline. It must be called inside the row's positioned container.
func rowListDecor(c *ui.Context, env theme.Env, r *RowListRow) {
	if r.Current {
		ui.Box(c.Key("bar")).Absolute().Left(0).Top(tokens.SelectionBarInset).Bottom(tokens.SelectionBarInset).Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).
			Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
		if r.ListFocused {
			ui.Box(c.Key("focus")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(tokens.Radius).
				Border(tokens.RowFocusWidth, env.P.Focus).IgnoreInput(true).AccessHidden(true).ZIndex(2)
		}
	}
}

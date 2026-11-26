package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
)

// The revealed call-back button sits tokens.RowGap from the time column, and clear of the right edge by RowTrailPadEnd, so
// that its focus outline (2 DIPs, 3 DIPs off the box) never touches the 2 DIP outline of the selected row.
func TestHistoryRowTrailingButtonGapAndOutline(t *testing.T) {
	for _, w := range []int{320, 360, 760} {
		h, tt := newRowListHarness(t, "history", 3, kittest.Options{W: w, H: 400, ReduceMotion: true})
		kittest.Settle(tt)
		kittest.Tab(tt) // the list takes the focus on the first row, which becomes the current one
		kittest.Settle(tt)
		btn, ok := tt.Access("Rappeler Contact 0")
		if !ok || btn.Bounds.W == 0 {
			t.Fatalf("w=%d: no call-back button on the current row", w)
		}
		timeRect, ok := tt.Find("14:02")
		if !ok {
			t.Fatalf("w=%d: no time", w)
		}
		if gap := btn.Bounds.X - (timeRect.X + timeRect.W); gap < tokens.RowGap-0.5 {
			t.Errorf("w=%d: gap from the time to the button %.1f, want at least %v", w, gap, tokens.RowGap)
		}
		row := h.res.Rect
		reach := tokens.OutlineOffsetSupport + tokens.OutlineWidth // the button's own focus outline
		if right := (row.X + row.W) - (btn.Bounds.X + btn.Bounds.W); right < tokens.RowFocusWidth+reach-0.5 {
			t.Errorf("w=%d: the button is %.1f from the row edge, its outline (%.0f) would touch the row's %v DIP outline", w, right, reach, tokens.RowFocusWidth)
		}
	}
}

// The same on the plain (non-list) shell used by a row outside a RowList.
func TestHistoryRowShellGap(t *testing.T) {
	var res HistoryRowResult
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			res = HistoryRow(c, HistoryRowProps{Key: "r", Direction: DirIncoming, Name: "Alice", Detail: "Bureau", Time: "14:02", CanCallBack: true, CallBackLabel: "Rappeler Alice", Reveal: true})
		})
	}, kittest.Options{W: 360, H: 200, ReduceMotion: true})
	kittest.Settle(tt)
	btn, _ := tt.Access("Rappeler Alice")
	timeRect, _ := tt.Find("14:02")
	if gap := btn.Bounds.X - (timeRect.X + timeRect.W); gap < tokens.RowGap-0.5 {
		t.Errorf("gap %.1f, want at least %v", gap, tokens.RowGap)
	}
	if right := (res.Rect.X + res.Rect.W) - (btn.Bounds.X + btn.Bounds.W); right < tokens.RowTrailPadEnd-0.5 {
		t.Errorf("button %.1f from the edge, want %v", right, tokens.RowTrailPadEnd)
	}
}

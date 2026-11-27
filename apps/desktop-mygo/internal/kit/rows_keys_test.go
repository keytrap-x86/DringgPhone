package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

// Enter on a history or contact row activates once, however the key and the frame
// line up and however long it is held: the row claims Enter with a shortcut, so MyGo
// never turns it into a click and the old "Enter is down in the click frame" guess is gone.
func TestRowEnterActivatesOncePerPressAndSpaceSelects(t *testing.T) {
	for _, kind := range []string{"history", "contact"} {
		var sel, act, back int
		tt := stretchView(t, kittest.Options{W: 400, H: 200}, func(c *ui.Context, env theme.Env) {
			if kind == "history" {
				r := HistoryRow(c, HistoryRowProps{Key: 1, Name: "Alice Martin", Detail: "Bureau", Time: "14:02", CanCallBack: true, CallBackLabel: "Rappeler"})
				if r.Select {
					sel++
				}
				if r.Activate {
					act++
				}
				if r.CallBack {
					back++
				}
				return
			}
			r := ContactRow(c, ContactRowProps{Key: 1, Name: "Alice Martin", Address: "602", CanCall: true, CallLabel: "Appeler"})
			if r.Select {
				sel++
			}
			if r.Activate {
				act++
			}
			if r.Call {
				back++
			}
		})
		kittest.Tab(tt)
		// A press and release before the next build, a held key with auto-repeat, and a second press.
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		if act != 1 || back != 0 {
			t.Errorf("%s: one Enter: activate=%d callback=%d", kind, act, back)
		}
		tt.KeyDown(ui.KeyEnter)
		tt.Frame()
		for i := 0; i < 20; i++ {
			tt.Advance(40 * time.Millisecond)
			tt.KeyRepeat(0, ui.KeyEnter)
			tt.Frame()
		}
		tt.KeyUp(ui.KeyEnter)
		tt.Frame()
		if act != 2 {
			t.Errorf("%s: a held Enter activated %d times in all, want 2 (one per press)", kind, act)
		}
		before := sel
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		tt.Frame()
		if sel != before+1 || act != 2 {
			t.Errorf("%s: Space: select %d->%d activate %d, want a selection and no activation", kind, before, sel, act)
		}
	}
}

// After a compact pane swap the focus is on nothing; SplitView says so.
func TestSplitViewReportsThePaneSwap(t *testing.T) {
	var mode LayoutMode
	detail := false
	var res SplitViewResult
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		res = SplitView(c, SplitViewProps{Key: "sv", Mode: &mode, ShowDetail: detail,
			List:   func(l SplitLayout) { Button(c, ButtonProps{Key: "l", Label: "Ouvrir"}) },
			Detail: func(l SplitLayout) { Button(c, ButtonProps{Key: "d", Label: "Retour"}) }})
	}, kittest.Options{W: 400, H: 400, ReduceMotion: true})
	if res.Pane != PaneList || res.Swapped {
		t.Fatalf("first frame: pane %v swapped %v", res.Pane, res.Swapped)
	}
	tt.Frame()
	if res.Swapped {
		t.Error("a frame with no change reports a swap")
	}
	detail = true
	tt.Frame()
	if res.Pane != PaneDetail || !res.Swapped {
		t.Errorf("after the push: pane %v swapped %v", res.Pane, res.Swapped)
	}
	tt.Frame()
	if res.Swapped {
		t.Error("the swap is reported more than once")
	}
	detail = false
	tt.Frame()
	if res.Pane != PaneList || !res.Swapped {
		t.Errorf("after the pop: pane %v swapped %v", res.Pane, res.Swapped)
	}
}

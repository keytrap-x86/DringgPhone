package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
)

func TestIncomingPopupShortcutsAreGuardedAndShareTheCardLatch(t *testing.T) {
	var latch CallLatch
	id, rearm := 1, uint64(0)
	answers, declines := 0, 0
	tt := kittest.New(t, func(c *ui.Context) {
		a, d := IncomingShortcuts(c, IncomingShortcutProps{CallID: id, Rearm: rearm, Latch: &latch, Mod: ui.Super})
		if a {
			answers++
		}
		if d {
			declines++
		}
	}, kittest.Options{})
	tt.Key(ui.Super, ui.KeyEnter)
	tt.Frame()
	if answers != 0 {
		t.Fatal("an immediate activation answered")
	}
	tt.Advance(time.Second)
	tt.Frame()
	tt.KeyRepeat(ui.Super, ui.KeyEnter)
	tt.Frame()
	if answers != 0 {
		t.Fatal("a held shortcut answered")
	}
	tt.Key(ui.Super, ui.KeyEnter)
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if answers != 1 || declines != 0 {
		t.Fatalf("answer=%d decline=%d", answers, declines)
	}
	if latch.take(id, ControlAnswer.latch(), rearm) {
		t.Fatal("the visible card could answer a second time")
	}
	rearm++
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if declines != 1 {
		t.Fatal("failed-attempt rearm did not allow decline")
	}
	id++
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if declines != 1 {
		t.Fatal("new call inherited the shortcut guard clock")
	}
	tt.Advance(time.Second)
	tt.SetWindowActive(false)
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if declines != 1 {
		t.Fatal("inactive popup declined")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if declines != 1 {
		t.Fatal("activation inherited a stale guard clock")
	}
	tt.Advance(time.Second)
	tt.Frame()
	tt.Key(ui.Super, ui.KeyD)
	tt.Frame()
	if declines != 2 {
		t.Fatal("guarded explicit decline did not work")
	}
}

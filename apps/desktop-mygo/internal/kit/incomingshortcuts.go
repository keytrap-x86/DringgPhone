package kit

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// IncomingShortcutProps enables the explicit Mod+Enter / Mod+D shortcuts of
// the incoming popup. Pass the same latch and Rearm as its visible card. It is
// intentionally opt-in: ordinary main-window call controls keep rule 11.
type IncomingShortcutProps struct {
	CallID any
	Rearm  uint64
	Latch  *CallLatch
	Mod    ui.Modifiers
}

type incomingShortcutState struct {
	guard  callGuard
	active bool
	since  time.Time
}

// IncomingShortcuts reports a fresh explicit answer/decline shortcut only while
// this window has the keyboard and 600ms have passed since activation or a new
// call appeared. Repeats and cross-control duplicates share the card's latch.
// Plain Enter and Space remain owned by the focused card button.
func IncomingShortcuts(c *ui.Context, p IncomingShortcutProps) (answer, decline bool) {
	root := ui.Box(c.Key("incoming-shortcuts")).Size(0, 0).AccessHidden(true).IgnoreInput(true)
	s := ui.Local(root, "state", func() incomingShortcutState { return incomingShortcutState{} })
	fresh := s.guard.sync(p.CallID, p.Rearm)
	s.guard.latch = p.Latch
	active := c.WindowActive()
	if fresh || (active && !s.active) {
		s.since = c.Now()
	}
	s.active = active
	if !active || p.Mod == 0 {
		return
	}
	ans := c.Shortcut(p.Mod, ui.KeyEnter) && !c.ShortcutRepeated()
	dec := c.Shortcut(p.Mod, ui.KeyD) && !c.ShortcutRepeated()
	if IncomingGuardActive(c.Now(), s.since) {
		return
	}
	if ans {
		answer = s.guard.take(ControlAnswer)
	}
	if dec {
		decline = s.guard.take(ControlDecline)
	}
	return
}

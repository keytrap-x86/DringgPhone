package kit

import (
	"github.com/egoist/mygo/ui"
)

// HangUpProps describes a standalone Hang up control: the guarded full-width Hang up button a screen pins under its content
// when the call card has no room for its own (CallCardProps.NoHangUp). It is the same control as the card's own button
// and follows the same rule (kit/doc.go, rule 11).
type HangUpProps struct {
	// Probe names the actual guarded button for development automation.
	Probe string
	// Label is the visible text ("Raccrocher"); AccessLabel the accessible name ("Raccrocher l'appel avec Alice"), which
	// defaults to Label. Hint is the shortcut text of the tooltip ("Cmd+Maj+H"). One of Label and AccessLabel is required.
	Label, AccessLabel, Hint string
	// Compact makes the button 40 high (SizeLg) instead of the 56 high call button, for a pinned bar at a small window height.
	Compact bool
	// Disabled disables the button (a hang up already sent).
	Disabled bool
	// CallID identifies the call (comparable; the application passes the call's id, never a position). The guard clock
	// and the one-report latch are kept per CallID and start over when it changes, so a button armed for one call is never
	// armed for another that comes to the same place.
	CallID any
	// Rearm re-arms the button after a hang up that failed: the application raises the counter (monotonically) and the
	// button reports once more. It clears the latch only; the guard clock belongs to the call.
	Rearm uint64

	// Latch is the screen's shared report latch (see CallLatch): set it when this control can be swapped for, or shown beside,
	// another one of the same call. Nil keeps the control's own.
	Latch *CallLatch
	Key   any
}

// HangUpResult is what a HangUpButton reports for one frame.
type HangUpResult struct {
	// HangUp: the button was pressed and the guard allowed it. It is reported at most once per CallID (until Rearm is raised),
	// whatever the input: a double click, a held key or a second press report nothing more.
	HangUp bool
	// Guarded: a key press was dropped by the 600 ms guard (tokens.IncomingGuard from the focus) or was an auto-repeat.
	Guarded bool
	// Rect is the rectangle of the control, for anchoring.
	Rect ui.Rect
}

// HangUpButton draws the guarded Hang up control. Enter and Space are claimed by the button as element shortcuts, so a key
// is never a click; a key activates only if it is a fresh press (not an auto-repeat) and 600 ms have passed since the button
// gained the keyboard focus; a pointer or assistive press is never guarded; the button reports once per CallID, and again
// after Rearm is raised (a hang up that failed). The guard and the latch live in this control, keyed by CallID: build it
// with the same Key and CallID for the whole life of the call. A screen that shows the card's own Hang up at some heights and
// this one at others, or that hides this one for a frame, MUST pass one shared CallLatch as Latch to both, or the swap or the
// remount reports the hang up twice.
//
//	if kit.HangUpButton(c, kit.HangUpProps{Label: tr("Raccrocher"), CallID: call.ID, Rearm: call.HangUpRetries}).HangUp { hangUp(call.ID) }
func HangUpButton(c *ui.Context, p HangUpProps) HangUpResult {
	var res HangUpResult
	key := p.Key
	if key == nil {
		key = "hangup-bar"
	}
	root := ui.Row(c.Key(key)).AlignSelf(ui.Stretch).MinWidth(0).Shrink(0)
	g, _ := guardOfL(root, p.CallID, p.Rearm, p.Latch)
	res.Rect = root.Bounds()
	root.Children(func() {
		res.HangUp = hangUpControl(c, g, p.Label, p.AccessLabel, p.Hint, p.Compact, p.Disabled, &res.Guarded, p.Probe)
	})
	return res
}

// hangUpControl draws the Hang up button of a card or a bar and reads it through guard g (ControlHangUp). It is the one
// implementation behind CallCard's own button and HangUpButton.
func hangUpControl(c *ui.Context, g *callGuard, label, access, hint string, compact, disabled bool, guarded *bool, probe string) bool {
	size := SizeCall
	if compact {
		size = SizeLg
	}
	b := Button(c, ButtonProps{Key: "hangup", Label: label, AccessLabel: access, Icon: IconPhoneOff, Variant: VariantDanger, Size: size, Disabled: disabled}).Grow(1)
	b = Probe(c, probe, b)
	if hint != "" {
		Tooltip(c, b, TooltipProps{Text: hint})
	}
	return g.press(c, b, ControlHangUp, disabled, guarded, nil)
}

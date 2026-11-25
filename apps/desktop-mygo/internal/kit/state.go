package kit

import "github.com/egoist/mygo/ui"

// State is what a control draws from, read from the element once, before it
// is styled. Priority when styles conflict: Disabled, Pressed, Hovered; Focus
// is independent and only true for keyboard focus.
type State struct {
	Disabled bool
	Pressed  bool
	Hovered  bool
	Focus    bool // focus-visible: the focus came from the keyboard
	// On is the state of a toggle that is switched on (Button.Pressed true):
	// not the momentary press, which is Pressed.
	On bool
}

// stateOf reads the state of a freshly built ButtonBase-like element. A
// disabled element never reports hover or press, as the CSS rules exclude
// :disabled.
func stateOf(e ui.Element, disabled bool) State {
	if disabled {
		return State{Disabled: true}
	}
	return State{Pressed: e.Pressed(), Hovered: e.Hovered(), Focus: e.FocusVisible()}
}

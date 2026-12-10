package present

import (
	"testing"

	"dringgphone/desktop/internal/core/state"
)

// new (no Rust test): the colour tokens the presentations return keep the exact hex values of spec section 5.2
// (Rust design::tests::colour_hex_values_match_spec, state rows only).
func TestStateColourTokens(t *testing.T) {
	for _, c := range []struct {
		tok         ColorToken
		name        string
		light, dark uint32
	}{
		{ColorStateOK, "state-ok", 0x236E4E, 0x8DD7AE},
		{ColorStateWarn, "state-warn", 0x8A601B, 0xEAC17C},
		{ColorStateError, "state-error", 0xB22C40, 0xFFA1AD},
		{ColorStateIncoming, "state-incoming", 0x013DC4, 0x8DB4FF},
		{ColorStateEnded, "state-ended", 0x635D57, 0xA3A3A3},
	} {
		eq(t, c.tok.Name, c.name)
		eq(t, c.tok.Value(ColorSchemeLight), c.light, c.name)
		eq(t, c.tok.Value(ColorSchemeDark), c.dark, c.name)
	}
}

// new: the exported colour variables are a read-only convenience: assigning to one changes no presentation.
func TestAssigningTheExportedColourVariablesChangesNothing(t *testing.T) {
	saved := ColorStateOK
	defer func() { ColorStateOK = saved }()
	ColorStateOK = ColorToken{"hacked", 1, 2}
	eq(t, EngineStatusPresentation(en, state.EngineRunningStatus()).Color, StateColor(StateOK))
	eq(t, StateColor(StateOK).Name, "state-ok")
	eq(t, StateColor(StateEnded).Name, "state-ended")
	eq(t, StateColor(StateColorKind(99)).Name, "state-ended", "an unknown kind is the neutral colour")
	for k, name := range map[StateColorKind]string{StateWarn: "state-warn", StateError: "state-error", StateIncoming: "state-incoming"} {
		eq(t, StateColor(k).Name, name)
	}
}

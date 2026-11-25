package present

import "testing"

// new (no Rust test): the colour tokens the presentations return keep the exact hex values of spec section 5.2
// (Rust design::tests::colour_hex_values_match_spec, state rows only).
func TestStateColourTokens(t *testing.T) {
	for _, c := range []struct {
		tok         ColorToken
		name        string
		light, dark uint32
	}{
		{ColorStateOK, "state-ok", 0x14803C, 0x3DD68C},
		{ColorStateWarn, "state-warn", 0x8A5700, 0xE8B04B},
		{ColorStateError, "state-error", 0xC0262D, 0xFF7A7A},
		{ColorStateIncoming, "state-incoming", 0x5746E0, 0xA69BFF},
		{ColorStateEnded, "state-ended", 0x5E6674, 0x9AA3B0},
	} {
		eq(t, c.tok.Name, c.name)
		eq(t, c.tok.Value(ColorSchemeLight), c.light, c.name)
		eq(t, c.tok.Value(ColorSchemeDark), c.dark, c.name)
	}
}

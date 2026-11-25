package present

// Design values the presentation functions need. Ported from `dringg-app-core/src/design/mod.rs` (only the colour
// token type, the five semantic state colours the presentations return, and the colour scheme the appearance
// preference resolves to; everything else in that file is UI-toolkit specific and is not ported here).

// ColorScheme is the light or dark appearance (Rust `design::ColorScheme`).
type ColorScheme int

// ColorScheme values.
const (
	ColorSchemeLight ColorScheme = iota
	ColorSchemeDark
)

// ColorToken is a colour token with exact light and dark sRGB hex values (Rust `design::ColorToken`, spec section
// 5). The UI layer maps a token to its theme by Name. Comparable.
type ColorToken struct {
	Name  string
	Light uint32
	Dark  uint32
}

// Value is the sRGB hex value of the token in a scheme (Rust `ColorToken::value`).
func (t ColorToken) Value(scheme ColorScheme) uint32 {
	if scheme == ColorSchemeDark {
		return t.Dark
	}
	return t.Light
}

// Semantic state colours (spec section 5.2; Rust `design::color::STATE_*`).
var (
	ColorStateOK       = ColorToken{"state-ok", 0x14803C, 0x3DD68C}
	ColorStateWarn     = ColorToken{"state-warn", 0x8A5700, 0xE8B04B}
	ColorStateError    = ColorToken{"state-error", 0xC0262D, 0xFF7A7A}
	ColorStateIncoming = ColorToken{"state-incoming", 0x5746E0, 0xA69BFF}
	ColorStateEnded    = ColorToken{"state-ended", 0x5E6674, 0x9AA3B0}
)

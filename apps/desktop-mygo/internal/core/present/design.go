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

// Semantic state colours (spec section 5.2; Rust `design::color::STATE_*`). The presentations build their tokens with
// the unexported functions below, so the exported variables are only a read-only convenience: assigning to one has NO
// effect on any presentation. (They stay variables, not functions, because a struct cannot be a constant and
// internal/platform/tray reads them as values; new code should call [StateColor].)
var (
	ColorStateOK       = colorStateOK()
	ColorStateWarn     = colorStateWarn()
	ColorStateError    = colorStateError()
	ColorStateIncoming = colorStateIncoming()
	ColorStateEnded    = colorStateEnded()
)

func colorStateOK() ColorToken       { return ColorToken{"state-ok", 0x14803C, 0x3DD68C} }
func colorStateWarn() ColorToken     { return ColorToken{"state-warn", 0x8A5700, 0xE8B04B} }
func colorStateError() ColorToken    { return ColorToken{"state-error", 0xC0262D, 0xFF7A7A} }
func colorStateIncoming() ColorToken { return ColorToken{"state-incoming", 0x5746E0, 0xA69BFF} }
func colorStateEnded() ColorToken    { return ColorToken{"state-ended", 0x5E6674, 0x9AA3B0} }

// StateColorKind names one of the semantic state colours.
type StateColorKind int

// StateColorKind values.
const (
	StateOK StateColorKind = iota
	StateWarn
	StateError
	StateIncoming
	StateEnded
)

// StateColor returns the token of a semantic state colour as a fresh value (nothing shared, nothing assignable). An
// unknown kind is the neutral "ended" colour.
func StateColor(k StateColorKind) ColorToken {
	switch k {
	case StateOK:
		return colorStateOK()
	case StateWarn:
		return colorStateWarn()
	case StateError:
		return colorStateError()
	case StateIncoming:
		return colorStateIncoming()
	}
	return colorStateEnded()
}

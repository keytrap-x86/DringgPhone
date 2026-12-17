package kit

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// InputVariant is the look of an Input: the shadcn Input of ui-spec 4.1 and
// the overrides the app puts on it (support.css, app.css, a search field and
// the log console).
type InputVariant uint8

const (
	// InputDefault is the shadcn input: 36 high, 14/20, surface fill (30 %
	// input fill in dark), strong border, shadow-xs, border + 3 DIP ring on focus.
	InputDefault InputVariant = iota
	// InputForm is a support-theme field: 39 high, 13px, raised fill, no
	// resting shadow. In the source an unlayered box-shadow:none and
	// border-color beat the focus utilities, which leaves no focus mark
	// at all; here the border and the 3 DIP ring still show (ui-spec 1.9).
	InputForm
	// InputApp is the app.css field: 38 high, 12px, muted fill, shadow and ring kept.
	InputApp
	// InputCode is the large code field: 44 high, mono 17/500, surface
	// fill, no shadow, accent border + 2 DIP accent-border halo on focus.
	InputCode
	// InputSearch is the list search: 38 high, 13px, muted fill, left
	// padding 34 for the icon given as Leading.
	InputSearch
	// InputLog is the log console search: 32 high, 12px, strong border,
	// padding 5/8, no shadow, 2 DIP accent outline at offset 2 on focus.
	InputLog
)

// InputProps describes one text field. The zero value (plus Value) is the
// default shadcn input. Value is owned by the caller: the input edits it in
// place on the UI thread and reports Changed() / Submitted() on the result.
type InputProps struct {
	// Value is the edited text (required).
	Value   *string
	Variant InputVariant
	// Placeholder shows while the field is empty, in the muted color.
	Placeholder string
	// AccessLabel names the field for screen readers (there is no label
	// element to point at in MyGo).
	AccessLabel string
	// Password hides the text and keeps it from the clipboard (B-24).
	Password bool
	Disabled bool
	// Invalid draws the destructive border and ring (aria-invalid).
	Invalid  bool
	ReadOnly bool
	// MaxLength limits the text in UTF-16 units; 0 means no limit.
	MaxLength int
	// IntRange makes Up and Down step the number in the field by one within
	// [Min, Max], as the arrows of an <input type="number" min max step=1>. The
	// text stays a plain text field (MyGo has no number field that takes the
	// look of the app); the digits filter is the caller's.
	IntRange *IntRange
	// NoSuggestions turns off on-screen keyboard corrections and system
	// autofill: the closest MyGo has to autocomplete="off" spellcheck="false"
	// (the text input traits are not readable from a Tester).
	NoSuggestions bool
	AutoFocus     bool
	// Height overrides the variant's height (the connect row uses 40).
	Height float32
	// Text overrides the variant's text style.
	Text *tokens.TextStyle
	// Leading is an icon drawn inside the field at the start; only the
	// search variant makes room for it (left 11, 15 DIPs).
	Leading *ui.SVG
	// Key gives a stable identity when several fields share a place.
	Key any
}

// IntRange bounds a field stepped by the arrow keys.
type IntRange struct{ Min, Max int }

// StepInt returns the text after an arrow key: Up adds one, Down removes one,
// both clamped to the range; an empty or unreadable field starts at Min. It
// reports false for other keys.
func StepInt(text string, r IntRange, up bool) string {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	switch {
	case err != nil:
		n = r.Min
	case up:
		n++
	default:
		n--
	}
	return strconv.Itoa(max(r.Min, min(r.Max, n)))
}

// FieldLook is what a text field draws in one state.
type FieldLook struct {
	Background  ui.Color
	Foreground  ui.Color
	Placeholder ui.Color
	Border      ui.Color
	Shadow      bool     // shadow-xs under the box
	Ring        ui.Color // color of the ring or halo drawn on focus
	RingWidth   float32  // 0: no ring; 3 shadcn ring; 2 connect halo
	Outline     bool     // MyGo's own 2 DIP accent outline at offset 2 (log search)
	Selection   ui.Color // highlight of selected text (--ui-selection: the accent made dark text 2.3:1 in light and light text 1:1 in dark)
}

// InputLook returns what a variant draws for a state. Focus is true while the
// field has the focus: unlike buttons, a text field shows it for pointer
// focus too (CSS :focus-visible always matches text inputs). A disabled field
// shows no focus. It is a pure function of the theme and the state.
func InputLook(env theme.Env, v InputVariant, s State, invalid bool) FieldLook {
	p := env.P
	l := FieldLook{
		Background: p.Surface, Foreground: p.Text, Placeholder: p.TextMuted,
		Border: p.BorderStrong, Shadow: true, Selection: p.Selection,
	}
	if env.Dark {
		l.Background = p.BorderStrong.Alpha(tokens.InputDarkFillAlpha).Over(p.Surface)
	}
	// The ring of a focused field is the focus colour whether or not the field is invalid: the invalid state is told by the
	// destructive border (and the message), the focus by the ring. A ring in the destructive colour at 20 % / 40 % (the shadcn
	// aria-invalid ring) left a focused invalid field with no focus indicator of 3:1 (focus_audit_test.go).
	ring := p.Focus.Alpha(tokens.FieldRingAlpha)
	focus := s.Focus && !s.Disabled
	switch v {
	case InputDefault:
		if focus {
			l.RingWidth = tokens.RingWidth
		}
	case InputApp, InputSearch:
		l.Background = p.SurfaceMuted
		if focus {
			l.RingWidth = tokens.RingWidth
		}
	case InputForm:
		l.Background, l.Shadow = p.SurfaceRaised, false
		if focus {
			l.RingWidth = tokens.RingWidth
		}
	case InputCode:
		l.Background, l.Shadow = p.Surface, false
		if focus {
			l.RingWidth, ring = tokens.CodeInputHalo, p.AccentBorder
		}
	case InputLog:
		l.Background, l.Border, l.Shadow = p.Surface, p.BorderStrong, false
		l.Outline = focus
	}
	l.Ring = ring
	if focus {
		l.Border = p.Focus // --ui-focus: the accent in light, a mid blue in dark (a white border read as a bright box on the near-black surface)
	}
	if invalid {
		l.Border = p.DangerSolid // aria-invalid:border-destructive
		if v == InputForm || env.Dark {
			// Light support fields and all dark inputs use --ui-danger (#b22c40 / #ff8a98)
			// so the invalid border stays >= 3:1 against every dark field fill.
			l.Border = p.Danger
		}
	}
	return l
}

type inputBox struct {
	height, padY, padX, padLeft float32
	text                        tokens.TextStyle
}

func inputBoxOf(v InputVariant) inputBox {
	switch v {
	case InputForm:
		return inputBox{tokens.FieldHeightSupport, tokens.InputPaddingY, tokens.InputPaddingX, 0, tokens.FieldInputSupport}
	case InputApp:
		return inputBox{tokens.FieldHeightApp, tokens.InputPaddingY, tokens.InputPaddingX, 0, tokens.FieldInputApp}
	case InputCode:
		return inputBox{tokens.CodeInputHeight, 0, tokens.InputPaddingX, 0, tokens.CodeInput}
	case InputSearch:
		return inputBox{tokens.SearchInputHeight, tokens.InputPaddingY, tokens.InputPaddingX, tokens.SearchInputPadLeft, tokens.FieldInputSearch}
	case InputLog:
		return inputBox{tokens.LogSearchHeight, tokens.LogSearchPadY, tokens.LogSearchPadX, 0, tokens.FieldInputLog}
	}
	return inputBox{tokens.InputHeight, tokens.InputPaddingY, tokens.InputPaddingX, 0, tokens.InputText}
}

// Input draws a single-line text field and returns the editing element:
//
//	if kit.Input(c, kit.InputProps{Value: &w.name, AccessLabel: tr("Nom")}).Changed() { ... }
//
// The field is as wide as its parent leaves it (w-full min-w-0). A disabled
// field takes no focus or typing and shows at half opacity with the
// not-allowed cursor.
func Input(c *ui.Context, p InputProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	if p.Variant == InputCode && p.Placeholder != "" {
		return codeField(cc, env, p)
	}
	if p.Leading == nil || p.Variant != InputSearch {
		return inputField(cc, env, p)
	}
	var field ui.Element
	h := inputBoxOf(p.Variant).height
	if p.Height > 0 {
		h = p.Height
	}
	// Relative box holding the field and the icon (.search-field).
	ui.Box(cc).WidthPercent(100).MinWidth(0).Shrink(1).Children(func() {
		field = inputField(c, env, p)
		ui.Icon(c, p.Leading).FontSize(tokens.SearchIconSize).Absolute().
			Left(tokens.SearchIconLeft).Top((h - tokens.SearchIconSize) / 2).
			TextColor(env.P.TextMuted).IgnoreInput(true)
	})
	return field
}

// codeField is the code field: it always sits in the same box, so typing
// never changes the tree and the focus stays. While it is empty its
// placeholder is drawn by hand because the source gives it another size than the typed text
// (`::placeholder` 13 / 400, home.css:19) and MyGo styles both alike. The
// element's own placeholder stays, transparent, for assistive technology.
func codeField(c *ui.Context, env theme.Env, p InputProps) ui.Element {
	var field ui.Element
	ui.Box(c.Key("code-box")).WidthPercent(100).MinWidth(0).Shrink(1).Children(func() {
		field = inputField(c, env, p)
		if p.Value == nil || *p.Value != "" {
			return
		}
		hint := ui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Padding(0, tokens.InputPaddingX).AlignItems(ui.Center).IgnoreInput(true)
		if p.Disabled {
			hint = hint.Opacity(tokens.DisabledOpacity) // as the dimmed field
		}
		hint.Children(func() {
			Text(c, p.Placeholder, tokens.CodePlaceholder).TextColor(env.P.TextMuted).SingleLine()
		})
	})
	return field
}

func inputField(c *ui.Context, env theme.Env, p InputProps) ui.Element {
	e := ui.TextInputBase(c, p.Value)
	st := State{Disabled: p.Disabled, Focus: e.Focused()}
	look := InputLook(env, p.Variant, st, p.Invalid)
	box := inputBoxOf(p.Variant)
	if p.Height > 0 {
		box.height = p.Height
	}
	if p.Text != nil {
		box.text = *p.Text
	}
	height := box.height
	if sc := textScale(c); sc > 1 {
		need := float32(int(box.text.Size*sc*1.35 + 2*box.padY + 4))
		if need > height {
			height = need
		}
	}
	padLeft := box.padX
	if box.padLeft > 0 {
		padLeft = box.padLeft
	}

	e = e.Label(p.AccessLabel).Height(height).WidthPercent(100).MinWidth(0).Shrink(1).
		Padding(box.padY, box.padX, box.padY, padLeft).Radius(tokens.Radius).
		FocusRing(false).Disabled(p.Disabled).ReadOnly(p.ReadOnly).Invalid(p.Invalid)
	if p.Placeholder != "" {
		e = e.Placeholder(p.Placeholder)
	}
	if p.Password {
		e = e.Password()
	}
	if p.MaxLength > 0 {
		e = e.MaxLength(p.MaxLength)
	}
	if p.AutoFocus {
		e = e.AutoFocus()
	}
	if r := p.IntRange; r != nil {
		e = e.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 || (k.Key != ui.KeyUp && k.Key != ui.KeyDown) {
				return false
			}
			k.SetText(StepInt(k.Text(), *r, k.Key == ui.KeyUp))
			return true
		})
	}
	if p.NoSuggestions {
		e = e.Autocorrect(false).Autofill(ui.AutofillNone)
	}
	if p.Disabled {
		e = e.Cursor(ui.CursorNotAllowed)
	} else {
		e = e.Cursor(ui.CursorText)
	}
	e = styleFor(c, e, box.text)
	placeholder := look.Placeholder
	if p.Variant == InputCode && p.Value != nil && *p.Value == "" && p.Placeholder != "" {
		placeholder = ui.Transparent // codeField draws it
	}
	e = e.TextColor(look.Foreground).PlaceholderColor(placeholder).SelectionColor(look.Selection).
		Background(look.Background).Border(tokens.BorderWidth, fade(e, env, "border", look.Border))
	if look.Shadow {
		e = e.Shadow(tokens.ShadowXS.X, tokens.ShadowXS.Y, tokens.ShadowXS.Blur, tokens.ShadowXS.Spread, tokens.ShadowXS.Resolve(env.P))
	}
	if look.RingWidth > 0 {
		e = e.Shadow(0, 0, 0, look.RingWidth, look.Ring)
	}
	if look.Outline {
		e = supportOutline(e, env, tokens.OutlineOffsetSelect)
	}
	return e
}

// TextAreaProps describes the multi-line field of the security settings
// (.security-addresses, support.css:32).
type TextAreaProps struct {
	Value       *string
	AccessLabel string
	Placeholder string
	Disabled    bool
	Invalid     bool
	ReadOnly    bool
	// MinHeight overrides the 100 DIP minimum.
	MinHeight float32
	// MaxLength limits the text in UTF-16 units; 0 means no limit.
	MaxLength int
	Key       any
}

// TextAreaLook returns what the text area draws: raised fill, strong border,
// accent border and a 3 DIP accent-border outline on focus, destructive
// border when invalid.
func TextAreaLook(env theme.Env, s State, invalid bool) FieldLook {
	p := env.P
	l := FieldLook{Background: p.SurfaceRaised, Foreground: p.Text, Placeholder: p.TextMuted, Border: p.BorderStrong, Selection: p.Selection}
	if s.Focus && !s.Disabled {
		l.Border, l.Ring, l.RingWidth = p.Focus, p.AccentBorder, tokens.RingWidth
	}
	if invalid {
		l.Border = p.Danger // support.css:7: the text area is a .field child
	}
	return l
}

// TextArea draws the multi-line field. It grows with its text from MinHeight
// and shows at 55 % when disabled. Read Changed() on the result.
func TextArea(c *ui.Context, p TextAreaProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.TextAreaBase(cc, p.Value)
	look := TextAreaLook(env, State{Disabled: p.Disabled, Focus: e.Focused()}, p.Invalid)
	minH := p.MinHeight
	if minH == 0 {
		minH = tokens.TextAreaMinHeight
	}
	e = e.Label(p.AccessLabel).WidthPercent(100).MinWidth(0).MinHeight(minH).
		Padding(tokens.TextAreaPadY, tokens.TextAreaPadX).Radius(tokens.Radius).
		FocusRing(false).Disabled(p.Disabled).DimDisabled(false).ReadOnly(p.ReadOnly).Invalid(p.Invalid)
	if p.Placeholder != "" {
		e = e.Placeholder(p.Placeholder)
	}
	if p.MaxLength > 0 {
		e = e.MaxLength(p.MaxLength)
	}
	if p.Disabled {
		e = e.Opacity(tokens.DisabledOpacityTextArea).Cursor(ui.CursorNotAllowed)
	} else {
		e = e.Cursor(ui.CursorText)
	}
	e = styleFor(c, e, tokens.TextAreaText)
	e = e.TextColor(look.Foreground).PlaceholderColor(look.Placeholder).SelectionColor(look.Selection).
		Background(look.Background).Border(tokens.BorderWidth, fade(e, env, "border", look.Border))
	return focusRing(e, look.RingWidth > 0, look.Ring)
}

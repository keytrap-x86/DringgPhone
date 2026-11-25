package kit

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// KeySize is the box of a dial key (docs/ui-spec.md 3.1, 8.2).
type KeySize uint8

const (
	KeyCompact KeySize = iota // 72x56: the compact layout at 360 wide
	KeyRoomy                  // 88x60: the compact layout from 480 wide
	KeyWide                   // 96x64: the wide layout (>= 1000)
)

// KeySizeFor picks the key size for a window width: compact below 480,
// roomy below the wide breakpoint, wide from it (docs/ui-spec.md 3.1).
func KeySizeFor(windowWidth float32) KeySize {
	switch {
	case windowWidth >= tokens.BreakpointWide:
		return KeyWide
	case windowWidth >= 480:
		return KeyRoomy
	}
	return KeyCompact
}

// Dimensions returns the width and height of a key of this size.
func (s KeySize) Dimensions() (w, h float32) {
	switch s {
	case KeyRoomy:
		return tokens.KeyRoomyWidth, tokens.KeyRoomyHeight
	case KeyWide:
		return tokens.KeyWideWidth, tokens.KeyWideHeight
	}
	return tokens.KeyCompactWidth, tokens.KeyCompactHeight
}

// gap is the gap between keys of this size.
func (s KeySize) gap() float32 {
	if s == KeyWide {
		return tokens.KeyGapWide
	}
	return tokens.KeyGap
}

// KeyDef describes one key of a Keypad. The keypad takes the key table as
// data so the application can pass the core's own table (value, label, letters).
type KeyDef struct {
	// Value is what the keypad reports when the key is pressed ("1", "*", "#").
	Value string
	// Digit is the big glyph (usually Value). Letters is the small text under
	// it ("ABC", "+" under 0, empty under 1, * and #).
	Digit, Letters string
	// AccessLabel names the key for screen readers ("2, A B C", from the core).
	// Empty derives it from Digit and Letters.
	AccessLabel string
}

// accessName is the accessible name of a key.
func (k KeyDef) accessName() string {
	if k.AccessLabel != "" {
		return k.AccessLabel
	}
	return keyAccessName(k.Digit, k.Letters)
}

func keyAccessName(digit, letters string) string {
	if letters == "" {
		return digit
	}
	return digit + ", " + strings.Join(strings.Split(letters, ""), " ")
}

// StandardKeys is the telephone key table, 1 to 9, *, 0 (with +) and #. It is
// a convenience for tests and previews; the application passes the core's table.
func StandardKeys() []KeyDef {
	return []KeyDef{
		{Value: "1", Digit: "1"}, {Value: "2", Digit: "2", Letters: "ABC"}, {Value: "3", Digit: "3", Letters: "DEF"},
		{Value: "4", Digit: "4", Letters: "GHI"}, {Value: "5", Digit: "5", Letters: "JKL"}, {Value: "6", Digit: "6", Letters: "MNO"},
		{Value: "7", Digit: "7", Letters: "PQRS"}, {Value: "8", Digit: "8", Letters: "TUV"}, {Value: "9", Digit: "9", Letters: "WXYZ"},
		{Value: "*", Digit: "*"}, {Value: "0", Digit: "0", Letters: "+"}, {Value: "#", Digit: "#"},
	}
}

// KeyFlash is the flash state of a Keypad: which key shows the pressed look
// and until when. The application owns one (a typed digit flashes the key as
// a click does, docs/ui-spec.md 4.1) and calls Trigger with c.Now() when a
// digit arrives; a new trigger replaces the older one, so a fast typist is
// never held back by an earlier flash. The zero value is idle.
type KeyFlash struct {
	key   string
	until time.Time
}

// Trigger flashes the key with this value for tokens.MotionFlash from now.
func (f *KeyFlash) Trigger(now time.Time, key string) {
	f.key, f.until = key, now.Add(tokens.MotionFlash)
}

// active reports whether key flashes at now, and for how long still.
func (f *KeyFlash) active(now time.Time, key string) (bool, time.Duration) {
	if f == nil || f.key != key || !now.Before(f.until) {
		return false, 0
	}
	return true, f.until.Sub(now)
}

// DialKeyProps describes one DialKey.
type DialKeyProps struct {
	// Digit is the big glyph, Letters the small text under it.
	Digit, Letters string
	// AccessLabel names the key; empty derives "2, A B C" from Digit and Letters.
	AccessLabel string
	Size        KeySize
	// Flash shows the pressed look from outside (a typed digit); a click
	// flashes the key by itself for tokens.MotionFlash.
	Flash    bool
	Disabled bool
	Key      any
}

// DialKeyLookOf is the colors of a dial key in one state.
type DialKeyLookOf struct {
	Background, Foreground, Letters, Border ui.Color
	Ring                                    ui.Color
}

// DialKeyLook returns what a key draws. Flashing (a click, a typed digit) and
// pressing share one look: a fill of the accent at 14 % with an accent border
// and accent digit, which shows in both themes and is not colour alone (the
// border is drawn too).
func DialKeyLook(env theme.Env, s State, flashing bool) DialKeyLookOf {
	p := env.P
	l := DialKeyLookOf{Background: p.Surface, Foreground: p.Text, Letters: p.TextMuted, Border: p.Border, Ring: ringColor(env)}
	switch {
	case flashing || s.Pressed:
		l.Background, l.Foreground, l.Letters, l.Border = p.Accent.Alpha(0.14), p.Accent, p.TextSecondary, p.Accent
	case s.Hovered && !s.Disabled:
		l.Background, l.Border = p.SurfaceMuted, p.BorderStrong
	}
	return l
}

// DialKey draws one key of the dial pad; read Clicked() on the result. It
// presses to a scale of 0.985 unless the system asks for less motion. A click
// or Flash shows the pressed look for tokens.MotionFlash (180 ms): under reduced
// motion the look is still shown for the whole time, only the fade between
// colours goes (it is feedback, not decoration). Enter and Space press the
// focused key; focus shows the 3 DIP ring from the keyboard only.
func DialKey(c *ui.Context, p DialKeyProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.ButtonBase(cc)
	st := stateOf(e, p.Disabled)
	until := ui.Local(e, "flash-until", func() time.Time { return time.Time{} })
	now := c.Now()
	if !p.Disabled && e.Clicked() {
		*until = now.Add(tokens.MotionFlash)
	}
	flashing := p.Flash
	if now.Before(*until) {
		flashing = true
		c.After(until.Sub(now))
	}
	look := DialKeyLook(env, st, flashing && !p.Disabled)
	w, h := p.Size.Dimensions()
	name := p.AccessLabel
	if name == "" {
		name = keyAccessName(p.Digit, p.Letters)
	}
	e = e.Label(name).Width(w).Height(h).Shrink(0).Radius(tokens.Radius).Column().AlignItems(ui.Center).Justify(ui.Center).
		FocusRing(false).Disabled(p.Disabled).
		Background(fade(e, env, "bg", look.Background)).TextColor(fade(e, env, "fg", look.Foreground)).
		Border(tokens.BorderWidth, fade(e, env, "border", look.Border))
	if !p.Disabled {
		e = e.Cursor(ui.CursorPointer)
	}
	e = focusRing(e, st.Focus, look.Ring)
	if s := pressScale(e, env, st.Pressed); s != 1 {
		e = e.Scale(s, s)
	}
	return e.Children(func() {
		Text(c, p.Digit, tokens.KeyDigit).SingleLine().Shrink(0)
		if p.Letters != "" {
			Text(c, p.Letters, tokens.KeyLetters).SingleLine().Shrink(0).TextColor(look.Letters)
		}
	})
}

// KeypadProps describes a Keypad.
type KeypadProps struct {
	// Keys is the key table, three per row, usually the 12 of the core
	// (StandardKeys for a preview).
	Keys []KeyDef
	Size KeySize
	// Flash, when set, makes the key it names show the pressed look (typed digits).
	Flash *KeyFlash
	// Disabled disables every key.
	Disabled bool
	// AccessLabel names the group ("Keypad"), required.
	AccessLabel string
	Key         any
}

// KeypadResult is what a Keypad reports for one frame.
type KeypadResult struct {
	// Value is the Value of the key pressed in this frame; Pressed is false
	// when none was.
	Value   string
	Pressed bool
	// Rect is the pad's rectangle.
	Rect ui.Rect
}

// Keypad lays out the keys three per row and reports a press. The caller
// decides what a key does (tones or digits): the keypad only reports its Value.
func Keypad(c *ui.Context, p KeypadProps) KeypadResult {
	var res KeypadResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	now := c.Now()
	gap := p.Size.gap()
	grid := ui.Column(cc).AlignSelf(ui.Start).Shrink(0).Gap(gap).Role(ui.RoleGroup).Label(p.AccessLabel)
	res.Rect = grid.Bounds()
	grid.Children(func() {
		for start := 0; start < len(p.Keys); start += 3 {
			end := min(start+3, len(p.Keys))
			ui.Row(c.Key(start)).Gap(gap).Shrink(0).Children(func() {
				for _, k := range p.Keys[start:end] {
					on, left := p.Flash.active(now, k.Value)
					if on {
						c.After(left)
					}
					key := DialKey(c, DialKeyProps{Key: "key-" + k.Value, Digit: k.Digit, Letters: k.Letters, AccessLabel: k.accessName(),
						Size: p.Size, Flash: on, Disabled: p.Disabled})
					if key.Clicked() {
						res.Value, res.Pressed = k.Value, true
					}
				}
			})
		}
	})
	return res
}

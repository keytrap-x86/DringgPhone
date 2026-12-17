package kit

import (
	"math"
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
	KeyShort                  // 80x44: compact height for short zoomed screens (e.g. 1366x768 @ 150%)
)

// KeySizeFor picks the key size for a window width: compact below
// tokens.KeyRoomyMinWidth (480), roomy below the wide breakpoint, wide from it
// (docs/ui-spec.md 3.1).
func KeySizeFor(windowWidth float32) KeySize {
	switch {
	case windowWidth >= tokens.BreakpointWide:
		return KeyWide
	case windowWidth >= tokens.KeyRoomyMinWidth:
		return KeyRoomy
	}
	return KeyCompact
}

// KeySizeForRoom picks the largest key size up to KeySizeFor(windowWidth) whose
// three columns and gaps fit within availWidth (when availWidth > 0).
func KeySizeForRoom(windowWidth, availWidth float32) KeySize {
	sz := KeySizeFor(windowWidth)
	if availWidth <= 0 {
		return sz
	}
	fits := func(s KeySize) bool {
		w, _ := s.Dimensions()
		return 3*w+2*s.gap() <= availWidth
	}
	if sz == KeyWide && !fits(KeyWide) {
		sz = KeyRoomy
	}
	if sz == KeyRoomy && !fits(KeyRoomy) {
		sz = KeyCompact
	}
	return sz
}

// KeySizeForSpace picks the largest key size up to KeySizeForRoom(windowWidth,
// availWidth) whose 4-row grid fits within availHeight (when availHeight > 0).
func KeySizeForSpace(windowWidth, availWidth, availHeight float32) KeySize {
	sz := KeySizeForRoom(windowWidth, availWidth)
	if availHeight <= 0 {
		return sz
	}
	order := []KeySize{KeyWide, KeyRoomy, KeyCompact, KeyShort}
	start := 0
	for i, s := range order {
		if s == sz {
			start = i
			break
		}
	}
	for _, cand := range order[start:] {
		if cand.GridHeight() <= availHeight+1 {
			return cand
		}
	}
	return KeyShort
}

// Dimensions returns the width and height of a key of this size.
func (s KeySize) Dimensions() (w, h float32) {
	switch s {
	case KeyShort:
		return tokens.KeyShortWidth, tokens.KeyShortHeight
	case KeyRoomy:
		return tokens.KeyRoomyWidth, tokens.KeyRoomyHeight
	case KeyWide:
		return tokens.KeyWideWidth, tokens.KeyWideHeight
	}
	return tokens.KeyCompactWidth, tokens.KeyCompactHeight
}

// GridHeight returns the nominal height of a 4-row keypad of this size.
func (s KeySize) GridHeight() float32 {
	return s.GridHeightFor(false)
}

// GridHeightFor returns the nominal height of a 4-row keypad, tightened for compact mode.
func (s KeySize) GridHeightFor(compact bool) float32 {
	_, h := s.Dimensions()
	return 4*h + 3*s.gapFor(compact)
}

// gap is the gap between keys of this size.
func (s KeySize) gap() float32 {
	return s.gapFor(false)
}

func (s KeySize) gapFor(compact bool) float32 {
	if compact {
		switch s {
		case KeyShort:
			return tokens.CompactKeyGapShort
		case KeyWide:
			return tokens.CompactKeyGapWide
		}
		return tokens.CompactKeyGap
	}
	switch s {
	case KeyShort:
		return tokens.KeyGapShort
	case KeyWide:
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
	// LongValue is what holding the key with the pointer for tokens.KeyLongPress
	// reports instead of Value ("+" on 0, the standard phone gesture); empty
	// means the key has no long press. A press that reaches it reports LongValue
	// once, at the moment the time is up (KeypadResult.LongPress is true), and the
	// release that follows reports nothing; a shorter press reports Value as
	// usual. Keyboard users type the character in the field directly.
	LongValue string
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
		{Value: "*", Digit: "*"}, {Value: "0", Digit: "0", Letters: "+", LongValue: "+"}, {Value: "#", Digit: "#"},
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
	// SkipTab takes the key out of the Tab order while it stays focusable by
	// click, by Focus and by assistive technology: a Keypad gives it to all
	// keys but the current one (one tab stop, arrows inside).
	SkipTab bool
	// FocusMark draws the keyboard focus mark while the key holds the focus even
	// when MyGo does not report focus-visible: a Keypad sets it after an arrow
	// key moved the focus with Focus(), which leaves the mode of the last pointer
	// press (no ring) in place.
	FocusMark bool
	Key       any
}

// DialKeyLookOf is the colors of a dial key in one state.
type DialKeyLookOf struct {
	Background, Foreground, Letters, Border ui.Color
	Ring                                    ui.Color
}

// DialKeyLook returns what a key draws. Flashing (a click, a typed digit) and
// pressing share one look: a fill of the accent at tokens.KeyFlashAlpha (18 %
// in light, 30 % in dark, where the white accent over near-black needs more to
// leave the hover fill behind) with an accent border and accent digit, which
// shows in both themes and is not colour alone (the border is drawn too).
func DialKeyLook(env theme.Env, s State, flashing bool) DialKeyLookOf {
	p := env.P
	restBG := p.Surface
	if env.Dark {
		restBG = p.SurfaceRaised
	}
	l := DialKeyLookOf{Background: restBG, Foreground: p.Text, Letters: p.TextMuted, Border: p.Border, Ring: ringColor(env)}
	switch {
	case flashing || s.Pressed:
		l.Background, l.Foreground, l.Letters, l.Border = p.Accent.Alpha(tokens.KeyFlashAlpha(env.Dark)), p.Accent, p.TextSecondary, p.Accent
	case s.Hovered && !s.Disabled:
		l.Background, l.Border = p.SurfaceMuted, p.BorderStrong
	}
	if s.Focus && !s.Disabled {
		// focus-visible:border-ring. The 3 DIP ring is the accent at 50 %, 2.7:1 on a
		// light surface; the accent border beside it is 9:1 and carries the focus.
		l.Border = p.Accent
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
	if p.FocusMark && !p.Disabled && e.Focused() {
		st.Focus = true
	}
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
	if sc := textScale(c); sc > 1 {
		need := float32(math.Ceil(float64((tokens.KeyDigit.Size*tokens.KeyDigit.LineHeight+tokens.KeyLetters.Size*tokens.KeyLetters.LineHeight)*sc + 6)))
		if need > h {
			h = need
		}
	}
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
	if p.SkipTab {
		e = e.TabStop(false)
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
	// LongPress: Value is the LongValue of a key that was held for
	// tokens.KeyLongPress (reported while the key is still down).
	LongPress bool
	// Rect is the pad's rectangle.
	Rect ui.Rect
}

// keypadLong is the long-press state of a keypad: the key held with the pointer, since when, and whether its long value was
// already reported (the release then reports nothing).
type keypadLong struct {
	idx   int
	since time.Time
	fired bool
}

// keypadNav is the roving state of a keypad: the key that holds the tab stop
// and the key a keyboard move asks to focus in the next frame (-1 for none).
type keypadNav struct {
	cur, want int
	// kbd: the focus was last moved by an arrow key, not by a pointer press: the focused
	// key shows the keyboard mark although MyGo's focus-visible says the last press was a pointer's.
	kbd bool
}

// keypadMove is the index reached from cur by a navigation key in a grid of n
// keys, three to a row. Arrows stop at the edges (a grid does not wrap, so
// Down on the last row stays), Home and End go to the first and last key of
// the row, Ctrl+Home and Ctrl+End to the first and last of the pad. A move
// into the empty cells of a short last row lands on the last key.
func keypadMove(cur, n int, key ui.Key, ctrl bool) int {
	const cols = 3
	if n == 0 {
		return 0
	}
	row, col := cur/cols, cur%cols
	next := cur
	switch key {
	case ui.KeyLeft:
		if col > 0 {
			next = cur - 1
		}
	case ui.KeyRight:
		if col < cols-1 {
			next = cur + 1
		}
	case ui.KeyUp:
		if row > 0 {
			next = cur - cols
		}
	case ui.KeyDown:
		if cur+cols < n {
			next = cur + cols
		} else if row < (n-1)/cols {
			next = n - 1 // a short last row: the nearest key under
		}
	case ui.KeyHome:
		next = row * cols
		if ctrl {
			next = 0
		}
	case ui.KeyEnd:
		next = row*cols + cols - 1
		if ctrl {
			next = n - 1
		}
	}
	return max(0, min(next, n-1))
}

// Keypad lays out the keys three per row and reports a press. The caller
// decides what a key does (tones or digits): the keypad only reports its Value.
//
// The pad is ONE tab stop, as a grid is (roving focus): Tab enters it at the
// key that last had the focus (the first at the start) and leaves it on the
// next Tab; Left, Right, Up and Down move among the keys without wrapping,
// Home and End go to the ends of the row and Ctrl+Home and Ctrl+End to the
// ends of the pad; Enter and Space press the focused key, as on any button.
// Typed digits are not handled here: the dial field takes them (and flashes the
// key with Flash). MyGo's FocusGroup is documented (v0.10.0, Element.FocusGroup)
// as moving among the children in their order, one way per arrow and round from
// the last to the first, with no grid mode: Down could not jump a row of three,
// nor stop at the edge, so the roving index is kept here. An arrow move uses
// Focus(), which does not set focus-visible after a pointer press, so the pad
// asks its keys for the focus mark itself (DialKeyProps.FocusMark).
func Keypad(c *ui.Context, p KeypadProps) KeypadResult {
	var res KeypadResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	now := c.Now()
	gap := p.Size.gapFor(theme.Of(cc).Compact)
	grid := ui.Column(cc).AlignSelf(ui.Start).Shrink(0).Gap(gap).Role(ui.RoleGroup).Label(p.AccessLabel)
	nav := ui.Local(grid, "nav", func() keypadNav { return keypadNav{want: -1} })
	long := ui.Local(grid, "long", func() keypadLong { return keypadLong{idx: -1} })
	n := len(p.Keys)
	if nav.cur >= n {
		nav.cur = max(0, n-1)
	}
	if !p.Disabled {
		for _, k := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd} {
			grid = grid.OnShortcut(0, k, func() { nav.want, nav.kbd = keypadMove(nav.cur, n, k, false), true })
		}
		grid = grid.OnShortcut(ui.Ctrl, ui.KeyHome, func() { nav.want, nav.kbd = keypadMove(nav.cur, n, ui.KeyHome, true), true }).
			OnShortcut(ui.Ctrl, ui.KeyEnd, func() { nav.want, nav.kbd = keypadMove(nav.cur, n, ui.KeyEnd, true), true })
	}
	res.Rect = grid.Bounds()
	grid.Children(func() {
		for start := 0; start < n; start += 3 {
			end := min(start+3, n)
			ui.Row(c.Key(start)).Gap(gap).Shrink(0).Children(func() {
				for i := start; i < end; i++ {
					k := p.Keys[i]
					on, left := p.Flash.active(now, k.Value)
					if on {
						c.After(left)
					}
					digit := k.Digit
					if long.idx == i && long.fired {
						digit = k.LongValue // the long press is armed: the key shows what it will give (instantly: no motion)
					}
					key := DialKey(c, DialKeyProps{Key: "key-" + k.Value, Digit: digit, Letters: k.Letters, AccessLabel: k.accessName(),
						Size: p.Size, Flash: on, Disabled: p.Disabled, SkipTab: i != nav.cur, FocusMark: nav.kbd})
					suppress := false
					if k.LongValue != "" && !p.Disabled {
						switch {
						case key.Pressed():
							if long.idx != i {
								*long = keypadLong{idx: i, since: now}
							}
							if !long.fired {
								if left := tokens.KeyLongPress - now.Sub(long.since); left > 0 {
									c.After(left)
								} else {
									long.fired = true
									res.Value, res.Pressed, res.LongPress = k.LongValue, true, true
									nav.cur = i
									c.Announce(k.LongValue)
								}
							}
						case long.idx == i:
							// released (or the pointer left): a fired long press owns this release, a short one is a click
							suppress = long.fired
							*long = keypadLong{idx: -1}
						}
					}
					if key.Pressed() {
						nav.kbd = false // a pointer press: back to MyGo's own focus-visible
					}
					if nav.want == i {
						key.Focus()
						nav.cur, nav.want = i, -1
					} else if key.Focused() {
						nav.cur = i
					}
					if key.Clicked() && !suppress {
						res.Value, res.Pressed = k.Value, true
						nav.cur = i
					}
				}
			})
		}
	})
	return res
}

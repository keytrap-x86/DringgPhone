package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
)

func TestDialFieldTabIsNotAKeyboardTrap(t *testing.T) {
	_, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "al")
	key(tt, ui.KeyTab) // fills the first suggestion (602): the text changes
	h2, tt2 := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions(), CallLabel: "Appeler"}, kittest.Options{})
	typeText(tt2, "al")
	key(tt2, ui.KeyTab)
	if h2.value != "602" || !h2.res.Focused {
		t.Fatalf("first Tab: value %q focused=%v", h2.value, h2.res.Focused)
	}
	// The field now holds the fill: the second Tab must leave the field.
	key(tt2, ui.KeyTab)
	if h2.res.Focused {
		t.Errorf("a second Tab did not leave the field (focus %v)", focusedNames(tt2))
	}
	_ = tt
}

func TestDialFieldTabWithNoListMovesOn(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{}, kittest.Options{})
	typeText(tt, "602")
	key(tt, ui.KeyTab)
	if h.res.Focused {
		t.Error("Tab with no suggestions kept the focus in the field")
	}
}

func TestDialFieldEnterAfterTypingAheadSubmitsTheTypedText(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions(), CallLabel: "Appeler"}, kittest.Options{})
	typeText(tt, "ali")
	key(tt, ui.KeyDown) // highlight Alice Martin (602)
	key(tt, ui.KeyDown)
	if h.hl < 1 {
		t.Fatalf("no highlight: %d", h.hl)
	}
	before := len(h.accept)
	// A character and an Enter arrive before the next frame: the list is the old one.
	tt.Type("x")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if len(h.accept) != before {
		t.Errorf("Enter after typing ahead accepted a suggestion of the old list: %v", h.accept)
	}
	if h.events["submit"] != 1 || h.value != "alix" {
		t.Errorf("Enter after typing ahead: submit=%d value=%q, want the typed text submitted", h.events["submit"], h.value)
	}
}

func TestDialFieldPasteCaretIsAfterTheSanitisedInsertion(t *testing.T) {
	// A sanitiser that strips non-digits: in the middle of the paste and at its end.
	keepDigits := func(old, new string) string {
		var b strings.Builder
		for _, r := range new {
			if r >= '0' && r <= '9' || r == '+' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	for _, c := range []struct {
		name, start, paste, want string
	}{
		{"strips in the middle", "1234", "5-6-7", "1234567"},
		{"strips at the end", "1234", "56  ", "123456"},
		{"strips everything", "1234", "abc", "1234"},
	} {
		h, tt := newDialHarness(t, DialFieldProps{Sanitise: keepDigits}, kittest.Options{})
		typeText(tt, c.start)
		tt.SetClipboard(c.paste)
		tt.Command("paste")
		tt.Frame()
		tt.Frame()
		if h.value != c.want {
			t.Fatalf("%s: value %q, want %q", c.name, h.value, c.want)
		}
		// Typing right after the paste goes after it, not before or in the middle.
		typeText(tt, "9")
		if h.value != c.want+"9" {
			t.Errorf("%s: typing after the paste gave %q, want %q: the caret was not after the insertion", c.name, h.value, c.want+"9")
		}
	}
	if got := caretAfterInsertion("12", "1ab2", "12"); got != 1 {
		t.Errorf("caretAfterInsertion in the middle: %d, want 1", got)
	}
	if got := caretAfterInsertion("12", "12ab", "12"); got != 2 {
		t.Errorf("caretAfterInsertion at the end: %d, want 2", got)
	}
}

func TestDialFieldBackspaceDeletesBeforeTheCaretAndWholeGraphemes(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"ZWJ family", "ab👨‍👩‍👧‍👦", "ab"},
		{"skin tone", "ab👍🏽", "ab"},
		{"flag", "ab🇫🇷", "ab"},
		{"combining accent", "abé", "ab"},
		{"two flags", "🇫🇷🇩🇪", "🇫🇷"},
		{"plain", "602", "60"},
	} {
		h, tt := newDialHarness(t, DialFieldProps{}, kittest.Options{})
		typeText(tt, c.text)
		bs, ok := tt.Access("Effacer le dernier caractère")
		if !ok {
			t.Fatalf("%s: no backspace button", c.name)
		}
		clickRect(tt, bs.Bounds)
		if h.value != c.want {
			t.Errorf("%s: backspace left %q, want %q", c.name, h.value, c.want)
		}
	}
	// Before the caret: with the caret in the middle, the character before it goes.
	h, tt := newDialHarness(t, DialFieldProps{}, kittest.Options{})
	typeText(tt, "12345")
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	tt.Frame()
	bs, _ := tt.Access("Effacer le dernier caractère")
	clickRect(tt, bs.Bounds)
	if h.value != "1245" {
		t.Errorf("backspace with the caret after 3: %q, want 1245", h.value)
	}
	typeText(tt, "x")
	if h.value != "12x45" {
		t.Errorf("typing after the backspace: %q, want 12x45 (the caret stays where the deletion was)", h.value)
	}
}

func TestPrevGrapheme(t *testing.T) {
	for _, c := range []struct {
		s    string
		want int
	}{
		{"abc", 2}, {"a👍🏽", 1}, {"a👨‍👩‍👧", 1}, {"aé", 1}, {"a🇫🇷", 1}, {"🇫🇷🇩", 2}, {"", 0}, {"a", 0},
	} {
		r := []rune(c.s)
		if got := prevGrapheme(r, len(r)); got != c.want {
			t.Errorf("prevGrapheme(%q) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestDialFieldUnmountRemovesTheOverlayRect(t *testing.T) {
	rects := &OverlayRects{}
	show := true
	value := "ali"
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).AlignItems(ui.Stretch).Children(func() {
			if show {
				DialField(c, DialFieldProps{Key: "d", Value: &value, Rects: rects, Suggestions: testSuggestions(), AutoFocus: true, ListLabel: "S", AccessLabel: "N"})
			}
		})
	}, kittest.Options{W: 400, H: 600})
	tt.Frame()
	tt.Frame()
	if len(rects.m) == 0 {
		t.Fatal("the popup rectangle was never recorded")
	}
	show = false
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if len(rects.m) != 0 {
		t.Errorf("the rectangle of a field that is no longer built stays: %v", rects.m)
	}
}

func TestDialFieldWithoutSuggestionsHasNoPopupFlags(t *testing.T) {
	v := "71x"
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(16).AlignItems(ui.Stretch).Children(func() {
			DialField(c, DialFieldProps{Key: "d", Value: &v, AccessLabel: "Numéro, adresse SIP ou nom", AutoFocus: true})
		})
	}, kittest.Options{W: 400, H: 300})
	tt.Frame()
	a, ok := tt.Access("Numéro, adresse SIP ou nom")
	if !ok {
		t.Fatal("no field")
	}
	if a.HasPopup != ui.PopupNone || a.Role == ui.RoleComboBox {
		t.Errorf("a field with no list announces a popup or a combobox: popup=%v role=%v", a.HasPopup, a.Role)
	}
	_, tt2 := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	a2, _ := tt2.Access("Numéro, adresse SIP ou nom")
	if a2.HasPopup == ui.PopupNone {
		t.Error("a field with suggestions does not announce its popup")
	}
}

// The keypad flow: the user types, a keypad key makes the application append a digit
// while the field has no focus, then Backspace removes that digit (not one in the middle).
func TestDialFieldBackspaceAfterTheApplicationAppendsADigit(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{}, kittest.Options{})
	typeText(tt, "12")
	tt.Key(0, ui.KeyLeft) // the caret is between 1 and 2
	tt.Frame()
	// The keypad: focus leaves the field (a button takes it), the application appends.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	h.value += "3"
	tt.Frame()
	tt.Frame()
	bs, ok := tt.Access("Effacer le dernier caractère")
	if !ok {
		t.Fatal("no backspace button")
	}
	clickRect(tt, bs.Bounds)
	if h.value != "12" {
		t.Errorf("Backspace after the keypad appended a digit left %q, want 12", h.value)
	}
}

// A paste in the middle of the text whose sanitiser strips characters: the caret is
// right after the sanitised insertion, not at the end and not where the pasted text ended.
func TestDialFieldPasteInTheMiddleKeepsTheCaretAfterTheInsertion(t *testing.T) {
	keepDigits := func(old, new string) string {
		var b strings.Builder
		for _, r := range new {
			if r >= '0' && r <= '9' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	for _, c := range []struct{ paste, want, typed string }{
		{"5-6", "125634", "1256934"},  // stripped in the middle of the paste
		{"56--", "125634", "1256934"}, // stripped at its end
		{"--56", "125634", "1256934"}, // stripped at its start
	} {
		h, tt := newDialHarness(t, DialFieldProps{Sanitise: keepDigits}, kittest.Options{})
		typeText(tt, "1234")
		tt.Key(0, ui.KeyLeft)
		tt.Key(0, ui.KeyLeft)
		tt.Frame()
		tt.SetClipboard(c.paste)
		tt.Command("paste")
		tt.Frame()
		tt.Frame()
		if h.value != c.want {
			t.Fatalf("paste %q: value %q, want %q", c.paste, h.value, c.want)
		}
		typeText(tt, "9")
		if h.value != c.typed {
			t.Errorf("paste %q: typing after it gave %q, want %q (the caret was not right after the insertion)", c.paste, h.value, c.typed)
		}
	}
}

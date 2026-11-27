package dial_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/ui/uitest"
)

// "*", "#" and "+" have no Key: with the focus on a button they come as text events, which the window's root observes and routes
// like a typed digit. A digit is not typed twice (digits keep their per-key shortcuts).
func TestTypeToDialSymbols(t *testing.T) {
	h := registered(t, uitest.Options{W: 1040, H: 800})
	h.Click("5") // the focus is on a pad key, not on text
	if got := field(h); got != "5" {
		t.Fatalf("pad key: %q", got)
	}
	h.TT.Type("*")
	h.Step()
	h.Settle()
	if got := field(h); got != "5*" {
		t.Fatalf("typed *: field %q", got)
	}
	// the field has the focus now: the symbol goes into it once (the observer steps aside for text controls)
	h.Type("#")
	if got := field(h); got != "5*#" {
		t.Fatalf("typed # into the field: %q", got)
	}
	h.Key(0, ui.KeyTab) // the suggestions close, the keypad is back
	h.Click("2")
	h.TT.Type("+")
	h.Step()
	h.Settle()
	if got := field(h); got != "5*#2+" {
		t.Fatalf("typed +: field %q", got)
	}
	// a digit keeps the one route
	h.Key(0, ui.KeyTab)
	h.Click("3")
	h.Key(0, ui.Key7)
	if got := field(h); got != "5*#2+37" {
		t.Fatalf("digit: field %q", got)
	}
}

// Holding the 0 key gives "+" (and not "0"); a tap gives "0"; the result is the same in French, where the key's name differs.
func TestLongPressZeroTypesPlus(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		h := registered(t, uitest.Options{Lang: lang, W: 1040, H: 800})
		var zero ui.Rect
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleButton && len(a.Name) > 0 && a.Name[0] == '0' {
				zero = a.Bounds
			}
		}
		if zero.W == 0 {
			t.Fatalf("%s: no 0 key in %v", lang, h.TT.Texts())
		}
		x, y := zero.X+zero.W/2, zero.Y+zero.H/2
		h.TT.Press(x, y)
		h.Step()
		h.Elapse(700)
		h.TT.Release(x, y)
		h.Step()
		h.Settle()
		if got := field(h); got != "+" {
			t.Fatalf("%s: a held 0 gave %q", lang, got)
		}
		h.TT.Press(x, y)
		h.Step()
		h.Elapse(100)
		h.TT.Release(x, y)
		h.Step()
		h.Settle()
		if got := field(h); got != "+0" {
			t.Fatalf("%s: a tapped 0 gave %q", lang, got)
		}
	}
}

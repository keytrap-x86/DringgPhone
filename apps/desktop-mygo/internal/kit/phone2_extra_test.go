package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// A highlight left on a row by the arrows must not survive a change of the
// text: Enter after more typing is the typed text, never whatever suggestion
// now sits at the old index. The caller owns the highlight here.
func TestDialFieldTextChangeResetsACallerOwnedHighlight(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "al")
	key(tt, ui.KeyDown)
	key(tt, ui.KeyDown)
	if h.hl != 2 {
		t.Fatalf("highlight %d after two downs", h.hl)
	}
	typeText(tt, "i")
	if h.hl != -1 {
		t.Errorf("highlight %d after typing: the caller's copy kept the old index", h.hl)
	}
	key(tt, ui.KeyEnter)
	if h.events["submit"] != 1 || len(h.accept) != 0 {
		t.Errorf("enter after typing: submit=%d accept=%v, want the typed text submitted", h.events["submit"], h.accept)
	}
}

// The same with the highlight kept inside (Highlight nil).
func TestDialFieldWithoutACallerHighlight(t *testing.T) {
	var res DialFieldResult
	value := ""
	var accepts []int
	submits := 0
	tt := stretchView(t, kittest.Options{W: 400, H: 600}, func(c *ui.Context, env theme.Env) {
		res = DialField(c, DialFieldProps{Value: &value, Placeholder: "Numéro", AccessLabel: "Numéro, adresse SIP ou nom", Suggestions: testSuggestions(),
			CallLabel: "Appeler", ListLabel: "Suggestions", BackspaceLabel: "Effacer"})
		if res.Accept >= 0 {
			accepts = append(accepts, res.Accept)
		}
		if res.Submit {
			submits++
		}
	})
	clickRect(tt, res.FieldRect)
	typeText(tt, "al")
	key(tt, ui.KeyDown)
	key(tt, ui.KeyDown)
	if res.Highlight != 2 {
		t.Errorf("internal highlight %d, want 2", res.Highlight)
	}
	key(tt, ui.KeyEnter)
	if len(accepts) != 1 || accepts[0] != 1 {
		t.Errorf("accept %v, want the second suggestion (index 1)", accepts)
	}
	typeText(tt, "i")
	if res.Highlight != -1 {
		t.Errorf("highlight %d after typing", res.Highlight)
	}
	key(tt, ui.KeyEnter)
	if submits != 1 || len(accepts) != 1 {
		t.Errorf("enter after typing: submits=%d accepts=%v", submits, accepts)
	}
}

func TestDialFieldPopupRectIsRemovedWhenClosedAndKeyed(t *testing.T) {
	var rects OverlayRects
	value, other := "ali", "bob"
	var res, res2 DialFieldResult
	tt := stretchView(t, kittest.Options{W: 400, H: 700}, func(c *ui.Context, env theme.Env) {
		res = DialField(c, DialFieldProps{Key: "a", Value: &value, AccessLabel: "A", Suggestions: testSuggestions(), CallLabel: "Appeler", Rects: &rects})
		res2 = DialField(c, DialFieldProps{Key: "b", Value: &other, AccessLabel: "B", Suggestions: testSuggestions(), CallLabel: "Appeler", Rects: &rects})
	})
	clickRect(tt, res.FieldRect)
	tt.Frame()
	if _, ok := rects.Get("dialfield:a"); !ok {
		t.Fatalf("no rect for the open popup of field a: %v", rects.Rects())
	}
	if _, ok := rects.Get("dialfield:b"); ok {
		t.Error("field b has a rect while closed")
	}
	key(tt, ui.KeyEscape)
	if _, ok := rects.Get("dialfield:a"); ok {
		t.Error("the popup rect stays after the suggestions closed")
	}
	clickRect(tt, res2.FieldRect)
	tt.Frame()
	if _, ok := rects.Get("dialfield:b"); !ok {
		t.Error("no rect for field b")
	}
	if _, ok := rects.Get("dialfield:a"); ok {
		t.Error("field a's rect came back")
	}
}

// The blur sink is no tab stop: Tab from the field reaches the next real control.
func TestSearchFieldSinkIsNotATabStop(t *testing.T) {
	var res SearchFieldResult
	value := ""
	tt := stretchView(t, kittest.Options{W: 400, H: 200}, func(c *ui.Context, env theme.Env) {
		res = SearchField(c, SearchFieldProps{Value: &value, AccessLabel: "Rechercher", ClearLabel: "Effacer"})
		ui.Button(c, "Suivant")
	})
	clickRect(tt, res.Rect)
	if !res.Focused {
		t.Fatal("not focused")
	}
	kittest.Tab(tt)
	if !tt.Focused("Suivant") {
		t.Errorf("Tab from the field did not reach the next control: %v", focusedNames(tt))
	}
	// After Escape on the empty field, the focus has left it and one Tab reaches the next control too.
	clickRect(tt, res.Rect)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if res.Focused || !res.Blurred && tt.Focused("Rechercher") {
		t.Fatalf("escape did not leave the field")
	}
	kittest.Tab(tt)
	if !tt.Focused("Suivant") {
		t.Errorf("Tab after the blur: %v", focusedNames(tt))
	}
}

func TestTransferResultsScrollPastFourRows(t *testing.T) {
	p := blindPanel()
	h, tt := newTransferHarness(t, p, kittest.Options{W: 480, H: 900})
	_ = h
	_ = tt
	// Eight results: the list is capped at four rows.
	var results ui.Rect
	tt2 := stretchView(t, kittest.Options{W: 480, H: 900}, func(c *ui.Context, env theme.Env) {
		pp := blindPanel()
		pp.ResultsLabel = "Contacts"
		pp.Results = func() {
			for i := 0; i < tokens.TransferMaxResult; i++ {
				TransferResultRow(c, TransferResultProps{Key: i, Name: "Contact " + string(rune('A'+i)), Detail: "70" + string(rune('0'+i))})
			}
		}
		TransferPanel(c, pp)
	})
	for _, a := range tt2.AccessAll() {
		if a.Name == "Contacts" {
			results = a.Bounds
		}
	}
	if results.H == 0 || results.H > tokens.TransferResultsMH+0.5 {
		t.Errorf("results list %v high, want at most %v", results.H, tokens.TransferResultsMH)
	}
}

// The card arrives while the user types or has another control focused: the
// keys they press are not an answer.
func TestIncomingCardArrivingMidSessionNeverAnswersAStrayKey(t *testing.T) {
	for _, withInput := range []bool{true, false} {
		show := false
		text := ""
		others, answered, declined := 0, 0, 0
		var inputRect ui.Rect
		tt := stretchView(t, kittest.Options{W: 560, H: 500}, func(c *ui.Context, env theme.Env) {
			var in ui.Element
			if withInput {
				in = Input(c, InputProps{Key: "in", Value: &text, AccessLabel: "Note"})
				inputRect = in.Bounds()
			} else if ui.Button(c, "Autre").Clicked() {
				others++
			}
			if show {
				r := IncomingCallCard(c, IncomingCallProps{Variant: IncomingBanner, Label: "Appel entrant", Name: "Bob Durand", AnswerLabel: "Répondre", DeclineLabel: "Refuser",
					AnswerAccess: "Répondre à Bob Durand", DeclineAccess: "Refuser Bob Durand"})
				if r.Answer {
					answered++
				}
				if r.Decline {
					declined++
				}
			}
		})
		if withInput {
			clickRect(tt, inputRect)
			tt.Type("ab")
			tt.Frame()
		} else {
			kittest.Tab(tt)
			if !tt.Focused("Autre") {
				t.Fatal("the other button is not focused")
			}
		}
		show = true
		tt.Frame()
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Key(0, ui.KeySpace)
		tt.Frame()
		tt.Frame()
		if answered != 0 || declined != 0 {
			t.Errorf("withInput=%v: a stray key answered=%d declined=%d", withInput, answered, declined)
		}
		if withInput {
			if !tt.Focused("Note") {
				t.Errorf("the card took the focus from the input: %v", focusedNames(tt))
			}
			if text == "" || text[:2] != "ab" {
				t.Errorf("the input lost its text: %q", text)
			}
		} else {
			if !tt.Focused("Autre") || others == 0 {
				t.Errorf("the card took the focus from the user's own control: focused=%v clicks=%d", focusedNames(tt), others)
			}
		}
	}
}

func TestCallRowKeyboard(t *testing.T) {
	h, tt := newRowHarness(t, frRow(), kittest.Options{W: 560, H: 300})
	rowName := "Anne-Sophie de la Fontaine-Beauregard, En attente"
	kittest.Tab(tt)
	if !tt.Focused(rowName) {
		t.Fatalf("first Tab: %v", focusedNames(tt))
	}
	// The focus outline shows as pixels, inside the row's box (offset -2), in the accent.
	a, _ := tt.Access(rowName)
	found := false
	for x := a.Bounds.X + 2; x < a.Bounds.X+a.Bounds.W/2 && !found; x++ {
		for _, y := range []float32{a.Bounds.Y + 1, a.Bounds.Y + 2, a.Bounds.Y + 3} {
			if kittest.Near(kittest.Pixel(tt, x, y), tokens.Light.Accent, 12) {
				found = true
			}
		}
	}
	if !found {
		t.Error("no focus outline on the focused row")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["select"] != 1 {
		t.Errorf("Enter on the row: %v", h.seen)
	}
	for _, name := range []string{"Basculer vers Anne-Sophie", "Raccrocher Anne-Sophie", "Plus d'actions"} {
		kittest.Tab(tt)
		if !tt.Focused(name) {
			t.Fatalf("Tab did not reach %q: %v", name, focusedNames(tt))
		}
	}
	// Enter on the first action: it, not the row.
	tt.Key(0, ui.KeyTab)
}

func TestCallBarKeyboard(t *testing.T) {
	h, tt := newCallBarHarness(t, frBar(), kittest.Options{W: 480, H: 200})
	barName := "Appel en cours avec Anne-Sophie de la Fontaine-Beauregard"
	kittest.Tab(tt)
	if !tt.Focused(barName) {
		t.Fatalf("first Tab: %v", focusedNames(tt))
	}
	a, _ := tt.Access(barName)
	found := false
	for x := a.Bounds.X + 2; x < a.Bounds.X+a.Bounds.W/2 && !found; x++ {
		for _, y := range []float32{a.Bounds.Y + 1, a.Bounds.Y + 2, a.Bounds.Y + 3} {
			if kittest.Near(kittest.Pixel(tt, x, y), tokens.Light.Accent, 12) {
				found = true
			}
		}
	}
	if !found {
		t.Error("no focus outline on the focused bar")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["open"] != 1 {
		t.Errorf("Enter on the bar: %v", h.seen)
	}
	kittest.Tab(tt)
	if !tt.Focused("Couper le micro") {
		t.Fatalf("Tab 2: %v", focusedNames(tt))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	kittest.Tab(tt)
	if !tt.Focused("Raccrocher") {
		t.Fatalf("Tab 3: %v", focusedNames(tt))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if h.seen["mute"] != 1 || h.seen["hangup"] != 1 || h.seen["open"] != 1 {
		t.Errorf("keyboard actions: %v", h.seen)
	}
}

// A click on a row that was reached with the keyboard is a click: it must not
// call back (Activate is double click or Enter only).
func TestHistoryRowPointerClickAfterTabDoesNotActivate(t *testing.T) {
	h, tt := newHistHarness(t, missedRow(), kittest.Options{W: 400, H: 200})
	kittest.Tab(tt) // the keyboard focus is on the row, focus-visible
	row, _ := tt.Access("Appel manqué, Anne-Sophie de la Fontaine-Beauregard, 09:12")
	tt.ClickAt(row.Bounds.X+40, row.Bounds.Y+row.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.seen["select"] != 1 {
		t.Errorf("select %v", h.seen)
	}
	if h.seen["activate"] != 0 {
		t.Errorf("a pointer click on a keyboard-focused row placed a call: %v", h.seen)
	}
}

func TestDialFieldPlaceholderIsHandDrawnAndFitsAt320(t *testing.T) {
	var res DialFieldResult
	value := ""
	tt := stretchView(t, kittest.Options{W: 320, H: 200}, func(c *ui.Context, env theme.Env) {
		res = DialField(c, DialFieldProps{Value: &value, Placeholder: "Numéro, adresse SIP ou nom", AccessLabel: "Numéro, adresse SIP ou nom", BackspaceLabel: "Effacer"})
	})
	// The hint is drawn: ink in the field before the end padding, none in the room kept for the button.
	f := res.FieldRect
	inner := ui.Rect{X: f.X + tokens.DialFieldPadX, Y: f.Y + 4, W: f.W - 2*tokens.DialFieldPadX - tokens.DialFieldButton, H: f.H - 8}
	fill := kittest.Pixel(tt, f.X+f.W-2, f.Y+f.H/2)
	if n := ink(tt, inner, fill); n < 100 {
		t.Errorf("no placeholder drawn (%d ink pixels)", n)
	}
	reserved := ui.Rect{X: inner.X + inner.W + 2, Y: inner.Y, W: tokens.DialFieldButton - 6, H: inner.H}
	if n := ink(tt, reserved, fill); n != 0 {
		t.Errorf("the placeholder runs into the room kept for the backspace button (%d ink pixels)", n)
	}
	// Its glyphs are the 16 DIP hint, not the 24 to 28 DIP text: the ink is under 22 DIPs high.
	top, bottom := -1, -1
	for y := int(inner.Y); y < int(inner.Y+inner.H); y++ {
		row := ink(tt, ui.Rect{X: inner.X, Y: float32(y), W: inner.W, H: 1}, fill)
		if row > 0 {
			if top < 0 {
				top = y
			}
			bottom = y
		}
	}
	if bottom-top > 22 {
		t.Errorf("placeholder ink spans %d DIPs: that is the field's own large text", bottom-top)
	}
	in, _ := tt.Access("Numéro, adresse SIP ou nom")
	if in.Role != ui.RoleTextField || in.Placeholder != "Numéro, adresse SIP ou nom" {
		t.Errorf("assistive technology still gets the placeholder: %+v", in)
	}
	// Typing replaces it.
	clickRect(tt, res.FieldRect)
	tt.Type("6")
	tt.Frame()
	tt.Frame()
	if n := ink(tt, ui.Rect{X: inner.X + 40, Y: inner.Y, W: inner.W - 40, H: inner.H}, fill); n != 0 {
		t.Errorf("the hand-drawn placeholder stays under typed text (%d ink pixels away from the digit)", n)
	}
}

// In the two-line layouts the floating actions never cover the name, the time or
// the state text, at 320 (actions on their own line), 360 and 480.
func TestCallRowActionsNeverCoverTheTexts(t *testing.T) {
	for _, w := range []int{320, 360, 400, 480, 760} {
		p := frRow()
		p.Status.Text = "Appel entrant"
		h, tt := newRowHarness(t, p, kittest.Options{W: w, H: 400})
		var actions []ui.Rect
		for _, n := range []string{"Basculer vers Anne-Sophie", "Raccrocher Anne-Sophie", "Plus d'actions"} {
			a, ok := tt.Access(n)
			if !ok {
				t.Fatalf("w=%d: no %q", w, n)
			}
			actions = append(actions, a.Bounds)
			if a.Bounds.X+a.Bounds.W > h.res.Rect.X+h.res.Rect.W || a.Bounds.Y+a.Bounds.H > h.res.Rect.Y+h.res.Rect.H {
				t.Errorf("w=%d: %q %+v outside the row %+v", w, n, a.Bounds, h.res.Rect)
			}
		}
		for _, text := range []string{"Appel entrant", "05:40"} {
			r, ok := tt.Find(text)
			if !ok {
				t.Fatalf("w=%d: %q not drawn", w, text)
			}
			for i, a := range actions {
				if overlaps(r, a) {
					t.Errorf("w=%d: action %d %+v covers %q %+v", w, i, a, text, r)
				}
			}
		}
	}
}

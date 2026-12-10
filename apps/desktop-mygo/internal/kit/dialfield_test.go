package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// dialHarness shows a DialField above a marker box and keeps every event seen.
type dialHarness struct {
	props  DialFieldProps
	value  string
	hl     int
	res    DialFieldResult
	below  ui.Rect // a box under the field, to see the layout move
	events map[string]int
	accept []int
}

func (h *dialHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(16).Justify(ui.Start).AlignItems(ui.Stretch).Gap(8).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		p := h.props
		p.Value = &h.value
		p.Highlight = &h.hl
		h.res = DialField(c, p)
		r := h.res
		for name, on := range map[string]bool{"changed": r.Changed, "submit": r.Submit, "filled": r.Filled, "cleared": r.Cleared, "closed": r.Closed, "backspace": r.Backspace} {
			if on {
				h.events[name]++
			}
		}
		if r.Accept >= 0 {
			h.accept = append(h.accept, r.Accept)
		}
		h.below = ui.Box(c.Key("below")).Height(20).Bounds()
	})
}

func testSuggestions() []Suggestion {
	return []Suggestion{
		{Group: "Contacts", Name: "Alice Martin", Address: "602", Status: StatusAvailable},
		{Group: "Contacts", Name: "Alice B.", Address: "sip:ab@x.org"},
		{Group: "Récents", Name: "Alina Roy", Address: "+33 1 23 45 67 89", Hint: "09:12"},
	}
}

func newDialHarness(t *testing.T, p DialFieldProps, o kittest.Options) (*dialHarness, *ui.Tester) {
	if p.Placeholder == "" {
		p.Placeholder = "Numéro, adresse SIP ou nom"
	}
	if p.AccessLabel == "" {
		p.AccessLabel = "Numéro, adresse SIP ou nom"
	}
	if p.BackspaceLabel == "" {
		p.BackspaceLabel = "Effacer le dernier caractère"
	}
	if p.CallLabel == "" {
		p.CallLabel = "Appeler"
	}
	p.CallHint, p.ListLabel = "Entrée", "Suggestions"
	h := &dialHarness{props: p, hl: -1, events: map[string]int{}}
	if o.W == 0 {
		o.W = 400
	}
	if o.H == 0 {
		o.H = 600
	}
	tt := kittest.New(t, h.view, o)
	r := h.res.FieldRect
	tt.ClickAt(r.X+r.W/3, r.Y+r.H/2) // focus
	tt.Frame()
	return h, tt
}

// typeText types s and builds the frames that show its effects.
func typeText(tt *ui.Tester, s string) {
	tt.Type(s)
	tt.Frame()
	tt.Frame()
}

func key(tt *ui.Tester, k ui.Key) {
	tt.Key(0, k)
	tt.Frame()
	tt.Frame()
}

func TestDialInputStyle(t *testing.T) {
	if s := DialInputStyle(true, false); !s.Mono || !s.Tabular || s.Size != 28 {
		t.Errorf("number style %+v", s)
	}
	if s := DialInputStyle(false, false); s.Mono || s.Size != 24 {
		t.Errorf("name style %+v", s)
	}
	if s := DialInputStyle(true, true); !s.Mono || s.Size != 24 {
		t.Errorf("compact number %+v", s)
	}
	if s := DialInputStyle(false, true); s.Mono || s.Size != 20 {
		t.Errorf("compact name %+v", s)
	}
}

func TestDefaultNumberLike(t *testing.T) {
	for in, want := range map[string]bool{"": true, "602": true, "+33 1 23-45.67 (89)": true, "*#21#": true, "ali": false, "sip:a@x": false, "60a": false} {
		if got := DefaultNumberLike(in); got != want {
			t.Errorf("DefaultNumberLike(%q) = %v", in, got)
		}
	}
}

func TestDialFieldKeepsFocusWhileTypingThroughEveryTransition(t *testing.T) {
	for _, inline := range []bool{false, true} {
		h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions(), Inline: inline}, kittest.Options{})
		if !h.res.Focused {
			t.Fatalf("inline=%v: the click did not focus the field", inline)
		}
		typeText(tt, "602") // number-like: mono, call row only? suggestions show
		typeText(tt, "a")   // not number-like: sans
		typeText(tt, "lice")
		if !h.res.Focused {
			t.Errorf("inline=%v: focus lost while typing across the number/name switch", inline)
		}
		if h.value != "602alice" {
			t.Errorf("inline=%v: value %q", inline, h.value)
		}
		if !h.res.Open {
			t.Errorf("inline=%v: suggestions not open", inline)
		}
		key(tt, ui.KeyDown)
		if !h.res.Focused {
			t.Errorf("inline=%v: focus left the field while navigating", inline)
		}
	}
}

func TestDialFieldKeyboardNavigation(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	if !h.res.Open || h.res.Highlight != -1 {
		t.Fatalf("after typing: open=%v highlight=%d", h.res.Open, h.res.Highlight)
	}
	// Rows: 0 call, 1..3 suggestions. -1 shows the call row as the default.
	for i, want := range []int{1, 2, 3, 0, 1} {
		key(tt, ui.KeyDown)
		if h.hl != want {
			t.Errorf("down #%d: highlight %d, want %d", i, h.hl, want)
		}
	}
	key(tt, ui.KeyUp)
	if h.hl != 0 {
		t.Errorf("up: %d", h.hl)
	}
	key(tt, ui.KeyUp) // wraps to the last
	if h.hl != 3 {
		t.Errorf("up wrap: %d", h.hl)
	}
	// Enter on a suggestion accepts it (index 2 of Suggestions) and does not submit.
	key(tt, ui.KeyEnter)
	if len(h.accept) != 1 || h.accept[0] != 2 || h.events["submit"] != 0 {
		t.Errorf("enter on highlight: accept=%v submit=%d", h.accept, h.events["submit"])
	}
	if h.value != "ali" {
		t.Errorf("accept changed the text: %q", h.value)
	}
}

func TestDialFieldEnterWithoutHighlightSubmitsTypedText(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	key(tt, ui.KeyEnter)
	if h.events["submit"] != 1 || len(h.accept) != 0 {
		t.Errorf("submit=%d accept=%v", h.events["submit"], h.accept)
	}
	// On the call row itself too.
	key(tt, ui.KeyDown) // row 1
	key(tt, ui.KeyUp)   // row 0 (the call row)
	key(tt, ui.KeyEnter)
	if h.events["submit"] != 2 {
		t.Errorf("enter on the call row: submit=%d", h.events["submit"])
	}
	// With the suggestions closed Enter still submits the typed text.
	key(tt, ui.KeyEscape)
	key(tt, ui.KeyEnter)
	if h.events["submit"] != 3 {
		t.Errorf("enter with closed list: submit=%d", h.events["submit"])
	}
}

func TestDialFieldTabFillsWithoutCalling(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	key(tt, ui.KeyDown) // row 1: Alice Martin, 602
	key(tt, ui.KeyDown) // row 2: Alice B.
	key(tt, ui.KeyTab)
	if h.value != "sip:ab@x.org" || h.events["filled"] != 1 {
		t.Errorf("tab fill: value %q filled=%d", h.value, h.events["filled"])
	}
	if h.events["submit"] != 0 || len(h.accept) != 0 {
		t.Errorf("tab must not call: submit=%d accept=%v", h.events["submit"], h.accept)
	}
	if !h.res.Focused {
		t.Error("tab moved the focus out of the field")
	}
}

func TestDialFieldTabWithDefaultHighlightFillsFirstSuggestion(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "al")
	key(tt, ui.KeyTab)
	if h.value != "602" {
		t.Errorf("tab with the default highlight filled %q, want the first suggestion", h.value)
	}
}

func TestDialFieldEscapeClosesThenClears(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	key(tt, ui.KeyEscape)
	if h.res.Open || h.value != "ali" || h.events["closed"] != 1 {
		t.Errorf("first escape: open=%v value=%q closed=%d", h.res.Open, h.value, h.events["closed"])
	}
	key(tt, ui.KeyEscape)
	if h.value != "" || h.events["cleared"] != 1 {
		t.Errorf("second escape: value=%q cleared=%d", h.value, h.events["cleared"])
	}
	// Typing again reopens the list.
	typeText(tt, "a")
	if !h.res.Open {
		t.Error("typing after escape did not reopen the suggestions")
	}
	// Down reopens a closed list.
	key(tt, ui.KeyEscape)
	key(tt, ui.KeyDown)
	if !h.res.Open {
		t.Error("down did not reopen the closed list")
	}
}

// Parity rows: UI-066.
func TestDialFieldSanitisesEveryChange(t *testing.T) {
	var calls []string
	keepDigits := func(old, new string) string {
		calls = append(calls, old+">"+new)
		var b strings.Builder
		for _, r := range new {
			if r >= '0' && r <= '9' || r == '+' {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	h, tt := newDialHarness(t, DialFieldProps{Sanitise: keepDigits, CallLabel: "Appeler"}, kittest.Options{})
	typeText(tt, "6")
	typeText(tt, "0")
	typeText(tt, "x")
	typeText(tt, "2")
	if h.value != "602" {
		t.Errorf("value %q, want the sanitised 602 (calls %v)", h.value, calls)
	}
	// A paste goes through the same callback.
	tt.SetClipboard(" 06 12 34-56")
	tt.Command("paste")
	tt.Frame()
	tt.Frame()
	if strings.ContainsAny(h.value, " -") || !strings.HasSuffix(h.value, "061234"+"56") {
		t.Errorf("paste not sanitised: %q", h.value)
	}
	if len(calls) < 5 {
		t.Errorf("sanitiser called %d times", len(calls))
	}
}

func TestDialFieldMouseAndKeyboardHighlightStayInSync(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	rows := optionRects(tt)
	if len(rows) != 4 {
		t.Fatalf("options: %d", len(rows))
	}
	// The pointer moves onto row 2: highlight 2.
	tt.Move(rows[2].X+rows[2].W/2, rows[2].Y+rows[2].H/2)
	tt.Frame()
	tt.Frame()
	if h.hl != 2 {
		t.Fatalf("hover highlight %d", h.hl)
	}
	// The pointer rests; the arrows are in charge: the highlight follows the keys.
	key(tt, ui.KeyDown)
	if h.hl != 3 {
		t.Errorf("down after hover: %d (a resting pointer must not take the highlight back)", h.hl)
	}
	key(tt, ui.KeyDown)
	key(tt, ui.KeyDown)
	if h.hl != 1 {
		t.Errorf("two more downs: %d", h.hl)
	}
	// Leaving and re-entering the same row highlights it again.
	tt.Move(5, 580)
	tt.Frame()
	tt.Move(rows[3].X+rows[3].W/2, rows[3].Y+rows[3].H/2)
	tt.Frame()
	tt.Frame()
	if h.hl != 3 {
		t.Errorf("re-entering a row: %d", h.hl)
	}
	if !h.res.Focused {
		t.Error("hovering took the focus")
	}
}

// optionRects returns the rectangles of the options of the listbox, in order.
func optionRects(tt *ui.Tester) []ui.Rect {
	var out []ui.Rect
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleOption {
			out = append(out, a.Bounds)
		}
	}
	return out
}

func TestDialFieldClickChoosesWithoutTakingTheFocus(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	rows := optionRects(tt)
	tt.ClickAt(rows[2].X+rows[2].W/2, rows[2].Y+rows[2].H/2)
	tt.Frame()
	tt.Frame()
	if len(h.accept) != 1 || h.accept[0] != 1 {
		t.Errorf("click accept=%v, want [1]", h.accept)
	}
	if !h.res.Focused {
		t.Error("clicking a suggestion took the focus from the field")
	}
	rows = optionRects(tt)
	tt.ClickAt(rows[0].X+rows[0].W/2, rows[0].Y+rows[0].H/2)
	tt.Frame()
	tt.Frame()
	if h.events["submit"] != 1 {
		t.Errorf("click on the call row: submit=%d", h.events["submit"])
	}
}

func TestDialFieldAccessibility(t *testing.T) {
	_, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	typeText(tt, "ali")
	in, ok := tt.Access("Numéro, adresse SIP ou nom")
	if !ok || !in.Expanded || in.HasPopup != ui.PopupListBox {
		t.Errorf("input: ok=%v %+v", ok, in)
	}
	if _, ok := tt.AccessByRole(ui.RoleListBox, "Suggestions"); !ok {
		t.Error("no listbox named Suggestions")
	}
	opts := 0
	checked := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleOption {
			opts++
			if a.Selected || a.Checked {
				checked++
			}
		}
	}
	if opts != 4 || checked != 1 {
		t.Errorf("options %d, selected %d (the call row is the default highlight)", opts, checked)
	}
	if _, ok := tt.Access("Alice Martin, 602"); !ok {
		t.Error("option name not 'name, address'")
	}
	key(tt, ui.KeyDown)
	key(tt, ui.KeyDown)
	found := ""
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleOption && (a.Selected || a.Checked) {
			found = a.Name
		}
	}
	if !strings.HasPrefix(found, "Alice B.") {
		t.Errorf("selected option %q, want Alice B.", found)
	}
}

func TestDialFieldMaxRows(t *testing.T) {
	many := make([]Suggestion, 12)
	for i := range many {
		many[i] = Suggestion{Name: "Contact " + string(rune('A'+i)), Address: "60" + string(rune('0'+i%10))}
	}
	cases := []struct{ max, want int }{{0, 6}, {3, 3}, {8, 8}, {20, 8}}
	for _, c := range cases {
		_, tt := newDialHarness(t, DialFieldProps{Suggestions: many, MaxRows: c.max}, kittest.Options{H: 900})
		typeText(tt, "c")
		if got := len(optionRects(tt)); got != c.want {
			t.Errorf("MaxRows %d: %d options, want %d (the Call row counts)", c.max, got, c.want)
		}
	}
}

func TestDialFieldPopupFloatsInlineMovesTheFlow(t *testing.T) {
	hp, ttp := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{})
	closedBelow := hp.below
	typeText(ttp, "ali")
	if hp.below.Y != closedBelow.Y {
		t.Errorf("popup moved the content below: %v -> %v", closedBelow.Y, hp.below.Y)
	}
	if hp.res.ListRect.Y < hp.res.FieldRect.Y+hp.res.FieldRect.H {
		t.Errorf("popup %+v not under the field %+v", hp.res.ListRect, hp.res.FieldRect)
	}
	hi, tti := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions(), Inline: true}, kittest.Options{})
	closedBelow = hi.below
	typeText(tti, "ali")
	if hi.below.Y <= closedBelow.Y {
		t.Errorf("inline list did not push the content below: %v -> %v", closedBelow.Y, hi.below.Y)
	}
	if hi.res.ListRect.W != hi.res.FieldRect.W {
		t.Errorf("inline list width %v, field %v", hi.res.ListRect.W, hi.res.FieldRect.W)
	}
}

// Parity rows: UI-068.
func TestDialFieldBackspaceAndDisabled(t *testing.T) {
	h, tt := newDialHarness(t, DialFieldProps{}, kittest.Options{})
	if _, ok := tt.Access("Effacer le dernier caractère"); ok {
		t.Error("the backspace button shows on an empty field")
	}
	typeText(tt, "602")
	bs, ok := tt.Access("Effacer le dernier caractère")
	if !ok {
		t.Fatal("no backspace button")
	}
	tt.ClickAt(bs.Bounds.X+bs.Bounds.W/2, bs.Bounds.Y+bs.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.value != "60" || h.events["backspace"] != 1 {
		t.Errorf("backspace: %q events=%d", h.value, h.events["backspace"])
	}
	if !h.res.Focused {
		t.Error("the backspace button kept the focus")
	}
	h2, tt2 := newDialHarness(t, DialFieldProps{Disabled: true, Suggestions: testSuggestions()}, kittest.Options{})
	h2.value = "ali"
	tt2.Frame()
	if h2.res.Open {
		t.Error("a disabled field opened suggestions")
	}
}

func TestDialFieldAccentColoursAreFromTheTheme(t *testing.T) {
	// The highlighted row shows the accent bar and the hover fill, in both themes.
	for _, dark := range []bool{false, true} {
		h, tt := newDialHarness(t, DialFieldProps{Suggestions: testSuggestions()}, kittest.Options{Dark: dark})
		typeText(tt, "ali")
		kittest.Settle(tt)
		row := optionRects(tt)[0]
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		if got := kittest.Pixel(tt, row.X+tokens.NavSelectedBarWidth/2+0.5, row.Y+row.H/2); !kittest.Near(got, pal.Accent, 6) {
			t.Errorf("dark=%v: highlight bar %+v, want accent %+v", dark, got, pal.Accent)
		}
		if got := kittest.Pixel(tt, row.X+row.W-4, row.Y+row.H/2); !kittest.Near(got, pal.Hover, 6) {
			t.Errorf("dark=%v: highlight fill %+v, want hover %+v", dark, got, pal.Hover)
		}
		_ = h
	}
}

func TestDialFieldSuggestionStatusLabelVisibleAndAccessible(t *testing.T) {
	sugs := []Suggestion{
		{Group: "Contacts", Name: "Alice Martin", Address: "602", Status: StatusRinging, StatusLabel: "Ringing"},
		{Group: "Contacts", Name: "Bob Durand", Address: "sip:bob.durand.very.long.address@sip.entreprise-exemple.example.org", Status: StatusAway, StatusLabel: "Away"},
	}
	_, tt := newDialHarness(t, DialFieldProps{Suggestions: sugs, Width: 280}, kittest.Options{W: 320, H: 600})
	typeText(tt, "a")
	if !tt.HasText("Ringing") {
		t.Errorf("visible StatusLabel 'Ringing' missing from %q", tt.Texts())
	}
	if !tt.HasText("Away") {
		t.Errorf("visible StatusLabel 'Away' missing from %q", tt.Texts())
	}
	if a, ok := tt.AccessByRole(ui.RoleOption, "Alice Martin, 602, Ringing"); !ok {
		t.Errorf("option accessible label missing StatusLabel: %+v", a)
	}
	if a, ok := tt.AccessByRole(ui.RoleOption, "Bob Durand, sip:bob.durand.very.long.address@sip.entreprise-exemple.example.org, Away"); !ok {
		t.Errorf("narrow option accessible label missing StatusLabel: %+v", a)
	}
	// On a narrow row, the status label stays intact (not clipped to zero width) while the long address truncates.
	away, ok := tt.Access("Away")
	if !ok || away.Bounds.W < 20 {
		t.Errorf("narrow row clipped StatusLabel 'Away': ok=%v bounds=%+v", ok, away.Bounds)
	}
}

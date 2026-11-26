package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type selectHarness struct {
	props   SelectProps
	value   string
	changed int
	bounds  ui.Rect
}

var testOptions = []SelectOption{
	{Value: "auto", Label: "Automatique"},
	{Value: "h264", Label: "H.264"},
	{Value: "av1", Label: "AV1", Disabled: true},
	{Value: "vp9", Label: "VP9"},
}

func (h *selectHarness) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	ui.Column(c).Fill().Padding(24).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
		p := h.props
		p.Value = &h.value
		e := Select(c, p)
		h.bounds = e.Bounds()
		if e.Changed() {
			h.changed++
		}
	})
}

func newSelectHarness(t *testing.T, p SelectProps, value string, o kittest.Options) (*selectHarness, *ui.Tester) {
	h := &selectHarness{props: p, value: value}
	if h.props.Options == nil {
		h.props.Options = testOptions
	}
	if o.W == 0 {
		o.W = 300
	}
	if o.H == 0 {
		o.H = 300
	}
	return h, kittest.New(t, h.view, o)
}

func TestSelectTriggerLookTable(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	check := func(name string, got, want ui.Color) {
		t.Helper()
		if got != want {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	l := SelectTriggerLook(light, State{}, false)
	check("light bg", l.Background, ui.Hex("#ffffff"))
	check("light border", l.Border, ui.Hex("#a6a09b"))
	check("light fg", l.Foreground, ui.Hex("#0c0a09"))
	check("dark bg", SelectTriggerLook(dark, State{}, false).Background, ui.Hex("#121212"))
	check("hover", SelectTriggerLook(light, State{Hovered: true}, false).Background, ui.Hex("#f5f5f4"))
	check("dark hover", SelectTriggerLook(dark, State{Hovered: true}, false).Background, ui.Hex("#2a2a2a"))
	check("disabled never hovers", SelectTriggerLook(light, State{Hovered: true, Disabled: true}, false).Background, ui.Hex("#ffffff"))
	check("invalid border", SelectTriggerLook(light, State{}, true).Border, ui.Hex("#b22c40"))
	check("invalid border dark", SelectTriggerLook(dark, State{}, true).Border, ui.Hex("#ffa1ad"))
	if !SelectTriggerLook(light, State{Focus: true}, false).Outline || l.Outline {
		t.Error("outline only while the keyboard focus is on it")
	}
	if SelectTriggerLook(light, State{Focus: true, Disabled: true}, false).Outline {
		t.Error("disabled shows no outline")
	}
}

func TestSelectSizes(t *testing.T) {
	cases := []struct {
		name string
		p    SelectProps
		h    float32
	}{
		// min-height 36 / 32, but 8 + 20 + 8 of padding and line plus the
		// 1 DIP borders make the real box 38 / 34 (CSS border-box).
		{"default", SelectProps{AccessLabel: "Codec"}, 38},
		{"small", SelectProps{AccessLabel: "Codec", Small: true}, 34},
		{"address", SelectProps{AccessLabel: "Codec", Height: 34}, 34},
		{"tall", SelectProps{AccessLabel: "Codec", Height: 40}, 40},
	}
	for _, c := range cases {
		h, _ := newSelectHarness(t, c.p, "auto", kittest.Options{})
		if h.bounds.H != c.h {
			t.Errorf("%s: height %v, want %v", c.name, h.bounds.H, c.h)
		}
	}
	h, _ := newSelectHarness(t, SelectProps{AccessLabel: "Niveau", Small: true, MaxWidth: 150}, "auto", kittest.Options{})
	if h.bounds.W != 150 {
		t.Errorf("max width: %v, want 150", h.bounds.W)
	}
	h, _ = newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{})
	if h.bounds.W < 250 {
		t.Errorf("a select fills its parent: %v", h.bounds.W)
	}
}

func TestSelectShowsChoiceAndPlaceholder(t *testing.T) {
	_, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "h264", kittest.Options{})
	a, ok := tt.Access("Codec")
	if !ok || a.Role != ui.RolePopUpButton || a.Value != "H.264" {
		t.Errorf("access %+v ok=%v", a, ok)
	}
	_, tt = newSelectHarness(t, SelectProps{AccessLabel: "Codec", Placeholder: "Choisir"}, "", kittest.Options{})
	if !tt.HasText("Choisir") {
		t.Error("placeholder not shown")
	}
}

func TestSelectKeyboardOpenNavigateChoose(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown) // opens
	tt.Frame()
	if !tt.HasText("VP9") {
		t.Fatal("the list did not open")
	}
	tt.Key(0, ui.KeyDown) // h264
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if h.value != "h264" || h.changed == 0 {
		t.Errorf("value %q changed %d, want h264", h.value, h.changed)
	}
	if tt.HasText("VP9") {
		t.Error("the list stayed open after Enter")
	}
	// Escape closes without choosing.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("VP9") || h.value != "h264" {
		t.Errorf("escape: open=%v value=%q", tt.HasText("VP9"), h.value)
	}
}

func TestSelectDisabledOptionIsSkipped(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "h264", kittest.Options{})
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyDown) // AV1 is disabled: the highlight goes to VP9
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if h.value != "vp9" {
		t.Errorf("value %q, want vp9 (the disabled AV1 is skipped)", h.value)
	}
	// A click on the disabled option chooses nothing.
	h.value = "auto"
	tt.Click("Codec")
	tt.Frame()
	if err := tt.Click("AV1"); err == nil && h.value == "av1" {
		t.Error("a disabled option was chosen")
	}
}

func TestSelectClickOpensAndChooses(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{})
	tt.Click("Codec")
	tt.Frame()
	if !tt.HasText("VP9") {
		t.Fatal("click did not open the list")
	}
	if err := tt.Click("VP9"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if h.value != "vp9" || h.changed == 0 {
		t.Errorf("value %q", h.value)
	}
}

func TestSelectDisabledRejectsInput(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Disabled: true}, "auto", kittest.Options{})
	tt.Click("Codec")
	kittest.Tab(tt)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tt.HasText("VP9") || h.value != "auto" || h.changed != 0 {
		t.Error("a disabled select reacted")
	}
	if a, _ := tt.Access("Codec"); !a.Disabled {
		t.Errorf("access %+v", a)
	}
	// Half opacity: the chevron and text ink is half as dark.
	x, y := h.bounds.X+h.bounds.W/2, h.bounds.Y
	want := tokens.Light.BorderStrong.Alpha(0.5).Over(tokens.Light.Surface)
	if got := kittest.Pixel(tt, x, y); !kittest.Near(got, want, 10) {
		t.Errorf("disabled border %+v, want about %+v", got, want)
	}
}

func TestSelectPixelsHoverFocusInvalid(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := &tokens.Light
		if dark {
			p = &tokens.Dark
		}
		h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{Dark: dark})
		x, y := h.bounds.X+4, h.bounds.Y+h.bounds.H/2
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, p.Surface, 2) {
			t.Errorf("dark=%v rest %+v want %+v", dark, got, p.Surface)
		}
		if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, p.BorderStrong, 10) {
			t.Errorf("dark=%v border %+v want %+v", dark, got, p.BorderStrong)
		}
		kittest.Hover(tt, h.bounds)
		if got := kittest.Pixel(tt, x, y); !kittest.Near(got, p.Hover, 2) {
			t.Errorf("dark=%v hover %+v want %+v", dark, got, p.Hover)
		}
		tt.Move(290, 290)
		kittest.Settle(tt)
		kittest.Tab(tt)
		// 2 DIP accent outline at offset 2: 3 DIPs out of the left edge.
		if got := kittest.Pixel(tt, h.bounds.X-3, h.bounds.Y+h.bounds.H/2); !kittest.Near(got, p.Focus, 12) {
			t.Errorf("dark=%v focus outline %+v want %+v", dark, got, p.Focus)
		}
	}
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Invalid: true}, "auto", kittest.Options{})
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W/2, h.bounds.Y); !kittest.Near(got, tokens.Light.Danger, 10) {
		t.Errorf("invalid border %+v want %+v", got, tokens.Light.Danger)
	}
}

func TestSelectPopupLook(t *testing.T) {
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "h264", kittest.Options{H: 400})
	tt.Click("Codec")
	kittest.Settle(tt)
	r, ok := tt.Find("VP9")
	if !ok {
		t.Fatal("no popup")
	}
	// The popup panel starts 4 DIPs below the trigger.
	if r.Y < h.bounds.Y+h.bounds.H+4 {
		t.Errorf("popup item at y=%v, trigger ends at %v", r.Y, h.bounds.Y+h.bounds.H)
	}
	// The chosen option is marked with an accent check at the end.
	img := tt.Image()
	acc := tokens.Light.Accent
	found := false
	listTop := int(h.bounds.Y + h.bounds.H)
	for y := listTop + 4; y < listTop+140 && !found; y++ {
		for x := int(h.bounds.X + h.bounds.W - 40); x < int(h.bounds.X+h.bounds.W); x++ {
			c := img.RGBAAt(x, y)
			// thin strokes blend with the row: look for a clearly blue pixel
			if int(c.B)-int(c.R) > int(acc.B-acc.R)/2 {
				found = true
				break
			}
		}
	}
	if !found {
		t.Error("no accent check mark beside the chosen option")
	}
	// Panel fill is the raised surface, 1 DIP border around it.
	if got := kittest.Pixel(tt, h.bounds.X+h.bounds.W-12, float32(listTop)+20); !kittest.Near(got, tokens.Light.SurfaceRaised, 40) {
		t.Errorf("panel fill %+v", got)
	}
}

func TestSelectGroupHeading(t *testing.T) {
	opts := []SelectOption{
		{Value: "a", Label: "Alpha", Group: "Premier"},
		{Value: "b", Label: "Beta", Group: "Second"},
	}
	_, tt := newSelectHarness(t, SelectProps{AccessLabel: "Liste", Options: opts}, "a", kittest.Options{})
	tt.Click("Liste")
	tt.Frame()
	if !tt.HasText("Premier") || !tt.HasText("Second") {
		t.Error("group headings missing")
	}
}

func TestSelectReducedMotionHoverImmediate(t *testing.T) {
	for _, reduce := range []bool{true, false} {
		h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec"}, "auto", kittest.Options{ReduceMotion: reduce})
		tt.Move(h.bounds.X+h.bounds.W/2, h.bounds.Y+h.bounds.H/2)
		tt.Frame()
		tt.Frame()
		got := kittest.Pixel(tt, h.bounds.X+4, h.bounds.Y+h.bounds.H/2)
		atHover := kittest.Near(got, tokens.Light.Hover, 1)
		if reduce && !atHover {
			t.Errorf("reduced motion: %+v, want hover fill at once", got)
		}
		if !reduce && atHover {
			t.Error("normal motion: hover fill jumped")
		}
	}
}

// B-40 (ui-spec 4.1): a list taller than its room shows a down scroll button
// (24 high, raised surface, 16 chevron), scrolls while the pointer rests on it,
// then shows the up button; a short list shows none. Without Scrolls the list
// has no buttons.
func TestSelectScrollButtons(t *testing.T) {
	var many []SelectOption
	for i := 0; i < 30; i++ {
		many = append(many, SelectOption{Value: string(rune('a'+i%26)) + string(rune('a'+i/26)), Label: "Option " + string(rune('A'+i%26)) + string(rune('a'+i/26))})
	}
	scrolls := &SelectScrolls{}
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Key: "codec", Options: many, Scrolls: scrolls}, "aa", kittest.Options{H: 260})
	tt.Click("Codec")
	kittest.Settle(tt)
	st := scrolls.states["codec"]
	if st == nil || st.MaxY <= 0 {
		t.Fatalf("the long list does not overflow: %+v", st)
	}
	up, down := selectScrollVisible(st)
	if up || !down {
		t.Fatalf("at the start only the down button shows: up=%v down=%v", up, down)
	}
	if SelectScrollButtonHeight != 24 {
		t.Errorf("button height %v", SelectScrollButtonHeight)
	}
	// Rest the pointer on the lower edge of the popup, where the down button is.
	tt.Move(h.bounds.X+h.bounds.W/2, 260-14)
	for i := 0; i < 20; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if st.Y <= 0 {
		t.Fatalf("hovering the down button did not scroll: Y=%v MaxY=%v", st.Y, st.MaxY)
	}
	if up, _ := selectScrollVisible(st); !up {
		t.Error("the up button must show once the list is scrolled")
	}

	short := &SelectScrolls{}
	_, tt2 := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Key: "codec", Scrolls: short}, "auto", kittest.Options{H: 400})
	tt2.Click("Codec")
	kittest.Settle(tt2)
	if u, d := selectScrollVisible(short.states["codec"]); u || d {
		t.Errorf("a short list shows no button: up=%v down=%v", u, d)
	}
	if u, d := selectScrollVisible(nil); u || d {
		t.Error("no state, no button")
	}
}

// A caller-owned Open flag opens the list, follows its closing (the choice, Escape) and lets the caller close it from outside: the
// list is gone in the next frame and a press on what was under it is the first press, not the one that dismisses the list.
func TestSelectControlledOpenCanBeClosedFromOutside(t *testing.T) {
	open := false
	h, tt := newSelectHarness(t, SelectProps{AccessLabel: "Codec", Open: &open}, "auto", kittest.Options{})
	options := func() int {
		n := 0
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleOption && a.Bounds.W > 0 {
				n++
			}
		}
		return n
	}
	kittest.Settle(tt)
	if options() != 0 {
		t.Fatal("options while closed")
	}
	if err := tt.Click("Codec"); err != nil {
		t.Fatal(err)
	}
	kittest.Settle(tt)
	if !open || options() == 0 {
		t.Fatalf("a click did not open the list: open=%v options=%d", open, options())
	}
	open = false // the caller closes it
	tt.Frame()
	kittest.Settle(tt)
	if options() != 0 {
		t.Errorf("the list is still shown after the caller closed it (%d options)", options())
	}
	// Escape closes it and clears the flag
	if err := tt.Click("Codec"); err != nil {
		t.Fatal(err)
	}
	kittest.Settle(tt)
	tt.Key(0, ui.KeyEscape)
	kittest.Settle(tt)
	if open || options() != 0 {
		t.Errorf("Escape left the list open: flag=%v options=%d", open, options())
	}
	// a choice closes it and reports the change
	if err := tt.Click("Codec"); err != nil {
		t.Fatal(err)
	}
	kittest.Settle(tt)
	if err := tt.Click("VP9"); err != nil {
		t.Fatal(err)
	}
	kittest.Settle(tt)
	if open || h.value != "vp9" || h.changed != 1 {
		t.Errorf("after a choice: open=%v value=%q changed=%d", open, h.value, h.changed)
	}
}

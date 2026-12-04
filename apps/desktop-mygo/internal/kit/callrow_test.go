package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type rowHarness struct {
	props CallRowProps
	open  bool
	res   CallRowResult
	seen  map[string]int
}

func frRow() CallRowProps {
	return CallRowProps{Name: "Anne-Sophie de la Fontaine-Beauregard", AccessLabel: "Anne-Sophie de la Fontaine-Beauregard, En attente",
		Status: CallStatus{Tone: ToneHeld, Icon: IconPause, Text: "En attente"}, Duration: "05:40", DurationLabel: "Durée 05:40",
		Primary:   RowAction{Label: "Basculer", Icon: IconArrowRightLeft, AccessLabel: "Basculer vers Anne-Sophie"},
		Secondary: RowAction{Icon: IconPhoneOff, AccessLabel: "Raccrocher Anne-Sophie", Kind: RowActionDanger}, OverflowLabel: "Plus d'actions"}
}

func newRowHarness(t testing.TB, p CallRowProps, o kittest.Options) (*rowHarness, *ui.Tester) {
	h := &rowHarness{props: p, seen: map[string]int{}}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		pp := h.props
		pp.OverflowOpen = &h.open
		pp.Overflow = func(m *MenuBuilder) {
			if m.Item(MenuItemProps{Label: "Transférer…"}) {
				h.seen["transfer"]++
			}
		}
		h.res = CallRow(c, pp)
		for n, on := range map[string]bool{"select": h.res.Select, "primary": h.res.Primary, "secondary": h.res.Secondary, "dismissnotice": h.res.DismissNotice} {
			if on {
				h.seen[n]++
			}
		}
	})
	return h, tt
}

func TestCallRowLayoutsCompactAndWide(t *testing.T) {
	hc, ttc := newRowHarness(t, frRow(), kittest.Options{W: 320, H: 300})
	if !CallRowCompact(hc.res.Rect.W) {
		t.Fatalf("a 320 window gives a %v wide row, want the two-line layout", hc.res.Rect.W)
	}
	if hc.res.Rect.H < tokens.CallRowHeightCompact-1 {
		t.Errorf("compact row %v high, want >= %v", hc.res.Rect.H, tokens.CallRowHeightCompact)
	}
	hw, _ := newRowHarness(t, frRow(), kittest.Options{W: 560, H: 300})
	if CallRowCompact(hw.res.Rect.W) || hw.res.Rect.H > tokens.CallRowHeightWide+8 {
		t.Errorf("wide row %+v", hw.res.Rect)
	}
	// The three buttons (quick actions and overflow) are 32 square or more at both widths, within the row.
	for _, tt := range []*ui.Tester{ttc} {
		row := hc.res.Rect
		for _, n := range []string{"Basculer vers Anne-Sophie", "Raccrocher Anne-Sophie", "Plus d'actions"} {
			a, ok := tt.Access(n)
			if !ok {
				t.Fatalf("no %q", n)
			}
			if a.Bounds.H < tokens.CallRowAction || a.Bounds.X+a.Bounds.W > row.X+row.W+0.5 {
				t.Errorf("%q %+v outside the row %+v", n, a.Bounds, row)
			}
		}
	}
}

func TestCallRowSelectAndActionsAreSeparate(t *testing.T) {
	h, tt := newRowHarness(t, frRow(), kittest.Options{W: 560, H: 300})
	row, _ := tt.Access("Anne-Sophie de la Fontaine-Beauregard, En attente")
	if row.Role != ui.RoleButton {
		t.Errorf("row role %v", row.Role)
	}
	// Press on the left of the row: selects.
	tt.ClickAt(row.Bounds.X+20, row.Bounds.Y+row.Bounds.H/2)
	tt.Frame()
	tt.Frame()
	if h.seen["select"] != 1 {
		t.Errorf("select %d", h.seen["select"])
	}
	a, _ := tt.Access("Basculer vers Anne-Sophie")
	clickRect(tt, a.Bounds)
	if h.seen["primary"] != 1 || h.seen["select"] != 1 {
		t.Errorf("primary: primary=%d select=%d (a quick action must not select the row)", h.seen["primary"], h.seen["select"])
	}
	b, _ := tt.Access("Raccrocher Anne-Sophie")
	clickRect(tt, b.Bounds)
	if h.seen["secondary"] != 1 || h.seen["select"] != 1 {
		t.Errorf("secondary: %v", h.seen)
	}
}

func TestCallRowOverflowMenu(t *testing.T) {
	h, tt := newRowHarness(t, frRow(), kittest.Options{W: 560, H: 400})
	m, _ := tt.Access("Plus d'actions")
	clickRect(tt, m.Bounds)
	if !h.open {
		t.Fatal("the overflow trigger did not open its menu")
	}
	if h.seen["select"] != 0 {
		t.Error("opening the menu selected the row")
	}
	if err := tt.ChooseMenuItem("Transférer…"); err == nil {
		tt.Frame()
	}
}

func TestCallRowSelectedAndTints(t *testing.T) {
	for _, dark := range []bool{false, true} {
		pal := &tokens.Light
		if dark {
			pal = &tokens.Dark
		}
		for _, c := range []struct {
			tone CallTone
			want func(*tokens.Palette) ui.Color
		}{
			{ToneHeld, func(p *tokens.Palette) ui.Color { return p.CallHeldSoft }},
			{ToneRinging, func(p *tokens.Palette) ui.Color { return p.CallRingingSoft }},
			{ToneEnded, func(p *tokens.Palette) ui.Color { return p.CallEndedSoft }},
			{ToneDanger, func(p *tokens.Palette) ui.Color { return p.DangerSoft }},
			{ToneLive, func(p *tokens.Palette) ui.Color { return p.Surface }},
		} {
			p := frRow()
			p.Status.Tone = c.tone
			h, tt := newRowHarness(t, p, kittest.Options{W: 560, H: 300, Dark: dark})
			if got := kittest.Pixel(tt, h.res.Rect.X+14, h.res.Rect.Y+h.res.Rect.H-5); !kittest.Near(got, c.want(pal), 3) {
				t.Errorf("dark=%v tone %v: fill %+v, want %+v", dark, c.tone, got, c.want(pal))
			}
		}
		p := frRow()
		p.Selected = true
		h, tt := newRowHarness(t, p, kittest.Options{W: 560, H: 300, Dark: dark})
		// Selection is the 3 DIP leading bar alone: the border keeps the tone's colour, so a
		// selected live row is never louder than a ringing one.
		if got := kittest.Pixel(tt, h.res.Rect.X+h.res.Rect.W/2, h.res.Rect.Y); !kittest.Near(got, pal.CallHeldBorder, 3) {
			t.Errorf("dark=%v selected border %+v, want the held tone border %+v", dark, got, pal.CallHeldBorder)
		}
		if got := kittest.Pixel(tt, h.res.Rect.X+1, h.res.Rect.Y+h.res.Rect.H/2); !kittest.Near(got, pal.Accent, 40) {
			t.Errorf("dark=%v selected bar %+v, want near the accent %+v", dark, got, pal.Accent)
		}
		// The selection is a border and a bar, never a fill (MyGo's Selected would paint the accent over the row).
		if got := kittest.Pixel(tt, h.res.Rect.X+14, h.res.Rect.Y+h.res.Rect.H-5); !kittest.Near(got, pal.CallHeldSoft, 3) {
			t.Errorf("dark=%v: selected row fill %+v, want the held tint %+v", dark, got, pal.CallHeldSoft)
		}
		a, _ := tt.Access("Anne-Sophie de la Fontaine-Beauregard, En attente")
		if !a.Selected && !a.Checked { // a button reports its chosen state as pressed
			t.Errorf("dark=%v: the selected row is not announced as selected", dark)
		}
	}
	// CallRowLook: hover blends, selection leaves the border alone.
	env := theme.ForPalette(false, false)
	bg, border := CallRowLook(env, ToneHeld, true, true)
	if border != tokens.Light.CallHeldBorder || bg == tokens.Light.CallHeldSoft {
		t.Errorf("look: %+v %+v", bg, border)
	}
}

func TestCallRowRingingRowCarriesAnswerAndDecline(t *testing.T) {
	p := CallRowProps{Name: "Carl Dupont", Status: CallStatus{Tone: ToneRinging, Glyph: GlyphRinging, Icon: IconPhoneIncoming, Text: "Appel entrant"},
		Primary:   RowAction{Label: "Répondre", Icon: IconPhone, AccessLabel: "Répondre à Carl Dupont", Kind: RowActionSuccess},
		Secondary: RowAction{Icon: IconPhoneOff, AccessLabel: "Refuser Carl Dupont", Kind: RowActionDanger}}
	h, tt := newRowHarness(t, p, kittest.Options{W: 560, H: 300})
	a, _ := tt.Access("Répondre à Carl Dupont")
	if got := kittest.Pixel(tt, a.Bounds.X+3, a.Bounds.Y+a.Bounds.H/2); !kittest.Near(got, tokens.Light.SuccessSolid, 3) {
		t.Errorf("answer fill %+v", got)
	}
	clickRect(tt, a.Bounds)
	if h.seen["primary"] != 1 {
		t.Error("answer not reported")
	}
	// A disabled quick action reports nothing and says why.
	p.Primary.Disabled, p.Primary.Reason = true, "Appel déjà actif"
	h2, tt2 := newRowHarness(t, p, kittest.Options{W: 560, H: 300})
	a2, _ := tt2.Access("Répondre à Carl Dupont")
	clickRect(tt2, a2.Bounds)
	if h2.seen["primary"] != 0 || !a2.Disabled {
		t.Errorf("disabled action: seen=%d disabled=%v", h2.seen["primary"], a2.Disabled)
	}
}

// A row with one button (a missed call and its Dismiss) keeps it on the state line at a narrow width: only two or more
// buttons take a line of their own.
func TestCallRowOneButtonStaysOnTheStateLine(t *testing.T) {
	one := CallRowProps{Name: "DOE John", Status: CallStatus{Tone: ToneEnded, Icon: IconPhoneMissed, Text: "Appel manqué"},
		Actions: []RowAction{{Icon: IconCircleCheck, Label: "Fermer", AccessLabel: "Fermer"}}}
	var res CallRowResult
	tt := stretchView(t, kittest.Options{W: 290, H: 300}, func(c *ui.Context, env theme.Env) { res = CallRow(c, one) })
	if res.Rect.W >= tokens.CallRowStackedWidth {
		t.Fatalf("row %v wide, want narrower than %v", res.Rect.W, tokens.CallRowStackedWidth)
	}
	if res.Rect.H > tokens.CallRowHeightCompact+2*tokens.BorderWidth+0.5 {
		t.Errorf("row with one button is %v high, want the two-line height %v", res.Rect.H, tokens.CallRowHeightCompact)
	}
	b, ok := tt.Access("Fermer")
	if !ok {
		t.Fatal("no Fermer button")
	}
	if b.Bounds.Y+b.Bounds.H > res.Rect.Y+res.Rect.H || b.Bounds.X+b.Bounds.W > res.Rect.X+res.Rect.W {
		t.Errorf("button %+v outside the row %+v", b.Bounds, res.Rect)
	}
	kittest.Snapshot(t, tt, "callrow-one-button-290")
	// Two buttons and the menu still stack at this width.
	h, _ := newRowHarness(t, frRow(), kittest.Options{W: 290, H: 300})
	if h.res.Rect.H <= tokens.CallRowHeightCompact+2*tokens.BorderWidth+0.5 {
		t.Errorf("row with three buttons is %v high, want the stacked layout", h.res.Rect.H)
	}
}

package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Components given no Width size from the pane they sit in, never from the window:
// in a 700 DIP window the detail pane is 364 wide, so the card (compact below 480),
// the bar (small below 360 would be false here) and the row choose from 364, while
// a window of that width alone would choose the wide forms for the card.
func TestComponentsSizeFromTheirPaneNotTheWindow(t *testing.T) {
	const W = 700
	var mode LayoutMode
	var card CallCardResult
	var bar CallBarResult
	var row CallRowResult
	var lay SplitLayout
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		SplitView(c, SplitViewProps{Key: "sv", Mode: &mode,
			Nav: func(l SplitLayout) { ui.Box(c.Key("nav")).Width(l.NavWidth).Shrink(0) },
			List: func(l SplitLayout) {
				ui.Column(c.Key("list")).Padding(8).Children(func() { Text(c, "liste", tokens.CallCaption) })
			},
			Detail: func(l SplitLayout) {
				lay = l
				ui.Column(c.Key("d")).AlignSelf(ui.Stretch).Padding(16).Gap(8).Children(func() {
					card = CallCard(c, cardWithActions(4))
					bar = CallBar(c, CallBarProps{Name: "Alice Martin", Status: g2Status(ToneLive, GlyphStatic, IconPhoneCall, "Connecté"), Duration: "02:14", MuteLabel: "Micro", HangUpLabel: "Raccrocher"})
					row = CallRow(c, rowWithActions())
				})
			}})
	}, kittest.Options{W: W, H: 1000})
	tt.Frame()
	if lay.Mode == ModeCompact || lay.DetailWidth >= tokens.CallCardCompactWidth+tokens.CallCardPad*2+32 || lay.DetailWidth <= 0 {
		t.Fatalf("set-up: the detail pane is %v wide in mode %v", lay.DetailWidth, lay.Mode)
	}
	if card.Rect.W >= W/2+100 {
		t.Errorf("card is %v wide in a %v pane", card.Rect.W, lay.DetailWidth)
	}
	// The card is below 480: the actions are a grid of two columns even though the window is 700.
	a, _ := tt.Access("Couper le micro")
	b, _ := tt.Access("Clavier")
	if b.Bounds.Y <= a.Bounds.Y {
		t.Errorf("the card laid its four actions in one row in a %v pane (it read the window width): %+v %+v", lay.DetailWidth, a.Bounds, b.Bounds)
	}
	if !CallCardCompact(card.Rect.W) {
		t.Errorf("card width %v is not compact", card.Rect.W)
	}
	// The row at this pane width (about 330) uses its two-line layout.
	if !CallRowCompact(row.Rect.W) {
		t.Errorf("row %v wide should be compact", row.Rect.W)
	}
	if bar.Rect.W > lay.DetailWidth+0.5 {
		t.Errorf("bar %v wide in a %v pane", bar.Rect.W, lay.DetailWidth)
	}
}

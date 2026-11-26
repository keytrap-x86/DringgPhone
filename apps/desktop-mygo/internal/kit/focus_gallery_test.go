package kit

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TestFocusGallerySnapshots writes PNGs (DRINGGPHONE_SNAPSHOTS) of a keyboard-focused list row, button, segmented option and select, in
// light and dark: every one of them draws the Focus token.
func TestFocusGallerySnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := map[bool]string{false: "light", true: "dark"}[dark]
		for stop := 1; stop <= 4; stop++ {
			var st RowListState
			var sel int
			val := "auto"
			tt := kittest.New(t, func(c *ui.Context) {
				env := theme.Of(c)
				c.SetTheme(theme.Build(env.Dark, c.Preferences()))
				ui.Column(c).Fill().Padding(16).Gap(12).AlignItems(ui.Stretch).Background(env.P.Surface).Children(func() {
					Button(c, ButtonProps{Key: "b", Label: "Bouton", Variant: VariantOutline})
					Segmented(c, SegmentedProps{Key: "s", AccessLabel: "Mode", Selected: &sel, Fill: true, Options: []SegmentedOption{{Label: "Direct"}, {Label: "Supervisé"}}})
					Select(c, SelectProps{Key: "sel", Value: &val, AccessLabel: "Codec", Options: testOptions})
					ui.Column(c.Key("list")).Height(120).AlignItems(ui.Stretch).Children(func() {
						RowList(c, RowListProps{State: &st, Count: 3, ListLabel: "Liste", Height: 120,
							Label: func(i int) string { return fmt.Sprintf("Général %d", i) },
							Row: func(r RowListRow) {
								row := ui.Row(r.C.Key(r.Index)).AlignSelf(ui.Stretch).MinHeight(tokens.RowHeight).AlignItems(ui.Center).Padding(tokens.RowPadY, tokens.RowPadX).Radius(tokens.Radius)
								row.Children(func() {
									rowListDecor(r.C, env, &r)
									Text(r.C, fmt.Sprintf("Général %d", r.Index), tokens.Body)
								})
							}})
					})
				})
			}, kittest.Options{W: 360, H: 380, Dark: dark, ReduceMotion: true})
			kittest.Settle(tt)
			for i := 0; i < stop; i++ {
				kittest.Tab(tt)
			}
			kittest.Snapshot(t, tt, fmt.Sprintf("focus-gallery-%s-stop%d", name, stop))
			if stop == 4 {
				// the focused AND selected row: Down chooses the first row, which carries the selection bar and the row outline
				tt.Key(0, ui.KeyDown)
				tt.Frame()
				kittest.Settle(tt)
				kittest.Snapshot(t, tt, fmt.Sprintf("focus-gallery-%s-stop5", name))
			}
		}
	}
}

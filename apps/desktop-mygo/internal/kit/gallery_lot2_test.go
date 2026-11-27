package kit

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func themeName(dark bool) string { return map[bool]string{false: "light", true: "dark"}[dark] }

// TestGalleryLot2States captures the states this lot fixed: the switch on, off and disabled, the disabled solid buttons, a
// text field at rest and focused, a wrapping button, a select with a long value and a suffix (one line, and wrapped), a
// segmented control with long labels, count badges of both tones and the standalone Hang up bar, in light and dark at 320
// and 360 wide. PNGs are written when DRINGGPHONE_SNAPSHOTS is set.
func TestGalleryLot2States(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, w := range []int{320, 360} {
			on, off, dis := true, false, true
			value, focused := "sip:alice@example.org", "sip:bob@example.org"
			dev, devWrap := "airpods", "usb"
			seg := 1
			nav := 0
			tt := kittest.New(t, func(c *ui.Context) {
				env := theme.Of(c)
				c.SetTheme(theme.Build(env.Dark, c.Preferences()))
				ui.Column(c).Fill().Padding(16).Gap(12).AlignItems(ui.Stretch).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
					ui.Row(c.Key("toggles")).Gap(16).AlignItems(ui.Center).Children(func() {
						Toggle(c, ToggleProps{Key: "on", On: &on, AccessLabel: "Activé"})
						Toggle(c, ToggleProps{Key: "off", On: &off, AccessLabel: "Désactivé"})
						Toggle(c, ToggleProps{Key: "dis", On: &dis, AccessLabel: "Activé, désactivé", Disabled: true})
					})
					ui.Row(c.Key("buttons")).Wrap().Gap(8).Children(func() {
						Button(c, ButtonProps{Key: "e", Label: "Enregistrer"})
						Button(c, ButtonProps{Key: "d", Label: "Enregistrer", AccessLabel: "Enregistrer, indisponible", Disabled: true})
						Button(c, ButtonProps{Key: "s", Label: "Appeler", Variant: VariantSuccess, Disabled: true, AccessLabel: "Appeler, indisponible"})
					})
					Input(c, InputProps{Key: "rest", Value: &value, AccessLabel: "Adresse"})
					Input(c, InputProps{Key: "focus", Value: &focused, AccessLabel: "Adresse, active", AutoFocus: true})
					Button(c, ButtonProps{Key: "wrap", Label: longButtonLabel, Variant: VariantOutline, Wrap: true})
					Select(c, SelectProps{Key: "dev", Value: &dev, Options: longDeviceOptions, AccessLabel: "Sortie"})
					Select(c, SelectProps{Key: "devw", Value: &devWrap, Options: longDeviceOptions, AccessLabel: "Sortie (retour à la ligne)", Wrap: true})
					Segmented(c, SegmentedProps{Key: "seg", AccessLabel: "Mode", Selected: &seg, Fill: true,
						Options: []SegmentedOption{{Label: "Transfert direct"}, {Label: "Transfert supervisé"}, {Label: "Désactivé"}}})
					Segmented(c, SegmentedProps{Key: "segw", AccessLabel: "Mode (retour à la ligne)", Selected: &seg, Fill: true, Wrap: true,
						Options: []SegmentedOption{{Label: "Transfert direct"}, {Label: "Transfert supervisé"}, {Label: "Désactivé"}}})
					Segmented(c, SegmentedProps{Key: "segt", AccessLabel: "Touches", Selected: &seg, Fill: true,
						Options: []SegmentedOption{{Label: "Envoyer des tonalités"}, {Label: "Composer un nouvel appel"}}})
					NavBar(c, NavBarProps{Key: "nav", Variant: NavBottom, Selected: &nav, AccessLabel: "Principal", Items: []NavItem{
						{Icon: IconGrid3x3, Label: "Clavier"},
						{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, 2 en cours", Badge: 2, BadgeTone: NavBadgeLive},
						{Icon: IconHistory, Label: "Historique", AccessLabel: "Historique, 3 manqués", Badge: 3},
					}})
					HangUpButton(c, HangUpProps{Label: "Raccrocher", CallID: "A", Compact: true})
				})
			}, kittest.Options{W: w, H: 900, Dark: dark, ReduceMotion: true})
			kittest.Settle(tt)
			kittest.Snapshot(t, tt, fmt.Sprintf("gallery-lot2-states-%s-%d", themeName(dark), w))
			kittest.AssertAllNamed(t, tt)
			for _, a := range tt.AccessAll() {
				if a.Bounds.W > 0 && a.Bounds.X+a.Bounds.W > float32(w)+0.5 {
					t.Errorf("dark=%v w=%d: %q (%v) %+v leaves the window", dark, w, a.Name, a.Role, a.Bounds)
				}
			}
		}
	}
}

// TestGalleryLot2Incoming captures the incoming popup and banner at 320 with a long SIP address, in light and dark.
func TestGalleryLot2Incoming(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, v := range []IncomingVariant{IncomingPopup, IncomingBanner} {
			name := map[IncomingVariant]string{IncomingPopup: "popup", IncomingBanner: "banner"}[v]
			h := int(tokens.IncomingPopupHeight)
			if v == IncomingBanner {
				h = 120
			}
			tt, _ := incomingView(t, v, "Anne-Sophie de la Fontaine-Beauregard", longSIP, 320, h, dark)
			kittest.Settle(tt)
			kittest.Snapshot(t, tt, fmt.Sprintf("gallery-lot2-incoming-%s-%s-320", name, themeName(dark)))
		}
	}
}

// TestGalleryLot2Rows captures a history list with a header and the revealed call-back button on the current row.
func TestGalleryLot2Rows(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var st RowListState
		tt := stretchView(t, kittest.Options{W: 360, H: 330, Dark: dark, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
			ui.Column(c.Key("page")).Grow(1).AlignSelf(ui.Stretch).Children(func() {
				RowList(c, RowListProps{State: &st, Count: 20, ListLabel: "Historique",
					Header: func() {
						ui.Row(c.Key("h")).Padding(12).AlignItems(ui.Center).Children(func() {
							Text(c, "Historique", tokens.PageTitle)
						})
					},
					Label: func(i int) string { return fmt.Sprintf("Contact %d", i) },
					Row: func(r RowListRow) {
						d := DirOutgoing
						word := ""
						if r.Index%3 == 1 {
							d, word = DirMissed, "Manqué"
						}
						HistoryRow(c, HistoryRowProps{Key: r.Index, Direction: d, DirectionLabel: word, Name: fmt.Sprintf("Contact %d", r.Index), Address: "sip:contact@exemple.org",
							Detail: "Bureau · 02:14", Time: "14:02", CanCallBack: true, CallBackLabel: fmt.Sprintf("Rappeler Contact %d", r.Index), List: &r, Divider: r.Index > 0})
					}})
			})
		})
		kittest.Settle(tt)
		st.Focus(1)
		tt.Frame()
		kittest.Settle(tt)
		kittest.Snapshot(t, tt, fmt.Sprintf("gallery-lot2-rows-%s-360", themeName(dark)))
	}
}

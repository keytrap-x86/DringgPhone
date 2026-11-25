package kit

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// phoneGallery shows the components of kit lot 1 (docs/ui-spec.md 8.2) on the
// theme surface at the widths of the spec: the bottom bar below 680, the
// collapsed rail from 680, the expanded rail from 1000. TestPhoneGallerySnapshots
// writes PNGs when DRINGGPHONE_SNAPSHOTS is set (look at them) and asserts what
// can be asserted without eyes: nothing overflows the width, the keypad and the
// bars have the spec's sizes, the surface is the theme's.
type phoneGallery struct {
	sel, seg, navSel int
	flash            KeyFlash
	bounds           map[string]ui.Rect
}

func (g *phoneGallery) section(c *ui.Context, env theme.Env, title string, body func()) {
	ui.Column(c.Key("sec-" + title)).Gap(8).AlignSelf(ui.Stretch).Shrink(0).Children(func() {
		Text(c, title, tokens.MenuHeading).TextColor(env.P.TextMuted).SingleLine()
		body()
	})
}

func (g *phoneGallery) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	width, _ := c.Size()
	w := float32(width)
	g.bounds = map[string]ui.Rect{}
	compact := w < tokens.BreakpointMedium
	variant := NavBottom
	switch {
	case w >= tokens.BreakpointWide:
		variant = NavRailLabels
	case !compact:
		variant = NavRail
	}
	navItems := []NavItem{
		{Icon: IconGrid3x3, Label: "Clavier"},
		{Icon: IconPhone, Label: "Appels", AccessLabel: "Appels, 2 en cours", Badge: 2},
		{Icon: IconHistory, Label: "Historique", Badge: 120},
		{Icon: IconUsers, Label: "Contacts"},
	}
	nav := func() {
		res := NavBar(c, NavBarProps{Items: navItems, Selected: &g.navSel, Variant: variant, WindowWidth: w, AccessLabel: "Navigation"})
		g.bounds["nav"] = res.Rect
	}
	bars := func() {
		ui.Column(c.Key("bars")).AlignSelf(ui.Stretch).Shrink(0).Gap(0).Children(func() {
			ins := ui.TitleBar{Height: 32, Left: 70, Bottom: 20}
			for _, os := range []OS{Windows, Linux, Darwin} {
				bar := TitleBar(c, TitleBarProps{OS: os, Key: string(os), Label: "Barre de titre " + string(os), Insets: &ins, Controls: testControls,
					Leading: func() {
						ui.Box(c.Key("mark")).Size(16, 16).Radius(tokens.Radius).Background(env.P.BrandInk).AccessHidden(true)
						if w >= 480 {
							Text(c, "DringgPhone", tokens.CardTitle).SingleLine().Shrink(1).MinWidth(0)
						}
					},
					Status: func() {
						StatusChip(c, StatusChipProps{Key: "bar-chip", State: ChipOK, Text: "Prêt . sonne ici", Chevron: true, WindowWidth: w})
					},
					Trailing: func() {
						BarButton(c, BarButtonProps{Key: "help", AccessLabel: "Aide", Tooltip: "Aide", Icon: IconCircleHelp, IconSize: tokens.TitleBarActionIcon, Width: 28, Height: 28})
						BarButton(c, BarButtonProps{Key: "gear", AccessLabel: "Réglages", Tooltip: "Réglages", Icon: IconSettings, IconSize: tokens.TitleBarActionIcon, Width: 28, Height: 28})
					}})
				g.bounds["titlebar-"+string(os)] = bar.Bounds()
			}
		})
	}
	body := func() {
		ui.Column(c).Grow(1).MinWidth(0).Padding(16).Gap(18).Children(func() {
			Text(c, "Kit lot 1", tokens.PageTitle)

			g.section(c, env, "Call buttons", func() {
				ui.Row(c).Wrap().Gap(8).Children(func() {
					g.bounds["call"] = Button(c, ButtonProps{Key: "call", Label: "Appeler", Icon: IconPhone, Variant: VariantSuccess, Size: SizeCall, MinWidth: 150}).Bounds()
					g.bounds["hangup"] = Button(c, ButtonProps{Key: "hang", Label: "Raccrocher", Icon: IconPhoneOff, Variant: VariantDanger, Size: SizeCall, MinWidth: 150}).Bounds()
				})
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					Button(c, ButtonProps{Key: "ans", Label: "Répondre", Icon: IconPhone, Variant: VariantSuccess})
					Button(c, ButtonProps{Key: "dec", Label: "Refuser", Icon: IconPhoneOff, Variant: VariantDanger})
					Button(c, ButtonProps{Key: "dec2", Label: "Refuser", Variant: VariantDestructive})
					Button(c, ButtonProps{Key: "dis", Label: "Désactivé", Variant: VariantSuccess, Disabled: true})
					Button(c, ButtonProps{Key: "mute", Icon: IconMicOff, AccessLabel: "Couper le micro", Variant: VariantOutline, Size: SizeIcon})
				})
			})

			g.section(c, env, "StatusChip", func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					for i, s := range []struct {
						st   ChipState
						text string
					}{{ChipOK, "Prêt"}, {ChipConnecting, "Connexion…"}, {ChipWarning, "Reconnexion"}, {ChipError, "Échec : 403"}, {ChipOffline, "Hors ligne"}} {
						StatusChip(c, StatusChipProps{Key: i, State: s.st, Text: s.text, Chevron: i == 0})
					}
				})
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					for i, s := range []ChipState{ChipOK, ChipConnecting, ChipWarning, ChipError, ChipOffline} {
						StatusChip(c, StatusChipProps{Key: fmt.Sprint("c", i), State: s, Text: "État", Collapsed: true})
					}
					StatusChip(c, StatusChipProps{Key: "long", State: ChipOK, Text: "Prêt . sonne ici sur le poste de travail du bureau", Chevron: true, Open: true})
				})
			})

			g.section(c, env, "Segmented", func() {
				g.bounds["seg"] = Segmented(c, SegmentedProps{Key: "seg", Selected: &g.seg, AccessLabel: "Transport", Options: []SegmentedOption{{Label: "UDP"}, {Label: "TCP"}, {Label: "TLS"}}}).Rect
				Segmented(c, SegmentedProps{Key: "seg2", Selected: &g.sel, AccessLabel: "Touches", Size: SegmentedTouch, Options: []SegmentedOption{
					{Label: "Tonalités", Icon: IconGrid3x3}, {Label: "Nouvel appel", Icon: IconPhoneOutgoing}}})
			})

			g.section(c, env, "Avatar", func() {
				ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
					for i, s := range []float32{tokens.AvatarSmall, tokens.AvatarMedium, tokens.AvatarLarge, tokens.AvatarHuge} {
						Avatar(c, AvatarProps{Key: i, Name: "Alice Martin", Size: s})
					}
					Avatar(c, AvatarProps{Key: "e", Name: "Élodie", Size: tokens.AvatarLarge})
					Avatar(c, AvatarProps{Key: "j", Name: "山田 太郎", Size: tokens.AvatarLarge})
					Avatar(c, AvatarProps{Key: "n", Name: "+33 1 23 45", Size: tokens.AvatarLarge})
				})
			})

			g.section(c, env, "Keypad", func() {
				size := KeySizeFor(w)
				g.bounds["keypad"] = Keypad(c, KeypadProps{Keys: StandardKeys(), Size: size, Flash: &g.flash, AccessLabel: "Clavier"}).Rect
			})

			g.section(c, env, "EmptyState", func() {
				g.bounds["empty"] = EmptyState(c, EmptyStateProps{Icon: IconPhone, Title: "Aucun appel", Body: "Les appels apparaissent ici, avec leur durée et leur état.",
					Action: func() { Button(c, ButtonProps{Label: "Nouvel appel", Variant: VariantOutline, Icon: IconPlus}) }}).Bounds()
			})
		})
	}
	ui.Column(c).Fill().Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		if compact {
			ui.Column(c).Grow(1).MinHeight(0).Clip().Children(func() {
				bars()
				body()
			})
			nav()
			return
		}
		ui.Row(c).Grow(1).MinHeight(0).Children(func() {
			nav()
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				bars()
				body()
			})
		})
	})
}

func TestPhoneGallerySnapshots(t *testing.T) {
	heights := map[int]int{360: 1750, 480: 1600, 760: 1250, 1040: 1250}
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 480, 760, 1040} {
			mode := map[bool]string{false: "light", true: "dark"}[dark]
			t.Run(fmt.Sprintf("%s-%d", mode, w), func(t *testing.T) {
				g := &phoneGallery{}
				h := heights[w]
				tt := kittest.New(t, g.view, kittest.Options{W: w, H: h, Dark: dark})
				g.flash.Trigger(tt.Now(), "5")
				tt.Frame() // the fade of the flash starts here
				tt.Advance(110 * time.Millisecond)
				tt.Frame()
				kittest.Snapshot(t, tt, fmt.Sprintf("phone-%s-%d", mode, w))

				pal := &tokens.Light
				if dark {
					pal = &tokens.Dark
				}
				if got := kittest.Pixel(tt, float32(w)-3, float32(h)-3); !kittest.Near(got, pal.Surface, 3) && !kittest.Near(got, pal.Border, 40) {
					t.Errorf("corner %+v is neither the surface nor the bar", got)
				}
				for name, r := range g.bounds {
					if r.W <= 0 || r.H <= 0 {
						t.Errorf("%s has no size %+v", name, r)
					}
					if r.X < 0 || r.X+r.W > float32(w)+0.5 {
						t.Errorf("%s overflows the %d wide window: %+v", name, w, r)
					}
				}
				kw, kh := KeySizeFor(float32(w)).Dimensions()
				gap := KeySizeFor(float32(w)).gap()
				if kp := g.bounds["keypad"]; kp.W != 3*kw+2*gap || kp.H != 4*kh+3*gap {
					t.Errorf("keypad %+v at %d", kp, w)
				}
				nav := g.bounds["nav"]
				switch {
				case w < 680:
					if nav.H != 56 || nav.W != float32(w) {
						t.Errorf("bottom bar %+v", nav)
					}
				case w < 1000:
					if nav.W != 56 {
						t.Errorf("rail %+v", nav)
					}
				default:
					if nav.W != 176 {
						t.Errorf("expanded rail %+v", nav)
					}
				}
				for _, os := range []string{"windows", "linux", "darwin"} {
					if b := g.bounds["titlebar-"+os]; b.H != 32 {
						t.Errorf("%s bar %+v", os, b)
					}
				}
				if b := g.bounds["call"]; b.H != 56 {
					t.Errorf("call button %+v", b)
				}
			})
		}
	}
}

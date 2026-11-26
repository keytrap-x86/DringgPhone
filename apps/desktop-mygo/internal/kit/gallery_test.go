package kit

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// gallery is a small kit gallery: every look of Button, an Input, a Card with a
// Badge, a Toggle, Tabs and ListRows, on the theme surface. It is rendered in
// light and dark at 360 and 1040 wide by TestGallerySnapshots, which writes PNGs
// when DRINGGPHONE_SNAPSHOTS is set (look at them) and always asserts what it can
// without eyes: the surface colour, that nothing overflows the width and that
// the controls are where the layout says.
type gallery struct {
	name   string
	on     bool
	tab    int
	bounds map[string]ui.Rect
}

func (g *gallery) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	width, _ := c.Size()
	g.bounds = map[string]ui.Rect{}
	ui.Column(c).Fill().Padding(20).Gap(16).AlignItems(ui.Start).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		Text(c, "Kit gallery", tokens.PageTitle)

		// Buttons: the six variants, then the sizes.
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			for _, v := range []struct {
				label string
				v     ButtonVariant
			}{{"Default", VariantDefault}, {"Secondary", VariantSecondary}, {"Outline", VariantOutline},
				{"Ghost", VariantGhost}, {"Link", VariantLink}, {"Destructive", VariantDestructive}} {
				g.bounds["button-"+v.label] = Button(c, ButtonProps{Key: v.label, Label: v.label, Variant: v.v}).Bounds()
			}
		})
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			Button(c, ButtonProps{Key: "sm", Label: "Small", Size: SizeSm, Variant: VariantOutline})
			Button(c, ButtonProps{Key: "lg", Label: "Large", Size: SizeLg})
			Button(c, ButtonProps{Key: "icon", Icon: IconSearch, AccessLabel: "Search", Size: SizeIcon, Variant: VariantOutline})
			Button(c, ButtonProps{Key: "off", Label: "Disabled", Disabled: true})
		})

		// Input and toggle.
		ui.Row(c).Wrap().Gap(16).AlignItems(ui.Center).Children(func() {
			value := "sip:alice@example.org"
			g.bounds["input"] = Input(c, InputProps{Key: "input", Value: &value, AccessLabel: "Address", Placeholder: "Address"}).Width(220).Bounds()
			Toggle(c, ToggleProps{Key: "toggle", On: &g.on, AccessLabel: "Toggle"})
		})

		// Card with a badge.
		g.bounds["card"] = Card(c, CardProps{Label: "Account"}, func() {
			CardHeader(c, CardHeaderProps{}, func() {
				CardTitle(c, "Account")
				CardDescription(c, "Registered")
			})
			CardContent(c, CardDefault, func() {
				ui.Row(c).Gap(8).Children(func() {
					Badge(c, BadgeProps{Key: "b1", Label: "Online"})
					Badge(c, BadgeProps{Key: "b2", Label: "Secondary", Variant: BadgeSecondary})
					Badge(c, BadgeProps{Key: "b3", Label: "Outline", Variant: BadgeOutline})
				})
			})
		}).Width(min(width-40, 420)).Bounds()

		// Tabs: wrapped in a column of the card's width, so the strip and its rule span it.
		ui.Column(c).Width(min(width-40, 420)).Children(func() {
			res := Tabs(c, TabsProps{Key: "tabs", AccessLabel: "Sections", Selected: &g.tab, Gutter: tokens.TabsPaddingX, Tabs: []Tab{
				{Label: "Keypad"}, {Label: "Recents"}, {Label: "Contacts"}}})
			g.bounds["tabs"] = res.Rect
		})

		// List rows.
		ui.Column(c).Width(min(width-40, 420)).Children(func() {
			for i, r := range []struct {
				name, meta string
				p          Presence
				label      string
			}{{"Alice", "sip:alice@example.org", PresenceOnline, "Online"}, {"Bob", "sip:bob@example.org", PresenceOffline, "Offline"}} {
				g.bounds[fmt.Sprintf("row-%d", i)] = ListRow(c, ListRowProps{Icon: IconUserRound, Name: r.name, Meta: r.meta,
					Presence: r.p, PresenceLabel: r.label, Divider: i > 0, Width: min(width-40, 420), Key: r.name,
					Actions: func() {
						Button(c, ButtonProps{Key: "call-" + r.name, Label: "Call", Variant: VariantOutline, Size: SizeSm})
					}}).Bounds()
			}
		})
	})
}

// galleryH leaves room for the stacked (narrow) layout of the list rows.
const galleryH = 780

func TestGallerySnapshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 1040} {
			mode := map[bool]string{false: "light", true: "dark"}[dark]
			t.Run(fmt.Sprintf("%s-%d", mode, w), func(t *testing.T) {
				g := &gallery{name: mode}
				tt := kittest.New(t, g.view, kittest.Options{W: w, H: galleryH, Dark: dark})
				kittest.Snapshot(t, tt, fmt.Sprintf("gallery-%s-%d", mode, w))

				want := tokens.Light.Surface
				if dark {
					want = tokens.Dark.Surface
				}
				if got := kittest.Pixel(tt, float32(w)-2, galleryH-4); got != want {
					t.Errorf("surface %+v, want %+v", got, want)
				}
				for name, r := range g.bounds {
					if r.W <= 0 || r.H <= 0 {
						t.Errorf("%s has no size: %+v", name, r)
					}
					if r.X < 0 || r.X+r.W > float32(w)+0.5 {
						t.Errorf("%s overflows the %d wide window: %+v", name, w, r)
					}
				}
				// The tab strip spans the card's width (the list is inside the strip's padding).
				if tabs, card := g.bounds["tabs"], g.bounds["card"]; tabs.W < card.W-2*tokens.TabsPaddingX-2 {
					t.Errorf("tab list %+v does not span the card %+v", tabs, card)
				}
				// Content fits the height too: the last row ends before the bottom edge.
				if last := g.bounds["row-1"]; last.Y+last.H > galleryH-20 {
					t.Errorf("gallery is cut at the bottom: %+v", last)
				}
				// The default button is the accent colour in the theme.
				b := g.bounds["button-Default"]
				if got := kittest.Pixel(tt, b.X+3, b.Y+b.H/2); !kittest.Near(got, theme.ForPalette(dark, false).P.Accent, 3) {
					t.Errorf("default button %+v", got)
				}
			})
		}
	}
}

// TestPopoverAndDisabledSolidGallery draws the popover (open under its anchor) and the disabled solid buttons in light and dark at
// 360 and 1040, writes the PNGs when DRINGGPHONE_SNAPSHOTS is set, and checks the popover stays inside the window.
func TestPopoverAndDisabledSolidGallery(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, w := range []int{360, 1040} {
			h := &popHarness{x: 16, y: 8}
			tt := newPop(t, h, kittest.Options{W: w, H: 520, Dark: dark})
			p := openPop(t, h, tt)
			if p.X < 0 || p.X+p.W > float32(w) || p.Y+p.H > 520 {
				t.Errorf("dark=%v w=%d: popover %+v leaves the window", dark, w, p)
			}
			name := "gallery-popover-light-"
			if dark {
				name = "gallery-popover-dark-"
			}
			kittest.Snapshot(t, tt, fmt.Sprintf("%s%d", name, w))
			kittest.AssertAllNamed(t, tt)
		}
		tt := stretchView(t, kittest.Options{W: 360, H: 200, Dark: dark}, func(c *ui.Context, env theme.Env) {
			ui.Row(c).Wrap().Gap(8).Children(func() {
				for i, v := range []ButtonVariant{VariantDefault, VariantSuccess, VariantDanger, VariantDestructive} {
					Button(c, ButtonProps{Key: i, Label: "Disabled", Variant: v, Disabled: true})
					Button(c, ButtonProps{Key: -i - 1, Label: "Enabled", Variant: v})
				}
			})
		})
		name := "gallery-disabled-solid-light"
		if dark {
			name = "gallery-disabled-solid-dark"
		}
		kittest.Snapshot(t, tt, name)
	}
}

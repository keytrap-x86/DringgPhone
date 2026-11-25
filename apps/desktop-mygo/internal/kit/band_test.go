package kit

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

func TestBandLooks(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	cases := []struct {
		name string
		env  theme.Env
		s    BandSeverity
		want BandColors
	}{
		{"info light", light, BandInfo, BandColors{ui.Hex("#013dc4"), ui.Hex("#f5f5f4"), ui.Hex("#a6a09b")}},
		{"info dark", dark, BandInfo, BandColors{ui.Hex("#ffffff"), ui.Hex("#242424"), ui.Hex("#737373")}},
		{"danger light", light, BandDanger, BandColors{ui.Hex("#b22c40"), ui.Hex("#fff3f4"), ui.Hex("#edcbd1")}},
		{"warning dark", dark, BandWarning, BandColors{ui.Hex("#eac17c"), ui.Hex("#463b29"), ui.Hex("#92784e")}},
		{"success light", light, BandSuccess, BandColors{ui.Hex("#236e4e"), ui.Hex("#eff8f2"), ui.Hex("#c9e3d3")}},
	}
	for _, c := range cases {
		if got := BandLook(c.env, c.s); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestBandLayoutSwitchesAtCompactWidth(t *testing.T) {
	if l := bandLayoutFor(1040); l.padX != 20 || l.gapX != 16 || l.actionsGap != 10 {
		t.Errorf("wide layout %+v", l)
	}
	if l := bandLayoutFor(480); l.padX != 12 || l.gapX != 8 || l.actionsGap != 4 {
		t.Errorf("compact layout %+v", l)
	}
}

func TestAnnouncementBandBox(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var r ui.Rect
		opened, dismissed := 0, 0
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				r = AnnouncementBand(c, BandProps{Severity: BandWarning, Icon: IconCircleAlert, Message: "Maintenance ce soir",
					ActionLabel: "Ouvrir", OnAction: func() { opened++ }, OnDismiss: func() { dismissed++ }, DismissLabel: "Fermer"}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 200, Dark: dark})
		look := BandLook(theme.ForPalette(dark, false), BandWarning)
		// 8 padding + a 30 high control row + 8 + the 1 DIP bottom border.
		if r.H != 8+30+8+1 {
			t.Errorf("dark=%v band %v high, want 47", dark, r.H)
		}
		if r.W != 1040 {
			t.Errorf("dark=%v band %v wide", dark, r.W)
		}
		if got := kittest.Pixel(tt, r.X+3, r.Y+r.H/2); !kittest.Near(got, look.Surface, 2) {
			t.Errorf("dark=%v fill %+v, want %+v", dark, got, look.Surface)
		}
		if got := kittest.Pixel(tt, r.X+300, r.Y+r.H-1); !kittest.Near(got, look.Border, 3) {
			t.Errorf("dark=%v bottom border %+v, want %+v", dark, got, look.Border)
		}
		if err := tt.Click("Ouvrir"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("Fermer"); err != nil {
			t.Fatal(err)
		}
		if opened != 1 || dismissed != 1 {
			t.Errorf("opened %d dismissed %d", opened, dismissed)
		}
		dm, ok := tt.Access("Fermer")
		if !ok || dm.Bounds.W != 30 {
			t.Errorf("dismiss button %+v ok=%v, want 30 wide", dm.Bounds, ok)
		}
	}
}

func TestAnnouncementBandWrapsWhenNarrow(t *testing.T) {
	var wide, narrow ui.Rect
	props := BandProps{Message: "Une annonce assez longue pour ne pas tenir sur une seule ligne dans une petite fenêtre de test",
		ActionLabel: "Ouvrir", OnAction: func() {}, OnDismiss: func() {}, DismissLabel: "Fermer", Error: "Impossible d'ouvrir le lien."}
	for _, w := range []int{1040, 360} {
		kittest.New(t, func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() {
				r := AnnouncementBand(c, props).Bounds()
				if w == 1040 {
					wide = r
				} else {
					narrow = r
				}
			})
		}, kittest.Options{W: w, H: 300})
	}
	if narrow.H <= wide.H {
		t.Errorf("narrow band should be taller: %v vs %v", narrow.H, wide.H)
	}
	if narrow.W != 360 {
		t.Errorf("narrow band %v wide", narrow.W)
	}
}

func TestUpdateBanner(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var r ui.Rect
		installed := 0
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				r = UpdateBanner(c, UpdateBannerProps{Title: "Version 0.2 disponible", Detail: "Redémarrage rapide.",
					InstallLabel: "Installer", OnInstall: func() { installed++ }}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 200, Dark: dark})
		p := palette(dark)
		if got := kittest.Pixel(tt, r.X+3, r.Y+r.H/2); !kittest.Near(got, p.AccentSoft, 2) {
			t.Errorf("dark=%v fill %+v, want %+v", dark, got, p.AccentSoft)
		}
		if got := kittest.Pixel(tt, r.X+300, r.Y+r.H-0.5); !kittest.Near(got, p.AccentBorder, 3) {
			t.Errorf("dark=%v border %+v, want %+v", dark, got, p.AccentBorder)
		}
		// 10 + the two text lines (19.5 + 2 + 18) + 10 + 1 border; taller than the 32 high button.
		if r.H < 60 || r.H > 61 {
			t.Errorf("dark=%v banner %v high", dark, r.H)
		}
		if err := tt.Click("Installer"); err != nil {
			t.Fatal(err)
		}
		if installed != 1 {
			t.Errorf("installed %d", installed)
		}
	}
}

func TestUpdateBannerBusyDisablesInstall(t *testing.T) {
	installed := 0
	tt := bsurface(t, kittest.Options{W: 600}, func(c *ui.Context) {
		UpdateBanner(c, UpdateBannerProps{Title: "Version", InstallLabel: "Installer", OnInstall: func() { installed++ }, Busy: true})
	})
	_ = tt.Click("Installer")
	if installed != 0 {
		t.Error("a busy update banner must not install again")
	}
}

func TestUpdateSettingsSection(t *testing.T) {
	var r, in ui.Rect
	bsurface(t, kittest.Options{W: 400, H: 300}, func(c *ui.Context) {
		r = UpdateSettingsSection(c, func() { in = ui.Box(c).Size(10, 10).Bounds() }).Width(300).Bounds()
	})
	// Rule (1) + padding (20) above the content.
	if in.Y-r.Y != 21 {
		t.Errorf("content starts %v under the section top, want 21", in.Y-r.Y)
	}
}

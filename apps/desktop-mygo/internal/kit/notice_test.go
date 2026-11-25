package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

func TestNoticeLooks(t *testing.T) {
	light, dark := theme.ForPalette(false, false), theme.ForPalette(true, false)
	cases := []struct {
		name string
		env  theme.Env
		s    NoticeSeverity
		want NoticeColors
	}{
		{"error light", light, NoticeError, NoticeColors{ui.Hex("#fff3f4"), ui.Hex("#edcbd1"), ui.Hex("#b22c40")}},
		{"error dark", dark, NoticeError, NoticeColors{ui.Hex("#493139"), ui.Hex("#a16a76"), ui.Hex("#ffa1ad")}},
		{"warning light", light, NoticeWarning, NoticeColors{ui.Hex("#fff8e9"), ui.Hex("#ead8b0"), ui.Hex("#8a601b")}},
		{"info light", light, NoticeInfo, NoticeColors{ui.Hex("#f5f5f4"), ui.Hex("#e7e5e4"), ui.Hex("#57534e")}},
		{"info dark", dark, NoticeInfo, NoticeColors{ui.Hex("#242424"), ui.Hex("#393939"), ui.Hex("#d4d4d4")}},
	}
	for _, c := range cases {
		if got := NoticeLook(c.env, c.s); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestNoticeMaxHeight(t *testing.T) {
	if NoticeMaxHeight(680) != 238 {
		t.Errorf("35vh of 680 = %v", NoticeMaxHeight(680))
	}
}

func TestErrorNoticeBox(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var r ui.Rect
		dismissed := 0
		tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 400}, func(c *ui.Context) {
			ui.Column(c).Width(400).Children(func() {
				r = ErrorNotice(c, NoticeProps{Title: "Connexion impossible", Message: "Vérifiez le code.",
					OnDismiss: func() { dismissed++ }, DismissLabel: "Fermer"}).Bounds()
			})
		})
		look := NoticeLook(theme.ForPalette(dark, false), NoticeError)
		if r.W != 400 {
			t.Errorf("dark=%v notice %v wide, want the 400 of its column", dark, r.W)
		}
		// 1 border + 12 padding, a 19.5 title line, 3 gap, a 19.5 message line, 12 + 1.
		if r.H < 60 || r.H > 72 {
			t.Errorf("dark=%v notice %v high", dark, r.H)
		}
		if got := kittest.Pixel(tt, r.X+8, r.Y+r.H/2); !kittest.Near(got, look.Background, 2) {
			t.Errorf("dark=%v fill %+v, want %+v", dark, got, look.Background)
		}
		if got := kittest.Pixel(tt, r.X+r.W/2, r.Y); !kittest.Near(got, look.Border, 3) {
			t.Errorf("dark=%v border %+v, want %+v", dark, got, look.Border)
		}
		if err := tt.Click("Fermer"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if dismissed != 1 {
			t.Errorf("dismiss clicked %d times", dismissed)
		}
	}
}

func TestErrorNoticeScrollsPastThirtyFivePercent(t *testing.T) {
	long := strings.Repeat("Une ligne de détail très longue. ", 80)
	var r ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 400}, func(c *ui.Context) {
		ui.Column(c).Width(420).Children(func() {
			r = ErrorNotice(c, NoticeProps{Title: "Erreur", Message: long}).Bounds()
		})
	})
	// The window is 400 high: 35 % is 140.
	if r.H != 140 {
		t.Errorf("tall notice is %v high, want 140", r.H)
	}
}

func TestErrorNoticeDetailsToggle(t *testing.T) {
	open := false
	var r1, r2 ui.Rect
	tt := bsurface(t, kittest.Options{W: 480, H: 800}, func(c *ui.Context) {
		ui.Column(c).Width(400).Children(func() {
			r := ErrorNotice(c, NoticeProps{Title: "Erreur", Message: "Message.", Details: "trace\nsuite de la trace",
				DetailsLabel: "Détails techniques", DetailsOpen: &open})
			if open {
				r2 = r.Bounds()
			} else {
				r1 = r.Bounds()
			}
		})
	})
	if err := tt.Click("Détails techniques"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !open {
		t.Fatal("details did not open")
	}
	if r2.H <= r1.H {
		t.Errorf("opening the details should grow the notice: %v -> %v", r1.H, r2.H)
	}
	if !tt.HasText("suite de la trace") && !strings.Contains(strings.Join(tt.Texts(), " "), "trace") {
		t.Error("details text is not shown")
	}
}

func TestErrorNoticeNarrowWindow(t *testing.T) {
	var r ui.Rect
	bsurface(t, kittest.Options{W: 320, H: 400}, func(c *ui.Context) {
		ui.Column(c).Width(272).Children(func() {
			r = ErrorNotice(c, NoticeProps{Title: "Titre assez long pour passer à la ligne", Message: "Message tout aussi long que le titre de l'avis, sans fin apparente.",
				OnDismiss: func() {}, DismissLabel: "Fermer"}).Bounds()
		})
	})
	if r.X+r.W > 320 || r.H < 80 {
		t.Errorf("narrow notice %+v should wrap inside 320", r)
	}
}

// ErrorNotice.svelte:17: the dismiss button is size="icon-sm" = size-8.
func TestNoticeCloseSize(t *testing.T) {
	tt := bsurface(t, kittest.Options{W: 480, H: 600}, func(c *ui.Context) {
		ui.Column(c).Width(420).Children(func() {
			ErrorNotice(c, NoticeProps{Title: "Erreur", Message: "Message.", OnDismiss: func() {}, DismissLabel: "Fermer le message"})
		})
	})
	if b, ok := tt.Access("Fermer le message"); !ok || b.Bounds.W != 32 || b.Bounds.H != 32 {
		t.Errorf("notice close %v %v, want 32x32", b.Bounds, ok)
	}
}

// The <pre> of the technical details has no cap of its own.
func TestNoticeDetailsAreNotCapped(t *testing.T) {
	open := true
	var r ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 1600}, func(c *ui.Context) {
		ui.Column(c).Width(420).Children(func() {
			r = ErrorNotice(c, NoticeProps{Title: "Erreur", Details: strings.Repeat("ligne\n", 30), DetailsLabel: "Détails techniques", DetailsOpen: &open}).Bounds()
		})
	})
	if r.H < 30*11*1.5 {
		t.Errorf("30 detail lines in a %v high notice: the pre must not be capped at 150", r.H)
	}
}

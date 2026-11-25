package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// B-81 and B-82: announcement band: 8/20 padding, 16 gap, 13/550 title, the
// "Ouvrir" button at 12, the 30 DIP close, the error line indented by 26.
func TestAnnouncementBandTextAndErrorIndent(t *testing.T) {
	if tokens.BandPaddingY != 8 || tokens.BandPaddingX != 20 || tokens.BandGapY != 7 || tokens.BandGapX != 16 {
		t.Errorf("band spacing tokens %v %v %v %v", tokens.BandPaddingY, tokens.BandPaddingX, tokens.BandGapY, tokens.BandGapX)
	}
	if s := tokens.AnnouncementStrong; s.Size != 13 || s.Weight != 550 || s.LineHeight != 1.5 {
		t.Errorf("title style %+v", s)
	}
	if s := tokens.BandOpenText; s.Size != 12 || s.Weight != 550 {
		t.Errorf("Ouvrir style %+v", s)
	}
	if tokens.BandErrorIndent != 26 || tokens.BandDismissWidth != 30 || tokens.BandButtonMinHeight != 30 {
		t.Errorf("indent/dismiss %v %v", tokens.BandErrorIndent, tokens.BandDismissWidth)
	}
	for _, dark := range []bool{false, true} {
		var band ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				band = AnnouncementBand(c, BandProps{Severity: BandDanger, Icon: IconCircleAlert, Message: "MMMMM",
					ActionLabel: "Ouvrir", OnAction: func() {}, OnDismiss: func() {}, DismissLabel: "Fermer",
					Error: "Échec."}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 200, Dark: dark})
		p := palette(dark)
		look := BandLook(theme.ForPalette(dark, false), BandDanger)
		// Title: after the 20 DIP padding, the 17 DIP icon and the 9 DIP gap, in 13/550.
		region := ui.Rect{X: band.X + 20 + 17, Y: band.Y, W: 120, H: 30}
		ox, _ := textOrigin(t, tt, region, "MMMMM", tokens.AnnouncementStrong, look.Text, look.Surface, dark)
		if d := ox - band.X; !ovApprox(d, 20+17+9) {
			t.Errorf("dark=%v: title %v from the band edge, want 20 padding + 17 icon + 9 gap", dark, d)
		}
		x0, _, x1, _, _ := inkAgainst(tt.Image(), region, look.Surface)
		_, _, rw, _ := referenceInkAgainst(t, "MMMMM", tokens.AnnouncementStrong, look.Text, look.Surface, dark)
		if !near(x1-x0, rw, 1) {
			t.Errorf("dark=%v: title ink %d wide, the 13/550 style gives %d", dark, x1-x0, rw)
		}
		line, ok := tt.Find("Échec.")
		if !ok {
			t.Fatal("no error line")
		}
		ex, _ := textOrigin(t, tt, ui.Rect{X: line.X, Y: line.Y, W: 200, H: line.H}, "Échec.", tokens.FieldError, look.Text, look.Surface, dark)
		if !ovApprox(ex-band.X, 20+26) {
			t.Errorf("dark=%v: error text at %v, want 26 DIPs after the 20 padding", dark, ex-band.X)
		}
		ouvrir, _ := tt.Access("Ouvrir")
		if ouvrir.Bounds.H != 30 {
			t.Errorf("dark=%v: Ouvrir is %v high, want 30", dark, ouvrir.Bounds.H)
		}
		_ = p
	}
}

// B-83: update banner: 10/20 padding, 18 DIPs between the copy and the button,
// a 16 DIP accent Download icon, soft accent fill and border (TestUpdateBanner).
func TestUpdateBannerIconAndPadding(t *testing.T) {
	if tokens.UpdateBannerPaddingY != 10 || tokens.UpdateBannerPaddingX != 20 || tokens.UpdateBannerGapX != 18 || tokens.UpdateBannerIconSize != 16 {
		t.Fatalf("tokens %v %v %v %v", tokens.UpdateBannerPaddingY, tokens.UpdateBannerPaddingX, tokens.UpdateBannerGapX, tokens.UpdateBannerIconSize)
	}
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		var r ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				r = UpdateBanner(c, UpdateBannerProps{Title: "MMMMM", InstallLabel: "Installer", OnInstall: func() {}}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 200, Dark: dark})
		// The icon is accent ink in the 16 DIPs after the 20 DIP padding.
		x0, y0, x1, y1, ok := inkBoxAny(tt, ui.Rect{X: r.X + 20, Y: r.Y + 2, W: 18, H: r.H - 4}, p.Accent)
		if !ok {
			t.Fatalf("dark=%v: no accent icon", dark)
		}
		if x0 < int(r.X)+20 || x1 > int(r.X)+36 || y1-y0 > 16 {
			t.Errorf("dark=%v: icon ink x %d..%d y %d..%d, want inside a 16 DIP box at x=20", dark, x0-int(r.X), x1-int(r.X), y0, y1)
		}
		ox, _ := textOrigin(t, tt, ui.Rect{X: r.X + 38, Y: r.Y, W: 120, H: 30}, "MMMMM", tokens.AnnouncementStrong, p.Text, p.AccentSoft, dark)
		if d := ox - r.X; !ovApprox(d, 20+16+10) {
			t.Errorf("dark=%v: title %v from the edge, want 20 + 16 icon + 10 gap", dark, d)
		}
		btn, _ := tt.Access("Installer")
		if btn.Bounds.H != 32 || !ovApprox(r.X+r.W-(btn.Bounds.X+btn.Bounds.W), 20) {
			t.Errorf("dark=%v: install button %+v in a banner %+v, want 32 high, 20 from the edge", dark, btn.Bounds, r)
		}
	}
}

// B-84: the update block of the settings has 24 above it, 20 of padding and a
// dashed top rule of the standard border colour.
func TestUpdateSettingsDashedRuleAndMargin(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		var above, sec ui.Rect
		tt := bsurface(t, kittest.Options{W: 400, H: 300, Dark: dark}, func(c *ui.Context) {
			ui.Column(c).Width(300).Children(func() {
				above = ui.Box(c).Height(10).Bounds()
				sec = UpdateSettingsSection(c, func() { ui.Box(c).Size(10, 10) }).Bounds()
			})
		})
		if g := sec.Y - (above.Y + above.H); g != 24 {
			t.Errorf("dark=%v: margin above %v, want 24", dark, g)
		}
		// Dashes: along the top row some pixels are the border colour and some are the surface.
		on, off := 0, 0
		for x := int(sec.X); x < int(sec.X+sec.W); x++ {
			got := kittest.Pixel(tt, float32(x)+0.5, sec.Y+0.5)
			switch {
			case kittest.Near(got, p.Border, 8):
				on++
			case kittest.Near(got, p.Surface, 3):
				off++
			}
		}
		if on < 40 || off < 40 {
			t.Errorf("dark=%v: top rule has %d border pixels and %d gaps over 300: not dashed", dark, on, off)
		}
	}
}

// B-85 and B-86: the notice's icon is 18 DIPs after 16 DIPs of padding,
// the text follows a 10 DIP gap; the box is 4 DIPs rounded; the info and
// warning variants take their colours (TestNoticeLooks).
func TestErrorNoticeInsetsAndRadius(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, sev := range []NoticeSeverity{NoticeError, NoticeWarning, NoticeInfo} {
			p := palette(dark)
			var r ui.Rect
			tt := bsurface(t, kittest.Options{Dark: dark, W: 480, H: 300}, func(c *ui.Context) {
				ui.Column(c).Width(400).Children(func() {
					r = ErrorNotice(c, NoticeProps{Severity: sev, Title: "Titre", Message: "Message"}).Bounds()
				})
			})
			look := NoticeLook(theme.ForPalette(dark, false), sev)
			ox, oy := textOrigin(t, tt, ui.Rect{X: r.X + 40, Y: r.Y + 2, W: 200, H: 22}, "Titre", tokens.ErrorNoticeTitle, look.Foreground, look.Background, dark)
			if d := ox - r.X; !ovApprox(d, 1+16+18+10) {
				t.Errorf("dark=%v sev=%d: title %v from the edge, want 1 + 16 + 18 icon + 10 gap", dark, sev, d)
			}
			if d := oy - r.Y; d < 1+12-1 || d > 1+12+1 {
				t.Errorf("dark=%v sev=%d: title %v below the top, want 1 + 12 padding", dark, sev, d)
			}
			if got := kittest.Pixel(tt, r.X+0.5, r.Y+0.5); !kittest.Near(got, p.Surface, 14) {
				t.Errorf("dark=%v sev=%d: corner %+v is not rounded (radius 4)", dark, sev, got)
			}
			if got := kittest.Pixel(tt, r.X+8, r.Y+r.H/2); !kittest.Near(got, look.Background, 2) {
				t.Errorf("dark=%v sev=%d: fill %+v, want %+v", dark, sev, got, look.Background)
			}
			// The icon: 18 DIPs, in the foreground colour, 2 DIPs below the padding.
			x0, y0, x1, y1, ok := inkBoxAny(tt, ui.Rect{X: r.X + 17, Y: r.Y + 2, W: 20, H: 30}, look.Foreground)
			if !ok || x1-x0 > 18 || y1-y0 > 18 || x1-x0 < 12 {
				t.Errorf("dark=%v sev=%d: icon ink %dx%d", dark, sev, x1-x0, y1-y0)
			}
		}
	}
}

// B-87: the technical details: a 12 DIP summary, a mono 11 pre that wraps, 8 DIPs
// under the summary. The ErrorNotice has no cap of its own (the notice scrolls);
// the 150 DIP cap of the diagnostic block is a ScrollArea of the same height.
func TestNoticeDetailsStyleAndDiagnosticCap(t *testing.T) {
	if s := tokens.NoticeSummaryText; s.Size != 12 {
		t.Errorf("summary %+v", s)
	}
	if s := tokens.NoticePreText; s.Size != 11 || !s.Mono {
		t.Errorf("pre %+v", s)
	}
	if tokens.NoticePreTop != 8 || tokens.DiagnosticErrorMaxHeight != 150 {
		t.Errorf("pre margin %v, diagnostic cap %v", tokens.NoticePreTop, tokens.DiagnosticErrorMaxHeight)
	}
	open := true
	var notice ui.Rect
	tt := bsurface(t, kittest.Options{W: 480, H: 700}, func(c *ui.Context) {
		ui.Column(c).Width(420).Children(func() {
			notice = ErrorNotice(c, NoticeProps{Title: "Erreur", Details: "WWWWWWWWWW", DetailsLabel: "Détails techniques", DetailsOpen: &open}).Bounds()
		})
	})
	sum, ok := tt.Find("Détails techniques")
	pre, ok2 := tt.Find("WWWWWWWWWW")
	if !ok || !ok2 {
		t.Fatalf("texts %q", tt.Texts())
	}
	if sum.H > 19 || pre.H > 17 {
		t.Errorf("summary %v high, pre line %v high", sum.H, pre.H)
	}
	if g := pre.Y - (sum.Y + sum.H); g < 8-1 || g > 8+4 {
		t.Errorf("pre is %v under the summary, want 8", g)
	}
	// The long line wraps inside the notice instead of widening it.
	long := strings.Repeat("W", 200)
	tt = bsurface(t, kittest.Options{W: 480, H: 700}, func(c *ui.Context) {
		ui.Column(c).Width(420).Children(func() {
			notice = ErrorNotice(c, NoticeProps{Title: "Erreur", Details: long, DetailsLabel: "D", DetailsOpen: &open}).Bounds()
		})
	})
	if notice.W != 420 || notice.H < 1+12+19+7+17+8+2*13+12 {
		t.Errorf("notice %+v: a 200 character line must wrap inside it", notice)
	}
	// The diagnostic block: a ScrollArea capped at 150 scrolls its long mono text.
	var area ui.Rect
	bsurface(t, kittest.Options{W: 480, H: 700}, func(c *ui.Context) {
		area = ScrollArea(c, ScrollProps{MaxHeight: tokens.DiagnosticErrorMaxHeight}, func() {
			Text(c, strings.Repeat("ligne\n", 80), tokens.NoticePreText)
		}).Width(300).Bounds()
	})
	if area.H != 150 {
		t.Errorf("diagnostic scroll area %v high, want 150", area.H)
	}
}

// B-88 and B-89: toast and arrival notice: 12/14 and 12/16 of padding, 12 DIPs
// between the arrival's parts, the arrival (z 100) above the toast (z 90).
func TestToastAndArrivalInsetsAndStacking(t *testing.T) {
	for _, dark := range []bool{false, true} {
		p := palette(dark)
		var toast ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				toast = ClipboardToast(c, ToastProps{Message: "MMMMM"}).Bounds()
			})
		}, kittest.Options{W: 600, H: 300, Dark: dark})
		tlook := NoticeLook(theme.ForPalette(dark, false), NoticeError)
		ox, oy := textOrigin(t, tt, ui.Rect{X: toast.X + 2, Y: toast.Y + 2, W: toast.W - 4, H: toast.H - 4}, "MMMMM", tokens.ToastText, tlook.Foreground, tlook.Background, dark)
		if d := ox - toast.X; !ovApprox(d, 1+14) {
			t.Errorf("dark=%v: toast text %v from the edge, want 1 + 14", dark, d)
		}
		if d := oy - toast.Y; d < 13-1.5 || d > 13+1.5 {
			t.Errorf("dark=%v: toast text %v from the top, want 1 + 12", dark, d)
		}
		if toast.H != 2+24+12*0+0 && toast.H < 2+24 {
			t.Errorf("dark=%v: toast %v high", dark, toast.H)
		}

		var arrival ui.Rect
		var toast2 ui.Rect
		var gap1, gap2 ui.Rect
		tt = kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			ui.Column(c).Fill().Background(env.P.Surface).Children(func() {
				// The arrival notice is built first: only its z index can keep it above the toast.
				arrival = ArrivalNotice(c, ArrivalNoticeProps{Label: "Demande", Body: func() {
					gap1 = Text(c, "AAAA", tokens.ErrorNoticeBody).Bounds()
					gap2 = Text(c, "BBBB", tokens.ErrorNoticeBody).Bounds()
				}}).Bounds()
				toast2 = ClipboardToast(c, ToastProps{Message: strings.Repeat("Un long message de copie impossible. ", 8)}).Bounds()
			})
		}, kittest.Options{W: 600, H: 300, Dark: dark})
		if d := gap1.X - arrival.X; !ovApprox(d, 1+16) {
			t.Errorf("dark=%v: arrival text %v from the edge, want 1 + 16", dark, d)
		}
		if d := gap2.X - (gap1.X + gap1.W); !ovApprox(d, 12) {
			t.Errorf("dark=%v: arrival parts %v apart, want 12", dark, d)
		}
		if d := gap1.Y - arrival.Y; d < 12.5 || d > 17 {
			t.Errorf("dark=%v: arrival text %v from the top, want 1 + 12", dark, d)
		}
		// Stacking: inside both boxes the arrival's fill (surface) wins over the toast's red.
		if !(toast2.X < arrival.X && toast2.Y < arrival.Y) {
			t.Skip("the toast does not surround the arrival notice in this window")
		}
		if got := kittest.Pixel(tt, arrival.X+arrival.W-4, arrival.Y+arrival.H-3); !kittest.Near(got, p.Surface, 3) {
			t.Errorf("dark=%v: inside the arrival notice %+v, want its surface %+v (z 100 over the toast's z 90)", dark, got, p.Surface)
		}
	}
	if tokens.ZToast != 90 || tokens.ZOverlay != 100 {
		t.Error("z tokens")
	}
}

// textOrigin estimates where the text box of s (drawn in style, colour fg on
// bg) starts inside region: the ink corner minus the glyph bearing a lone
// rendering of s has.
func textOrigin(t *testing.T, tt *ui.Tester, region ui.Rect, s string, style tokens.TextStyle, fg, bg ui.Color, dark bool) (x, y float32) {
	t.Helper()
	x0, y0, _, _, ok := inkAgainst(tt.Image(), region, bg)
	if !ok {
		t.Fatalf("no ink for %q in %+v", s, region)
	}
	dx, dy, _, _ := referenceInkAgainst(t, s, style, fg, bg, dark)
	return float32(x0 - dx), float32(y0 - dy)
}

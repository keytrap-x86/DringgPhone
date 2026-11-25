package kit

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

func TestPresenceColors(t *testing.T) {
	light := theme.ForPalette(false, false)
	if PresenceColor(light, PresenceOnline) != ui.Hex("#236e4e") || PresenceColor(light, PresenceOffline) != ui.Hex("#6b645e") ||
		PresenceColor(light, PresenceBlocked) != ui.Hex("#b22c40") {
		t.Error("presence colors")
	}
	dark := theme.ForPalette(true, false)
	if PresenceColor(dark, PresenceOnline) != ui.Hex("#8dd7ae") {
		t.Error("dark online color")
	}
}

func TestListRowAnatomy(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var row, act ui.Rect
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Padding(0, 24).Background(env.P.Surface).Children(func() {
				row = ListRow(c, ListRowProps{Icon: IconMonitor, Name: "Bureau", Meta: "123 456 789", Presence: PresenceOnline,
					PresenceLabel: "En ligne", Divider: true, Actions: func() {
						act = Button(c, ButtonProps{Label: "Se connecter", Variant: VariantOutline, Size: SizeSm}).Bounds()
					}}).Bounds()
			})
		}, kittest.Options{W: 1040, H: 300, Dark: dark})
		// 1 rule + 16 padding, content (name 14 line + 3 + meta + 3 + presence + 2), 16 padding.
		if row.H < 1+16+60+16-8 || row.H > 1+16+90+16 {
			t.Errorf("dark=%v row %v high", dark, row.H)
		}
		// The action is at the right edge of the row, vertically centered.
		if g := row.X + row.W - (act.X + act.W); g != 0 {
			t.Errorf("dark=%v action right gap %v", dark, g)
		}
		mid := row.Y + (row.H+1)/2
		if d := act.Y + act.H/2 - mid; d < -1.5 || d > 1.5 {
			t.Errorf("dark=%v action not centered: %v", dark, d)
		}
		if got := kittest.Pixel(tt, row.X+row.W/2, row.Y); !kittest.Near(got, palette(dark).Border, 3) {
			t.Errorf("dark=%v divider %+v", dark, got)
		}
		if _, ok := tt.Access("Bureau"); !ok {
			t.Error("row is not named")
		}
	}
}

func TestListRowLongNameWraps(t *testing.T) {
	long := strings.Repeat("A", 90)
	var r ui.Rect
	kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().Padding(0, 24).Children(func() {
			r = ListRow(c, ListRowProps{Icon: IconMonitor, Name: long, Actions: func() {
				Button(c, ButtonProps{Label: "Se connecter", Size: SizeSm})
			}}).Bounds()
		})
	}, kittest.Options{W: 1040, H: 300})
	if r.W > 1040-48 {
		t.Errorf("row overflows: %v", r.W)
	}
}

func TestListRowNarrowLayout(t *testing.T) {
	if !ListRowNarrow(460) || ListRowNarrow(461) {
		t.Error("narrow threshold is 460")
	}
	var wide, narrow, actN ui.Rect
	for _, w := range []int{1040, 440} {
		kittest.New(t, func(c *ui.Context) {
			ui.Column(c).Fill().Padding(0, 24).Children(func() {
				r := ListRow(c, ListRowProps{Icon: IconMonitor, Name: "Ordinateur de bureau du salon", Meta: "123 456 789 012", Actions: func() {
					a := Button(c, ButtonProps{Label: "Se connecter", Variant: VariantOutline, Size: SizeSm}).Bounds()
					if w != 1040 {
						actN = a
					}
				}}).Bounds()
				if w == 1040 {
					wide = r
				} else {
					narrow = r
				}
			})
		}, kittest.Options{W: w, H: 300})
	}
	if narrow.H <= wide.H {
		t.Errorf("narrow row should stack its actions: %v vs %v", narrow.H, wide.H)
	}
	if right := narrow.X + narrow.W; actN.X+actN.W != right {
		t.Errorf("narrow actions should be right-aligned: %v vs %v", actN.X+actN.W, right)
	}
}

func TestSessionRow(t *testing.T) {
	copied := 0
	var first, second ui.Rect
	tt := bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		ui.Column(c).Width(400).Gap(16).Children(func() {
			first = SessionRow(c, SessionRowProps{Name: "Session 1", Status: "Active", ID: "ABCD-1234", CopyLabel: "Copier", First: true,
				OnCopy: func() { copied++ }, Key: 1}).Bounds()
			second = SessionRow(c, SessionRowProps{Name: "Session 2", Status: "En pause", ID: "EFGH-5678", CopyLabel: "Copier 2", OnCopy: func() {}, Key: 2}).Bounds()
		})
	})
	if second.H <= first.H || second.H-first.H != 17 {
		t.Errorf("second entry adds 1 rule + 16 padding: %v vs %v", second.H, first.H)
	}
	if err := tt.Click("Copier"); err != nil {
		t.Fatal(err)
	}
	if copied != 1 {
		t.Errorf("copied %d", copied)
	}
}

func TestBlockedRow(t *testing.T) {
	unblocked := 0
	var r ui.Rect
	tt := bsurface(t, kittest.Options{W: 480, H: 300}, func(c *ui.Context) {
		ui.Column(c).Width(400).Children(func() {
			r = BlockedRow(c, BlockedRowProps{Name: "Portable", Sublabel: "Bloqué le 3 mai", ActionLabel: "Débloquer", OnAction: func() { unblocked++ }}).Bounds()
		})
	})
	// BlockedComputers.svelte:33: 1 rule + 12 + name 14 x 1.5 + gap 4 + small
	// 11.67 x 1.5 + 12 = 67.5; taller than the 32 high button.
	if r.H < 67 || r.H > 68 {
		t.Errorf("blocked row %v high, want about 67.5", r.H)
	}
	btn, ok := tt.Access("Débloquer")
	if !ok || btn.Bounds.X+btn.Bounds.W != r.X+r.W {
		t.Errorf("button %+v should sit at the right edge of %+v", btn.Bounds, r)
	}
	if err := tt.Click("Débloquer"); err != nil {
		t.Fatal(err)
	}
	if unblocked != 1 {
		t.Errorf("unblocked %d", unblocked)
	}
}

func TestLockedNotice(t *testing.T) {
	for _, dark := range []bool{false, true} {
		var r ui.Rect
		tt := bsurface(t, kittest.Options{Dark: dark, W: 400, H: 300}, func(c *ui.Context) {
			ui.Column(c).Width(360).Children(func() {
				r = LockedNotice(c, LockedProps{Icon: IconLockKeyhole, Text: "Modifiable seulement sur l'ordinateur."}).Bounds()
			})
		})
		p := palette(dark)
		if got := kittest.Pixel(tt, r.X+3, r.Y+r.H/2); !kittest.Near(got, p.WarningSoft, 2) {
			t.Errorf("dark=%v fill %+v, want %+v", dark, got, p.WarningSoft)
		}
		// 12 + one 18 high line (12 * 1.5) + 12, then the 20 DIP margin.
		if r.H < 12+15+12 || r.H > 12+20+12 {
			t.Errorf("dark=%v locked block %v high", dark, r.H)
		}
	}
	// The 20 DIP margin below.
	var a, b ui.Rect
	bsurface(t, kittest.Options{W: 400, H: 300}, func(c *ui.Context) {
		ui.Column(c).Width(360).Children(func() {
			a = LockedNotice(c, LockedProps{Text: "Un"}).Bounds()
			b = ui.Box(c).Height(5).Bounds()
		})
	})
	if g := b.Y - (a.Y + a.H); g != 20 {
		t.Errorf("margin under the block %v, want 20", g)
	}
}

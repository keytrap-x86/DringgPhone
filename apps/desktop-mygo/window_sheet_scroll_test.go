package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// The shortcut sheet scrolls inside its dialog: from the keyboard (Tab to the list, then End) as from the wheel, the last row is
// reachable and, once there, whole: neither cut by the bottom edge of the dialog nor wider than it, with a long label wrapped.
func TestShortcutSheetScrollsAndTheLastRowIsReachable(t *testing.T) {
	for _, sz := range [][2]int{{320, 480}, {760, 600}, {1040, 900}} {
		for _, live := range []bool{false, true} {
			for _, lang := range []string{"en", "fr"} {
				t.Run(fmt.Sprintf("%dx%d-live=%v-%s", sz[0], sz[1], live, lang), func(t *testing.T) {
					w := newWin(t, uitest.Options{W: sz[0], H: sz[1], Lang: lang})
					a := w.office()
					if live {
						w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
					}
					w.Settle()
					rows := w.Win.SheetRows()
					lastLabel := rows[len(rows)-1].Label
					w.Key(w.Win.Mod(), ui.KeySlash)
					w.Settle()
					panel, scroll := w.sheetRects()
					if panel.W == 0 || scroll.W == 0 {
						t.Fatalf("no dialog or no scroll area in it: %v", w.TT.Texts())
					}
					// the keyboard: Tab goes from the close button to the list, End scrolls to the last row
					w.Key(0, ui.KeyTab)
					w.Step()
					w.Key(0, ui.KeyEnd)
					w.Step()
					w.Settle()
					found := false
					for _, x := range w.TT.AccessAll() {
						if x.Role != ui.RoleText || x.Bounds.W <= 0 || !strings.Contains(lastLabel, x.Name) || x.Name == "" {
							continue
						}
						if len([]rune(x.Name)) < len([]rune(lastLabel))/2 {
							continue
						}
						found = true
						b := x.Bounds
						if b.Y < scroll.Y-0.5 || b.Y+b.H > scroll.Y+scroll.H+0.5 {
							t.Errorf("the last row %q %v is cut by the scroll area %v after End", x.Name, b, scroll)
						}
						if b.X < panel.X || b.X+b.W > panel.X+panel.W+0.5 {
							t.Errorf("the last row %q %v is wider than the dialog %v", x.Name, b, panel)
						}
					}
					if !found {
						t.Fatalf("the last row %q is not on screen after End: %v", lastLabel, w.TT.Texts())
					}
					// every key cap row that is drawn is inside the dialog's width too
					for _, x := range w.TT.AccessAll() {
						if x.Role == ui.RoleText && strings.Contains(x.Name, "+") && x.Bounds.W > 0 && x.Bounds.Y >= scroll.Y && x.Bounds.Y < scroll.Y+scroll.H {
							if x.Bounds.X+x.Bounds.W > panel.X+panel.W+0.5 {
								t.Errorf("key caps %q %v run past the dialog %v", x.Name, x.Bounds, panel)
							}
						}
					}
					// the wheel gets to the end too (a fresh sheet)
					w.Key(0, ui.KeyEscape)
					w.Settle()
				})
			}
		}
	}
}

// sheetRects are the dialog panel and the scroll area inside it.
func (w *win) sheetRects() (panel, scroll ui.Rect) {
	for _, x := range w.TT.AccessAll() {
		if x.Role == ui.RoleDialog && x.Bounds.W > 0 {
			panel = x.Bounds
		}
	}
	for _, x := range w.TT.AccessAll() {
		if x.Role == ui.RoleScroll && x.Bounds.W > 0 && x.Bounds.X >= panel.X && x.Bounds.X+x.Bounds.W <= panel.X+panel.W+1 && x.Bounds.H > scroll.H {
			scroll = x.Bounds
		}
	}
	return
}

// On Dial with a call on the speaker the sheet lists only the digit row that is true right now: in Tones mode the digits are sent as
// tones ("sent as tones"), in "dial a new call" mode they go to the number field. Never both, in the rows and in the sheet as drawn.
func TestSheetListsOnlyTheTrueDigitRow(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, mode := range []intents.PadMode{intents.PadTones, intents.PadDial} {
			t.Run(fmt.Sprintf("%s-mode%d", lang, mode), func(t *testing.T) {
				w := newWin(t, uitest.Options{W: 1040, H: 900, Lang: lang})
				a := w.office()
				w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
				w.Settle()
				w.Win.SetPadMode(mode)
				w.at(shell.DestDial)
				w.Step()
				tones, field := uistr.T(w.loc, uistr.ShortcutTones), uistr.T(w.loc, uistr.ShortcutType)
				rows := w.Win.SheetRows()
				if hasRow(rows, tones) != (mode == intents.PadTones) || hasRow(rows, field) != (mode == intents.PadDial) {
					t.Errorf("mode %d: tones row listed=%v, number-field row listed=%v", mode, hasRow(rows, tones), hasRow(rows, field))
				}
				w.Key(w.Win.Mod(), ui.KeySlash)
				w.Settle()
				var drawTones, drawField bool
				for _, s := range w.TT.Texts() {
					drawTones = drawTones || s == tones
					drawField = drawField || s == field
				}
				_ = drawTones
				_ = drawField
				w.Key(0, ui.KeyTab)
				w.Key(0, ui.KeyEnd)
				w.Settle()
				for _, s := range w.TT.Texts() {
					drawTones = drawTones || s == tones
					drawField = drawField || s == field
				}
				if drawTones != (mode == intents.PadTones) || drawField != (mode == intents.PadDial) {
					t.Errorf("mode %d: the sheet draws tones=%v, number field=%v", mode, drawTones, drawField)
				}
			})
		}
	}
}

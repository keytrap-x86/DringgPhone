package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// naturalWidth is what a text takes on one line in the style of the segmented control's labels.
func naturalWidth(t *testing.T, s string) float32 {
	t.Helper()
	var w float32
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { w = kit.Text(c, s, tokens.SegmentedText).SingleLine().Bounds().W })
	}, kittest.Options{W: 800, H: 100})
	kittest.Settle(tt)
	return w
}

// The mode switch of the transfer panel (direct or supervised) shows both of its labels whole where the panel is narrow: wrapped on two
// lines rather than ended with an ellipsis.
func TestTransferModeSwitchShowsItsLabelsWhole(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, width := range []int{320, 340, 360} {
			t.Run(fmt.Sprintf("%s-%d", lang, width), func(t *testing.T) {
				w := newWin(t, uitest.Options{W: width, H: 800, Lang: lang})
				a := w.office()
				w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
				w.Settle()
				w.at(shell.DestCalls)
				w.Key(ui.Super|ui.Shift, ui.KeyT)
				w.Settle()
				for _, key := range []i18n.Msg{i18n.BlindTransfer, i18n.SupervisedTransfer} {
					label := w.loc.T(key)
					seg, ok := w.TT.Access(label)
					if !ok {
						t.Fatalf("no option %q: %v", label, w.TT.Texts())
					}
					txt, ok := w.TT.Find(label)
					if !ok {
						t.Fatalf("%q is not drawn", label)
					}
					natural := naturalWidth(t, label)
					wrapped := txt.H > tokens.SegmentedText.Size*tokens.SegmentedText.LineHeight*1.5
					if txt.W < natural-0.5 && !wrapped {
						t.Errorf("%q is cut: drawn %.1f wide on one line, it needs %.1f", label, txt.W, natural)
					}
					if txt.X < seg.Bounds.X-0.5 || txt.X+txt.W > seg.Bounds.X+seg.Bounds.W+0.5 || txt.Y < seg.Bounds.Y-0.5 || txt.Y+txt.H > seg.Bounds.Y+seg.Bounds.H+0.5 {
						t.Errorf("%q %v is not inside its option %v", label, txt, seg.Bounds)
					}
				}
				kittest.Snapshot(t, w.TT, fmt.Sprintf("transfer-mode-%d-%s", width, lang))
			})
		}
	}
}

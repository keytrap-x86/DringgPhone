package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

type segCase struct {
	labels []string
	fill   bool
	wrap   bool
	size   SegmentedSize
	dark   bool
	w      int // window width; the pane is w-32
}

// drawSeg draws the control in a pane of w-32 DIPs, selecting the last option, and returns the tester and the track.
func drawSeg(t *testing.T, sc segCase) (*ui.Tester, SegmentedResult) {
	t.Helper()
	sel := len(sc.labels) - 1
	var res SegmentedResult
	opts := make([]SegmentedOption, len(sc.labels))
	for i, l := range sc.labels {
		opts[i].Label = l
	}
	tt := kittest.New(t, func(c *ui.Context) {
		env := theme.Of(c)
		c.SetTheme(theme.Build(env.Dark, c.Preferences()))
		ui.Column(c).Fill().Padding(16).AlignItems(ui.Start).Background(env.P.Surface).Children(func() {
			ui.Column(c.Key("pane")).Width(float32(sc.w - 32)).Children(func() {
				res = Segmented(c, SegmentedProps{Key: "mode", AccessLabel: "Mode de transfert", Selected: &sel, Fill: sc.fill, Wrap: sc.wrap, Size: sc.size, Options: opts})
			})
		})
	}, kittest.Options{W: sc.w, H: 240, Dark: sc.dark, ReduceMotion: true})
	kittest.Settle(tt)
	return tt, res
}

// labelWidth is what a label takes on one line in the control's text style.
func labelWidth(t *testing.T, s string) float32 {
	t.Helper()
	var w float32
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { w = Text(c, s, tokens.SegmentedText).SingleLine().Bounds().W })
	}, kittest.Options{W: 800, H: 100})
	kittest.Settle(tt)
	return w
}

// assertInside checks that every label is inside its option and every option inside the track and the pane.
func assertInside(t *testing.T, tt *ui.Tester, sc segCase, res SegmentedResult) {
	t.Helper()
	if res.Rect.X+res.Rect.W > float32(sc.w-16)+0.5 {
		t.Errorf("%+v: the control (%.1f..%.1f) leaves its pane", sc, res.Rect.X, res.Rect.X+res.Rect.W)
	}
	for _, l := range sc.labels {
		seg, ok := tt.Access(l)
		if !ok {
			t.Fatalf("no option %q", l)
		}
		txt, ok := tt.Find(l)
		if !ok {
			t.Fatalf("label %q is not drawn", l)
		}
		if txt.X < seg.Bounds.X-0.5 || txt.X+txt.W > seg.Bounds.X+seg.Bounds.W+0.5 || txt.Y < seg.Bounds.Y-0.5 || txt.Y+txt.H > seg.Bounds.Y+seg.Bounds.H+0.5 {
			t.Errorf("%+v: %q %+v is not inside its option %+v", sc, l, txt, seg.Bounds)
		}
		if seg.Bounds.X+seg.Bounds.W > res.Rect.X+res.Rect.W+0.5 {
			t.Errorf("%+v: option %q leaves the track", sc, l)
		}
	}
}

// « Transfert supervisé » at 320 (a 288 DIP pane) no longer loses its end to an equal split: two options of different length
// share the width by what each label needs, every label whole on one line, the track still 32 (40 touch) high, in both themes.
func TestSegmentedLongLabelKeepsItsEndAt320(t *testing.T) {
	labels := []string{"Transfert direct", "Transfert supervisé"}
	for _, dark := range []bool{false, true} {
		for _, size := range []SegmentedSize{SegmentedDefault, SegmentedTouch} {
			sc := segCase{labels: labels, fill: true, size: size, dark: dark, w: 320}
			tt, res := drawSeg(t, sc)
			assertInside(t, tt, sc, res)
			want := tokens.SegmentedHeight
			if size == SegmentedTouch {
				want = tokens.SegmentedHeightTouch
			}
			if res.Rect.H != want {
				t.Errorf("%+v: track %.1f high, want %v", sc, res.Rect.H, want)
			}
			for _, l := range labels {
				txt, _ := tt.Find(l)
				if nat := labelWidth(t, l); txt.W < nat-0.5 {
					t.Errorf("%+v: %q is %.1f wide, its text takes %.1f: the end is cut", sc, l, txt.W, nat)
				}
			}
		}
	}
	// the real transfer panel options (core i18n: BlindTransfer, SupervisedTransfer in French) in the narrower panes the panel gives them
	for _, pane := range []int{272, 256, 248} {
		sc := segCase{labels: labels, fill: true, w: pane + 32}
		tt, res := drawSeg(t, sc)
		assertInside(t, tt, sc, res)
		for _, l := range labels {
			txt, _ := tt.Find(l)
			if nat := labelWidth(t, l); txt.W < nat-0.5 {
				t.Errorf("pane %d: %q is %.1f wide, its text takes %.1f: the end is cut", pane, l, txt.W, nat)
			}
		}
		if res.Rect.H != tokens.SegmentedHeight {
			t.Errorf("pane %d: the track grew to %.1f", pane, res.Rect.H)
		}
	}
	// the French labels of the dial pad control (« Envoyer des tonalités », « Composer un nouvel appel »): whole at 360 and 320
	for _, w := range []int{360, 320} {
		sc := segCase{labels: []string{"Envoyer des tonalités", "Composer un nouvel appel"}, fill: true, w: w}
		tt, res := drawSeg(t, sc)
		assertInside(t, tt, sc, res)
		if res.Rect.H != tokens.SegmentedHeight {
			t.Errorf("w=%d: the track grew to %.1f", w, res.Rect.H)
		}
		if w == 360 {
			for _, l := range sc.labels {
				txt, _ := tt.Find(l)
				if nat := labelWidth(t, l); txt.W < nat-0.5 {
					t.Errorf("w=360: %q is %.1f wide, its text takes %.1f", l, txt.W, nat)
				}
			}
		}
	}
}

// When nothing fits on one line the default keeps the track's height (a screen laid out for it is never pushed) and every
// option inside the track; Wrap shows every label whole on two lines and the track grows.
func TestSegmentedThreeLongLabelsDefaultAndWrap(t *testing.T) {
	labels := []string{"Transfert direct", "Transfert supervisé", "Désactivé"}
	for _, dark := range []bool{false, true} {
		for _, fill := range []bool{false, true} {
			def := segCase{labels: labels, fill: fill, dark: dark, w: 320}
			tt, res := drawSeg(t, def)
			assertInside(t, tt, def, res)
			if res.Rect.H != tokens.SegmentedHeight {
				t.Errorf("%+v: the default track grew to %.1f", def, res.Rect.H)
			}
			wr := def
			wr.wrap = true
			tw, rw := drawSeg(t, wr)
			assertInside(t, tw, wr, rw)
			txt, _ := tw.Find(labels[1])
			if txt.H < 30 {
				t.Errorf("%+v: %q did not wrap (%.1f high)", wr, labels[1], txt.H)
			}
			if rw.Rect.H <= tokens.SegmentedHeight {
				t.Errorf("%+v: the wrapping track did not grow (%.1f)", wr, rw.Rect.H)
			}
			kittest.AssertAllNamed(t, tw)
		}
	}
}

// What fits stays as it was: one line, 32 high, equal shares (Fill) or content widths.
func TestSegmentedShortLabelsKeepTheirBox(t *testing.T) {
	sc := segCase{labels: []string{"UDP", "TCP", "TLS"}, w: 320}
	_, res := drawSeg(t, sc)
	if res.Rect.H != 32 || res.Rect.W > 200 {
		t.Errorf("track %+v: want 32 high and as wide as three short labels", res.Rect)
	}
	sc.fill = true
	tt, res := drawSeg(t, sc)
	a, _ := tt.Access("UDP")
	b, _ := tt.Access("TLS")
	if res.Rect.W < 287 || a.Bounds.W != b.Bounds.W {
		t.Errorf("filled track %+v with option widths %.1f and %.1f: want equal shares of the pane", res.Rect, a.Bounds.W, b.Bounds.W)
	}
}

// The plan reads the width the track had in the previous frame: after the pane is resized the very next frame must already keep
// everything inside the track and the pane (the options shrink with the flex layout, they do not wait for the next plan).
func TestSegmentedResizeIsCorrectInTheNextFrame(t *testing.T) {
	labels := []string{"Transfert direct", "Transfert supervisé", "Désactivé"}
	for _, from := range []float32{288, 400, 260} {
		for _, to := range []float32{240, 288, 360, 500} {
			paneW := from
			sel := 1
			opts := []SegmentedOption{{Label: labels[0]}, {Label: labels[1]}, {Label: labels[2]}}
			tt := kittest.New(t, func(c *ui.Context) {
				ui.Column(c).Fill().Padding(16).AlignItems(ui.Start).Children(func() {
					ui.Column(c.Key("pane")).Width(paneW).Children(func() {
						Segmented(c, SegmentedProps{Key: "mode", AccessLabel: "Mode", Selected: &sel, Fill: true, Options: opts})
					})
				})
			}, kittest.Options{W: 560, H: 200, ReduceMotion: true})
			kittest.Settle(tt)
			paneW = to
			tt.Frame() // exactly one frame after the resize
			track, _ := tt.Access("Mode")
			res := struct{ Rect ui.Rect }{track.Bounds}
			for _, l := range labels {
				seg, _ := tt.Access(l)
				if seg.Bounds.X+seg.Bounds.W > res.Rect.X+res.Rect.W+0.5 {
					t.Errorf("pane %v -> %v: option %q (%.1f..%.1f) leaves the track (ends %.1f) one frame after the resize", from, to, l, seg.Bounds.X, seg.Bounds.X+seg.Bounds.W, res.Rect.X+res.Rect.W)
				}
			}
			if res.Rect.X+res.Rect.W > 16+to+0.5 {
				t.Errorf("pane %v -> %v: the track ends at %.1f, past its pane (%.1f)", from, to, res.Rect.X+res.Rect.W, 16+to)
			}
			kittest.Settle(tt)
			track, _ = tt.Access("Mode")
			for _, l := range labels {
				seg, _ := tt.Access(l)
				if seg.Bounds.X+seg.Bounds.W > track.Bounds.X+track.Bounds.W+0.5 {
					t.Errorf("pane %v -> %v: option %q leaves the track once settled", from, to, l)
				}
			}
		}
	}
}

// After the pane GROWS the options fill the track in the very next frame (they used to stay short of it until another frame), and
// after it shrinks they never overflow.
func TestSegmentedFillsTheTrackTheFrameAfterAResize(t *testing.T) {
	labels := []string{"Transfert direct", "Transfert supervisé", "Désactivé"}
	for _, pr := range [][2]float32{{240, 500}, {288, 500}, {260, 400}, {500, 240}, {500, 288}, {400, 260}} {
		paneW := pr[0]
		sel := 1
		opts := []SegmentedOption{{Label: labels[0]}, {Label: labels[1]}, {Label: labels[2]}}
		tt := kittest.New(t, func(c *ui.Context) {
			ui.Column(c).Fill().Padding(16).AlignItems(ui.Start).Children(func() {
				ui.Column(c.Key("pane")).Width(paneW).Children(func() {
					Segmented(c, SegmentedProps{Key: "mode", AccessLabel: "Mode", Selected: &sel, Fill: true, Options: opts})
				})
			})
		}, kittest.Options{W: 560, H: 200, ReduceMotion: true})
		kittest.Settle(tt)
		paneW = pr[1]
		tt.Frame()
		track, _ := tt.Access("Mode")
		var right float32
		for _, l := range labels {
			seg, _ := tt.Access(l)
			right = max(right, seg.Bounds.X+seg.Bounds.W)
		}
		end := track.Bounds.X + track.Bounds.W - 3 // track border and padding
		if right > end+0.5 {
			t.Errorf("pane %v -> %v: the options end at %.1f, past the track's inside (%.1f)", pr[0], pr[1], right, end)
		}
		if pr[1] > pr[0] && end-right > 1 {
			t.Errorf("pane %v -> %v: the options stop %.1f short of the track one frame after it grew", pr[0], pr[1], end-right)
		}
	}
}

// Every label that ends with an ellipsis carries its full text as a tooltip, with Fill or without: hovering it shows the tooltip.
func TestSegmentedCutLabelHasATooltip(t *testing.T) {
	labels := []string{"Transfert direct", "Transfert supervisé", "Désactivé temporairement"}
	for _, fill := range []bool{false, true} {
		sc := segCase{labels: labels, fill: fill, w: 280}
		tt, _ := drawSeg(t, sc)
		cut := ""
		for _, l := range labels {
			if txt, _ := tt.Find(l); txt.W < labelWidth(t, l)-0.5 {
				cut = l
				break
			}
		}
		if cut == "" {
			t.Fatalf("fill=%v: no label is cut at 280: the test no longer exercises the tooltip", fill)
		}
		a, _ := tt.Access(cut)
		kittest.Hover(tt, a.Bounds)
		tt.Advance(2 * time.Second)
		tt.Frame()
		n := 0
		for _, b := range tt.AccessAll() {
			if b.Name == cut && b.Role != ui.RoleRadio && b.Bounds.Y > a.Bounds.Y+a.Bounds.H {
				n++ // the tooltip is drawn below the option
			}
		}
		if n == 0 {
			t.Errorf("fill=%v: hovering the cut label %q shows no tooltip", fill, cut)
		}
	}
}

// The tight padding stage: when the labels do not fit with the normal padding but do with the tight one, the plan takes the tight
// padding and gives each option the width its label needs; when they fit at the normal padding it keeps it.
func TestSegmentedPlanStages(t *testing.T) {
	var plans = map[float32]segPlan{}
	for _, w := range []float32{400, 288, 256, 200, 120} {
		w := w
		tt := kittest.New(t, func(c *ui.Context) {
			p := SegmentedProps{Fill: true, Options: []SegmentedOption{{Label: "Transfert direct"}, {Label: "Transfert supervisé"}}}
			plans[w] = segmentedPlan(c, &p, w)
		}, kittest.Options{W: 400, H: 100})
		kittest.Settle(tt)
	}
	if p := plans[400]; p.padX != tokens.SegmentedPadX || p.widths != nil || p.cut {
		t.Errorf("400: %+v, want the default", p)
	}
	if p := plans[288]; p.padX != tokens.SegmentedPadX || p.widths == nil {
		t.Errorf("288: %+v, want normal padding with explicit widths (equal shares are too small for the long label)", p)
	}
	if p := plans[256]; p.padX != tokens.SegmentedPadXTight || p.widths == nil || p.cut {
		t.Errorf("256: %+v, want the tight padding with every label whole", p)
	}
	if p := plans[120]; p.padX != tokens.SegmentedPadXTight || !p.cut {
		t.Errorf("120: %+v, want tight padding and cut labels", p)
	}
}

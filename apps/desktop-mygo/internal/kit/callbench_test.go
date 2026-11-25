package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
)

// callList is what a screen builds every frame while a duration ticks: the
// focused card, the bar, and a list of four calls. The strings are prepared
// once, as the presentation layer hands them over.
type callList struct {
	rows  [4]CallRowProps
	card  CallCardProps
	bar   CallBarProps
	open  bool
	ticks [4]string
}

func newCallList() *callList {
	l := &callList{}
	l.card = frCard()
	l.bar = frBar()
	names := [4]string{"Alice Martin", "Bob Durand", "Carl Dupont", "Anne-Sophie de la Fontaine-Beauregard"}
	tones := [4]CallStatus{
		{Tone: ToneLive, Icon: IconPhoneCall, Text: "Connecté"},
		{Tone: ToneHeld, Icon: IconPause, Text: "En attente"},
		{Tone: ToneRinging, Glyph: GlyphRinging, Icon: IconPhoneIncoming, Text: "Appel entrant"},
		{Tone: ToneEnded, Icon: IconPhoneOff, Text: "Appel terminé"},
	}
	for i := range l.rows {
		l.rows[i] = CallRowProps{Key: i, Name: names[i], AccessLabel: names[i], Status: tones[i], Duration: "02:14", DurationLabel: "Durée 02:14", Width: 400,
			Primary:   RowAction{Label: "Basculer", Icon: IconArrowRightLeft, AccessLabel: "Basculer"},
			Secondary: RowAction{Icon: IconPhoneOff, AccessLabel: "Raccrocher", Kind: RowActionDanger}}
	}
	l.ticks = [4]string{"02:14", "02:15", "02:16", "02:17"}
	return l
}

func (l *callList) build(c *ui.Context, env theme.Env, n int) {
	d := l.ticks[n&3]
	l.card.Duration = d
	CallCard(c, l.card)
	l.bar.Duration = d
	CallBar(c, l.bar)
	for i := range l.rows {
		l.rows[i].Duration = d
		l.rows[i].OverflowOpen = nil
		CallRow(c, l.rows[i])
	}
}

// BenchmarkCallListFrame advances the clock a second and runs the frames the
// view asks for: the card, the bar and four rows are rebuilt every time, and the
// ringing row's pulse and the spinner ask for a build per animation frame, so
// one op is many builds. builds/op and allocs/build say what one build costs.
func BenchmarkCallListFrame(b *testing.B) {
	l := newCallList()
	n, builds := 0, 0
	tt := stretchView(b, kittest.Options{W: 480, H: 1500}, func(c *ui.Context, env theme.Env) {
		builds++
		l.build(c, env, n)
	})
	builds = 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n++
		tt.Advance(time.Second)
		tt.Frame()
	}
	b.StopTimer()
	b.ReportMetric(float64(builds)/float64(b.N), "builds/op")
}

// BenchmarkCallListOneBuild builds the same screen once per op, with the
// ringing pulse switched off (reduced motion) and the clock still: the cost of
// one build of the hot path, with the duration text changing at each op.
func BenchmarkCallListOneBuild(b *testing.B) {
	l := newCallList()
	n, builds := 0, 0
	tt := stretchView(b, kittest.Options{W: 480, H: 1500, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		builds++
		l.build(c, env, n)
	})
	builds = 0
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		n++
		tt.Frame()
	}
	b.StopTimer()
	b.ReportMetric(float64(builds)/float64(b.N), "builds/op")
}

// BenchmarkEmptyFrame is the cost of the harness itself (the same window with
// nothing in it), to read the two above against.
func BenchmarkEmptyFrame(b *testing.B) {
	tt := stretchView(b, kittest.Options{W: 480, H: 700}, func(c *ui.Context, env theme.Env) {})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tt.Advance(time.Second)
		tt.Frame()
	}
}

// TestCallListBuildAllocationBudget guards the hot path: one build of the card,
// the bar and four rows with a changing duration, measured per build of the view
// (the Tester also lays out and rasterises, which is MyGo's cost, not the kit's:
// see BenchmarkEmptyFrame). The budget is loose; it catches a formatting or a
// per-frame map creeping into a component.
func TestCallListBuildAllocationBudget(t *testing.T) {
	l := newCallList()
	n, builds := 0, 0
	tt := stretchView(t, kittest.Options{W: 480, H: 1500, ReduceMotion: true}, func(c *ui.Context, env theme.Env) {
		builds++
		l.build(c, env, n)
	})
	builds = 0
	runs := 20
	allocs := testing.AllocsPerRun(runs, func() {
		n++
		tt.Frame()
	})
	perBuild := allocs * float64(runs+1) / float64(max(builds, 1))
	t.Logf("%d builds for %d frames; %.0f allocations per frame, %.0f per build (card + bar + 4 rows)", builds, runs+1, allocs, perBuild)
	if perBuild > 400 {
		t.Errorf("%.0f allocations per build: the hot path regressed", perBuild)
	}
}

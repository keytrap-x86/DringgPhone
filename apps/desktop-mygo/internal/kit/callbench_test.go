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

// TestRingingPulseDoesNotRebuildTheView: the pulse of the incoming card, of
// the avatar and of the ringing glyph is painted (Painter.AnimationFrame), so a
// ringing call costs the build count of an idle window, not one per frame.
func TestRingingPulseDoesNotRebuildTheView(t *testing.T) {
	count := func(motion bool, body func(c *ui.Context, env theme.Env)) int {
		builds := 0
		tt := stretchView(t, kittest.Options{W: 480, H: 800, ReduceMotion: !motion}, func(c *ui.Context, env theme.Env) {
			builds++
			body(c, env)
		})
		tt.Frame()
		builds = 0
		tt.Advance(time.Second) // runs the frames the window asks for: painted ones do not build
		return builds
	}
	card := func(v IncomingVariant) func(c *ui.Context, env theme.Env) {
		return func(c *ui.Context, env theme.Env) {
			IncomingCallCard(c, IncomingCallProps{Variant: v, Label: "Appel entrant", Name: "Bob Durand", Address: "+33 4 56 78 90 12",
				AnswerLabel: "Répondre", DeclineLabel: "Refuser"})
			CallRow(c, CallRowProps{Name: "Carl", Status: CallStatus{Tone: ToneRinging, Glyph: GlyphRinging, Icon: IconPhoneIncoming, Text: "Appel entrant"}, Width: 400})
		}
	}
	idle := count(false, card(IncomingSurface))
	for _, v := range []IncomingVariant{IncomingSurface, IncomingBanner, IncomingPopup} {
		moving := count(true, card(v))
		t.Logf("variant %d: %d builds in a simulated second with motion, %d without", v, moving, idle)
		if moving > idle+1 {
			t.Errorf("variant %d: the pulse rebuilds the view: %d builds a second, idle %d", v, moving, idle)
		}
	}
}

// The measurement above must be able to fail: an element driven by Loop (the old
// pulse) rebuilds the view on every animation frame under the same measurement.
func TestPulseMeasurementHasAPositiveControl(t *testing.T) {
	builds := 0
	tt := stretchView(t, kittest.Options{W: 200, H: 200}, func(c *ui.Context, env theme.Env) {
		builds++
		e := ui.Box(c.Key("loop")).Size(20, 20)
		e.Opacity(0.5 + 0.5*e.Loop("pulse", time.Second, ui.Linear))
	})
	tt.Frame()
	builds = 0
	tt.Advance(time.Second)
	if builds < 20 {
		t.Errorf("a Loop-driven element built the view %d times in a simulated second: the measurement cannot tell a rebuilding pulse from a painted one", builds)
	}
	t.Logf("positive control: %d builds a second for a Loop-driven element", builds)
}

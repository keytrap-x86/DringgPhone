package kit

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func near32(a, b, tol float32) bool { return float32(math.Abs(float64(a-b))) <= tol }

// ---- the pure parts ----

func TestVoiceTargetGatesAndMapsLinearly(t *testing.T) {
	nan := float32(math.NaN())
	for _, raw := range []float32{0, 0.05, 0.15, tokens.VoiceGate, -1, nan} {
		if got := VoiceTarget(raw); got != 0 {
			t.Errorf("VoiceTarget(%v) = %v, want 0 (gate %v)", raw, got, tokens.VoiceGate)
		}
	}
	if got := VoiceTarget(tokens.VoiceGate + 0.01); got <= 0 {
		t.Errorf("a level above the gate is speech, got %v", got)
	}
	mid := (tokens.VoiceGate + tokens.VoiceFull) / 2
	if got := VoiceTarget(mid); !near32(got, 0.5, 1e-5) {
		t.Errorf("halfway between the gate and full = %v, want 0.5", got)
	}
	prev := float32(0)
	for raw := tokens.VoiceGate + 0.01; raw <= 1; raw += 0.02 {
		v := VoiceTarget(raw)
		if v < prev || v > 1 || v <= 0 {
			t.Fatalf("VoiceTarget(%v) = %v: not monotonic in (0,1] (previous %v)", raw, v, prev)
		}
		prev = v
	}
	for _, raw := range []float32{tokens.VoiceFull, 1, 7} {
		if got := VoiceTarget(raw); got != 1 {
			t.Errorf("VoiceTarget(%v) = %v, want 1", raw, got)
		}
	}
	// ordinary speech (0.4 to 0.7 of the logarithmic scale) shows clearly, hiss (below 0.15) not at all
	if got := VoiceTarget(0.4); got < 0.4 {
		t.Errorf("a level of 0.4 gives only %v", got)
	}
}

func TestVoiceSmoothAttackReleaseSnap(t *testing.T) {
	// one frame: fast attack, slow release
	if got := VoiceSmooth(0, 1, 1); !near32(got, tokens.VoiceAttack, 1e-6) {
		t.Errorf("attack step = %v, want %v", got, tokens.VoiceAttack)
	}
	if got := VoiceSmooth(1, 0, 1); !near32(got, 1-tokens.VoiceRelease, 1e-6) {
		t.Errorf("release step = %v, want %v", got, 1-tokens.VoiceRelease)
	}
	// snap to zero below 0.004
	if got := VoiceSmooth(0.0042, 0, 1); got != 0 {
		t.Errorf("a level below the snap threshold must be 0, got %v", got)
	}
	// it reaches 0 in finite time
	s, n := float32(1), 0
	for s > 0 && n < 200 {
		s = VoiceSmooth(s, 0, 1)
		n++
	}
	if s != 0 || n == 200 {
		t.Errorf("the level did not decay to 0 (%v after %d frames)", s, n)
	}
	// frame-time independence: 6 frames at once equals 6 single frames, and 2 x 3 equals 6
	a := float32(0.2)
	for i := 0; i < 6; i++ {
		a = VoiceSmooth(a, 0.9, 1)
	}
	b := VoiceSmooth(0.2, 0.9, 6)
	c := VoiceSmooth(VoiceSmooth(0.2, 0.9, 3), 0.9, 3)
	if !near32(a, b, 1e-4) || !near32(a, c, 1e-4) {
		t.Errorf("not frame-time independent: 6 x 1 = %v, 1 x 6 = %v, 2 x 3 = %v", a, b, c)
	}
}

func TestBlobRadiusMatchesTheSpec(t *testing.T) {
	r := float32(36)
	// level 0: just r + 1 on both layers, at every angle and time
	for _, b := range []float64{0, 1, 2.5} {
		for layer := 0; layer < 2; layer++ {
			if got := BlobRadius(r, 0, layer, b, 3.7, 1); got != r+1 {
				t.Errorf("layer %d at level 0 = %v, want %v", layer, got, r+1)
			}
		}
	}
	// the spec's formula at b = 0.7, t = 1.3, layer 1, lvl 0.5
	b, tm, lvl := 0.7, 1.3, float32(0.5)
	w := math.Sin(3*b+tm*3.1)*0.5 + math.Sin(5*b-tm*2.3)*0.3 + math.Sin(2*b+tm*1.3+2)*0.2
	want := r + 1 + lvl*r*0.30*float32(0.6+0.4*w)
	if got := BlobRadius(r, lvl, 1, b, tm, 1); !near32(got, want, 1e-4) {
		t.Errorf("layer 1 = %v, want %v", got, want)
	}
	// the wobble stays inside the reach of the style: 0.2 .. 1.0 of the full growth
	for i := 0; i < 360; i++ {
		got := BlobRadius(r, 1, 0, float64(i)*math.Pi/180, 2.2, 1)
		if got < r+1+r*0.52*0.2-1e-3 || got > r+1+r*0.52+1e-3 {
			t.Fatalf("layer 0 at %d degrees = %v outside [%v, %v]", i, got, r+1+r*0.52*0.2, r+1+r*0.52)
		}
	}
	// a smaller scale brings the shape closer to the avatar
	if BlobRadius(r, 1, 0, 0.3, 1, 0.5) >= BlobRadius(r, 1, 0, 0.3, 1, 1) {
		t.Error("a scale below 1 must reduce the reach")
	}
}

func TestHaloAndRippleFormulas(t *testing.T) {
	r := float32(36)
	if got, want := HaloRadius(r, 0.5, 0, 1), r+2+0.5*r*0.6; !near32(got, want, 1e-4) {
		t.Errorf("halo 0 = %v, want %v", got, want)
	}
	if got, want := HaloRadius(r, 0.5, 1, 1), r+1+0.5*r*0.32; !near32(got, want, 1e-4) {
		t.Errorf("halo 1 = %v, want %v", got, want)
	}
	if _, _, ok := RippleRing(r, 0.009, 0, 1); ok {
		t.Error("a ring below 0.01 is skipped")
	}
	for k := 0; k < 3; k++ {
		rad, a, ok := RippleRing(r, 0.5, k, 1)
		wantR := r + 3 + float32(k)*r*0.17 + 0.5*r*0.2
		wantA := float32(1) * (0.8 - float32(k)*0.24) // min(1, 0.5*2.2) = 1
		if !ok || !near32(rad, wantR, 1e-4) || !near32(a, wantA, 1e-4) {
			t.Errorf("ring %d = (%v, %v, %v), want (%v, %v)", k, rad, a, ok, wantR, wantA)
		}
	}
	if _, a, _ := RippleRing(r, 0.2, 0, 1); !near32(a, 0.44*0.8, 1e-4) {
		t.Errorf("alpha at 0.2 = %v, want %v", a, 0.44*0.8)
	}
}

func TestVoiceMeterHistoryRing(t *testing.T) {
	m := NewVoiceMeter()
	for i := 1; i <= tokens.VoiceHistory+3; i++ {
		m.push(float32(i))
	}
	// newest is 19, k frames ago is 19-k, for the 16 the ring keeps
	for n := 0; n < tokens.VoiceHistory; n++ {
		if got, want := m.at(n), float32(tokens.VoiceHistory+3-n); got != want {
			t.Errorf("at(%d) = %v, want %v", n, got, want)
		}
	}
	if m.historyEmpty() {
		t.Error("history is not empty")
	}
}

func TestVoiceMeterAdvanceIsClockDriven(t *testing.T) {
	m := NewVoiceMeter()
	t0 := time.Unix(1000, 0)
	m.Set(0.6)
	// the same instant never advances twice
	m.advance(t0)
	l1 := m.lvl
	m.advance(t0)
	if m.lvl != l1 {
		t.Errorf("a second advance at the same instant moved the level: %v -> %v", l1, m.lvl)
	}
	// a long pause is bounded: at most maxVoiceStep frames
	m.advance(t0.Add(time.Hour))
	if m.lvl > VoiceTarget(0.6)+1e-6 {
		t.Errorf("level %v above its target %v", m.lvl, VoiceTarget(0.6))
	}
	// silence decays to nothing and the meter reports it is idle
	m.Set(0)
	now := t0.Add(time.Hour)
	moving := true
	for i := 0; i < 200 && moving; i++ {
		now = now.Add(time.Second / 30)
		_, moving = m.advance(now)
	}
	if moving || m.lvl != 0 || !m.historyEmpty() {
		t.Errorf("the meter did not come to rest: moving %v level %v", moving, m.lvl)
	}
	// 30 fps and 60 fps decay alike (frame-time independence of the painter state)
	a, b := NewVoiceMeter(), NewVoiceMeter()
	a.Set(0.6)
	b.Set(0.6)
	a.advance(t0)
	b.advance(t0)
	for i := 1; i <= 30; i++ {
		a.advance(t0.Add(time.Duration(i) * time.Second / 30))
	}
	for i := 1; i <= 60; i++ {
		b.advance(t0.Add(time.Duration(i) * time.Second / 60))
	}
	if !near32(a.lvl, b.lvl, 1e-3) {
		t.Errorf("one second at 30 fps = %v, at 60 fps = %v", a.lvl, b.lvl)
	}
}

// styleEdge is the outermost edge (beyond the avatar's edge) of a style at level 1 at the crest of its shape, with scale s.
func styleEdge(style VoiceStyle, r, s float32) float32 {
	switch style {
	case VoiceRipples:
		rad, _, _ := RippleRing(r, 1, tokens.VoiceRipples-1, s)
		return rad - r
	case VoiceHalo:
		return HaloRadius(r, 1, 0, s) - r
	}
	return r + tokens.VoiceBlobBase + r*tokens.VoiceBlobGrow0*s*(tokens.VoiceBlobMin+tokens.VoiceBlobW) - r
}

func TestVoiceReachAndBox(t *testing.T) {
	styles := []VoiceStyle{VoiceBlob, VoiceRipples, VoiceHalo}
	for _, st := range styles {
		if got := VoiceReachScale(st, 72, 0); got != 1 {
			t.Errorf("style %d: no limit keeps the spec numbers, got %v", st, got)
		}
	}
	// capped: each style's outermost edge at level 1 lands exactly at the reach (within 0.5 DIP), never beyond
	for _, c := range []struct{ d, reach float32 }{{tokens.CallCardAvatar, tokens.VoiceReachCard}, {tokens.AvatarLarge, tokens.VoiceReachCompact},
		{tokens.AvatarMedium, tokens.VoiceReachCompact}, {tokens.CallCardAvatar, 24}} {
		for _, st := range styles {
			s := VoiceReachScale(st, c.d, c.reach)
			if s <= 0 || s > 1 {
				t.Fatalf("style %d d=%v reach=%v: scale %v", st, c.d, c.reach, s)
			}
			edge := styleEdge(st, c.d/2, s)
			if s < 1 && !near32(edge, c.reach, 0.5) {
				t.Errorf("style %d d=%v: level-1 extent %v, want the reach %v (scale %v)", st, c.d, edge, c.reach, s)
			}
			if edge > c.reach+1e-3 {
				t.Errorf("style %d d=%v: extent %v beyond the reach %v", st, c.d, edge, c.reach)
			}
		}
	}
	// the blob's wobble never goes beyond the reach either
	s := VoiceReachScale(VoiceBlob, 72, tokens.VoiceReachCard)
	for i := 0; i < 720; i++ {
		for layer := 0; layer < 2; layer++ {
			if got := BlobRadius(36, 1, layer, float64(i)*math.Pi/360, float64(i)/7, s) - 36; got > tokens.VoiceReachCard+1e-3 {
				t.Fatalf("blob layer %d at step %d reaches %v", layer, i, got)
			}
		}
	}
	// room to spare keeps the spec numbers
	if got := VoiceReachScale(VoiceHalo, 32, 100); got != 1 {
		t.Errorf("ample reach: scale %v, want 1", got)
	}
	// no limit: the box is 1.65 x the diameter plus the pad
	if got, want := VoiceBoxSide(72, 0), float32(1.65*72+4); !near32(got, want, 1e-3) {
		t.Errorf("box side %v, want %v", got, want)
	}
	if VoiceBoxSide(72, tokens.VoiceReachCard) >= VoiceBoxSide(72, 0) {
		t.Error("a reach limit must shrink the box")
	}
}

// ---- the painted box ----

type stageRect struct{ r ui.Rect }

func (s *stageRect) Bounds() ui.Rect { return s.r }

// voiceView draws one avatar of the given diameter with the visualizer in a plain window.
func voiceView(t testing.TB, o kittest.Options, d float32, v *VoiceViz, builds *int) (*ui.Tester, *stageRect) {
	t.Helper()
	sr := &stageRect{}
	tt := stretchView(t, o, func(c *ui.Context, env theme.Env) {
		if builds != nil {
			*builds++
		}
		ui.Column(c.Key("pad")).AlignItems(ui.Center).Padding(60).Children(func() {
			stage := ui.Box(c.Key("stage")).Size(d, d).Shrink(0)
			sr.r = stage.Bounds() // of the previous frame
			stage.Children(func() {
				VoiceAvatar(c, env, AvatarProps{Key: "av", Name: "Alice Martin", Size: d}, v)
			})
		})
	})
	return tt, sr
}

// outside counts the pixels around the avatar's disc that differ from the background, in a square twice the box.
func outside(tt *ui.Tester, stage ui.Rect, d float32, bg ui.Color) int {
	img := kittest.ImageOf(tt)
	cx, cy := stage.X+stage.W/2, stage.Y+stage.H/2
	n := 0
	half := d * 1.2
	for y := cy - half; y <= cy+half; y++ {
		for x := cx - half; x <= cx+half; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= (d/2+1)*(d/2+1) {
				continue // the avatar and its edge
			}
			if !kittest.Near(kittest.PixelAt(img, x, y), bg, 2) {
				n++
			}
		}
	}
	return n
}

func surfaceOf(dark bool) ui.Color {
	if dark {
		return tokens.Dark.Surface
	}
	return tokens.Light.Surface
}

func pinned(style VoiceStyle, lvl float32) *VoiceViz {
	m := NewVoiceMeter()
	m.Pin(lvl, 1.25)
	return &VoiceViz{Style: style, Meter: m}
}

func TestVoiceStylesDrawOutsideTheAvatar(t *testing.T) {
	const d = 72
	for _, dark := range []bool{false, true} {
		for _, st := range []struct {
			name  string
			style VoiceStyle
		}{{"blob", VoiceBlob}, {"ripples", VoiceRipples}, {"halo", VoiceHalo}} {
			tt, stage := voiceView(t, kittest.Options{Dark: dark, W: 300, H: 300}, d, pinned(st.style, 0.7), nil)
			tt.Frame()
			if n := outside(tt, stage.Bounds(), d, surfaceOf(dark)); n < 200 {
				t.Errorf("%s dark=%v: only %d pixels drawn around the avatar at level 0.7", st.name, dark, n)
			}
		}
	}
}

func TestVoiceLevelZeroAndOffDrawNothing(t *testing.T) {
	const d = 72
	bg := surfaceOf(false)
	for _, st := range []VoiceStyle{VoiceBlob, VoiceRipples, VoiceHalo} {
		tt, stage := voiceView(t, kittest.Options{W: 300, H: 300}, d, pinned(st, 0), nil)
		tt.Frame()
		if n := outside(tt, stage.Bounds(), d, bg); n != 0 {
			t.Errorf("style %d at level 0 drew %d pixels", st, n)
		}
	}
	tt, stage := voiceView(t, kittest.Options{W: 300, H: 300}, d, pinned(VoiceOff, 0.9), nil)
	tt.Frame()
	if n := outside(tt, stage.Bounds(), d, bg); n != 0 {
		t.Errorf("Off drew %d pixels", n)
	}
	tt, stage = voiceView(t, kittest.Options{W: 300, H: 300}, d, nil, nil)
	tt.Frame()
	if n := outside(tt, stage.Bounds(), d, bg); n != 0 {
		t.Errorf("no visualizer drew %d pixels", n)
	}
}

func TestVoiceReducedMotionDrawsAStillRingWhileSpeaking(t *testing.T) {
	const d = 72
	bg := surfaceOf(false)
	// speaking (a raw level above the gate, live meter): a ring of PulseStaticWidth at PulseStaticGap
	m := NewVoiceMeter()
	m.Set(0.5)
	tt, stage := voiceView(t, kittest.Options{ReduceMotion: true, W: 300, H: 300}, d, &VoiceViz{Style: VoiceBlob, Meter: m}, nil)
	kittest.Settle(tt)
	n := outside(tt, stage.Bounds(), d, bg)
	if n < 100 {
		t.Fatalf("no still ring while speaking: %d pixels", n)
	}
	// the ring is 2 DIPs wide: a thin band, not the animated shape (the blob at 0.7 paints several times more)
	tb, sb := voiceView(t, kittest.Options{W: 300, H: 300}, d, pinned(VoiceBlob, 0.7), nil)
	tb.Frame()
	if big := outside(tb, sb.Bounds(), d, bg); n >= big {
		t.Errorf("the still ring (%d pixels) is not thinner than the animated blob (%d)", n, big)
	}
	// silence: after the hold it disappears
	m.Set(0)
	kittest.Settle(tt, time.Second)
	if n := outside(tt, stage.Bounds(), d, bg); n != 0 {
		t.Errorf("the ring stays %d pixels after the remote went silent", n)
	}
	// it does not move: two frames a second apart paint the same ring
	m.Set(0.5)
	kittest.Settle(tt)
	a := outside(tt, stage.Bounds(), d, bg)
	kittest.Settle(tt, 700*time.Millisecond)
	m.Set(0.4)
	if b := outside(tt, stage.Bounds(), d, bg); a != b {
		t.Errorf("the still ring changed between frames: %d -> %d", a, b)
	}
}

func TestVoiceLayoutIsTheSameOnOffAndSilent(t *testing.T) {
	const d = 72
	bounds := func(v *VoiceViz) (ui.Rect, ui.Rect) {
		var card CallCardResult
		tt := stretchView(t, kittest.Options{W: 360, H: 500}, func(c *ui.Context, env theme.Env) {
			p := frCard()
			p.Voice = v
			card = CallCard(c, p)
		})
		tt.Frame()
		tt.Frame()
		name, _ := tt.AccessByRole(ui.RoleHeading, "")
		return card.Rect, name.Bounds
	}
	baseCard, baseName := bounds(nil)
	if baseCard.H == 0 {
		t.Fatal("the card has no height")
	}
	for _, v := range []*VoiceViz{pinned(VoiceBlob, 0.8), pinned(VoiceBlob, 0), pinned(VoiceRipples, 0.8), pinned(VoiceHalo, 0.8), {Style: VoiceOff, Meter: NewVoiceMeter()}} {
		c, n := bounds(v)
		if c != baseCard || n != baseName {
			t.Errorf("style %d level %v: the layout moved: card %v name %v, without: %v %v", v.Style, v.Meter.Level(), c, n, baseCard, baseName)
		}
	}
	_ = d
}

// A visualizer in the 72 DIP card never leaves the card: its box (with the reach limit of the card) stays inside the card's padding
// and the gap above the name.
func TestVoiceBoxStaysInsideTheCard(t *testing.T) {
	v := pinned(VoiceHalo, 1)
	v.Reach = tokens.VoiceReachCard
	var card CallCardResult
	tt := stretchView(t, kittest.Options{W: 360, H: 500}, func(c *ui.Context, env theme.Env) {
		p := frCard()
		p.Voice = v
		card = CallCard(c, p)
	})
	tt.Frame()
	tt.Frame()
	side := VoiceBoxSide(tokens.CallCardAvatar, tokens.VoiceReachCard)
	reach := (side - tokens.CallCardAvatar) / 2
	if reach > tokens.CallCardPad+tokens.CallCardAvatarAbove {
		t.Errorf("the box reaches %v DIPs beyond the avatar, the card leaves only %v above it", reach, tokens.CallCardPad+tokens.CallCardAvatarAbove)
	}
	name, _ := tt.AccessByRole(ui.RoleHeading, "")
	if name.Bounds.Y == 0 || card.Rect.W == 0 {
		t.Fatal("card or name not laid out")
	}
	avatarBottom := card.Rect.Y + tokens.CallCardPad + tokens.CallCardAvatarAbove + tokens.CallCardAvatar
	if gap := name.Bounds.Y - avatarBottom; reach > gap {
		t.Errorf("the box (%v) reaches into the name (gap %v)", reach, gap)
	}
}

// ---- cost: painted, not built ----

// paintsAndBuilds runs a simulated second with the meter at the given raw level and returns how often the painter ran and
// the view was built.
func paintsAndBuilds(t *testing.T, o kittest.Options, style VoiceStyle, raw float32) (paints, builds int) {
	t.Helper()
	m := NewVoiceMeter()
	m.Set(raw)
	n := 0
	tt, _ := voiceView(t, o, 72, &VoiceViz{Style: style, Meter: m}, &n)
	tt.Frame()
	tt.Advance(500 * time.Millisecond) // lets the level rise (or the first idle check pass)
	tt.Frame()
	p0, b0 := m.Paints(), n
	tt.Advance(time.Second)
	return m.Paints() - p0, n - b0
}

func TestVoicePaintRateSpeakingAndSilent(t *testing.T) {
	for _, st := range []VoiceStyle{VoiceBlob, VoiceRipples, VoiceHalo} {
		speaking, bs := paintsAndBuilds(t, kittest.Options{W: 300, H: 300}, st, 0.6)
		silent, bq := paintsAndBuilds(t, kittest.Options{W: 300, H: 300}, st, 0)
		t.Logf("style %d: %d paints / %d builds a simulated second speaking, %d / %d silent", st, speaking, bs, silent, bq)
		// The Tester has no display rate, so MyGo's pacing of AnimationFrameRate(30) to 30 a second is not applied here: it
		// repaints at each of its 60 refreshes. What this proves is "painting continues while speaking, never builds".
		if speaking < 25 {
			t.Errorf("style %d: speaking paints only %d times a second", st, speaking)
		}
		if silent > 12 || silent < 1 {
			t.Errorf("style %d: silent paints %d times a second, want about 10 (the idle check)", st, silent)
		}
		if bs != 0 || bq != 0 {
			t.Errorf("style %d: the visualizer rebuilt the view (%d speaking, %d silent)", st, bs, bq)
		}
	}
}

// Speech after silence is noticed by the idle check without anything rebuilding the view: the first sound shows within a few
// idle periods.
func TestVoiceWakesUpWhenSpeechResumes(t *testing.T) {
	m := NewVoiceMeter()
	n := 0
	tt, stage := voiceView(t, kittest.Options{W: 300, H: 300}, 72, &VoiceViz{Style: VoiceHalo, Meter: m}, &n)
	kittest.Settle(tt)
	bg := surfaceOf(false)
	if got := outside(tt, stage.Bounds(), 72, bg); got != 0 {
		t.Fatalf("silent but drawing %d pixels", got)
	}
	built := n
	m.Set(0.7)
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if got := outside(tt, stage.Bounds(), 72, bg); got < 100 {
		t.Errorf("speech resumed but only %d pixels are drawn after 400 ms", got)
	}
	_ = built
	// and back to silence: the painted frames stop (paints per second fall to the idle check)
	m.Set(0)
	tt.Advance(2 * time.Second)
	tt.Frame()
	if got := outside(tt, stage.Bounds(), 72, bg); got != 0 {
		t.Errorf("silence for 2 s but %d pixels remain", got)
	}
	p0 := m.Paints()
	tt.Advance(time.Second)
	if got := m.Paints() - p0; got > 12 {
		t.Errorf("silent again but painting %d times a second", got)
	}
}

// The measurement of TestRingingPulseDoesNotRebuildTheView, for an active call with the visualizer: with the remote speaking
// the card is built as often as without a visualizer.
func TestVoiceVisualizerDoesNotRebuildTheCard(t *testing.T) {
	count := func(v *VoiceViz) int {
		builds := 0
		tt := stretchView(t, kittest.Options{W: 400, H: 700}, func(c *ui.Context, env theme.Env) {
			builds++
			p := frCard()
			p.Voice = v
			CallCard(c, p)
		})
		tt.Frame()
		tt.Advance(500 * time.Millisecond)
		builds = 0
		tt.Advance(time.Second)
		return builds
	}
	without := count(nil)
	m := NewVoiceMeter()
	m.Set(0.7)
	with := count(&VoiceViz{Style: VoiceBlob, Meter: m})
	t.Logf("builds in a simulated second: %d without a visualizer, %d with the remote speaking (%d paints)", without, with, m.Paints())
	if with > without {
		t.Errorf("the visualizer adds builds: %d against %d", with, without)
	}
	if m.Paints() < 25 {
		t.Errorf("the measurement is vacuous: the visualizer painted only %d times", m.Paints())
	}
}

// ---- pictures for a look (DRINGGPHONE_SNAPSHOTS; nothing is written without it) ----

func TestVoiceSnapshots(t *testing.T) {
	styles := []struct {
		name  string
		style VoiceStyle
	}{{"blob", VoiceBlob}, {"ripples", VoiceRipples}, {"halo", VoiceHalo}, {"off", VoiceOff}}
	for _, dark := range []bool{false, true} {
		scheme := "light"
		if dark {
			scheme = "dark"
		}
		for _, st := range styles {
			// the focused call card, 72 DIP avatar
			tt := stretchView(t, kittest.Options{W: 360, H: 540, Dark: dark}, func(c *ui.Context, env theme.Env) {
				p := frCard()
				p.Voice = pinned(st.style, 0.7)
				p.Voice.Reach = tokens.VoiceReachCard
				CallCard(c, p)
			})
			tt.Frame()
			kittest.Snapshot(t, tt, "voice-card-"+st.name+"-"+scheme)
			// the compact surface's avatars, 48 and 32 DIP
			tc := stretchView(t, kittest.Options{W: 200, H: 120, Dark: dark}, func(c *ui.Context, env theme.Env) {
				ui.Row(c.Key("row")).Gap(40).AlignItems(ui.Center).Padding(16).Children(func() {
					for _, d := range []float32{tokens.AvatarLarge, tokens.AvatarMedium} {
						v := pinned(st.style, 0.7)
						v.Reach = tokens.VoiceReachCompact
						VoiceAvatar(c, env, AvatarProps{Key: d, Name: "Bob Durand", Size: d}, v)
					}
				})
			})
			tc.Frame()
			kittest.Snapshot(t, tc, "voice-compact-"+st.name+"-"+scheme)
		}
	}
}

// The avatar is on top: inside its disc nothing of the visualizer shows (an absolutely positioned box would paint above it
// without the z-order).
func TestVoiceAvatarIsAboveTheVisualizer(t *testing.T) {
	const d = 72
	for _, st := range []VoiceStyle{VoiceBlob, VoiceRipples, VoiceHalo} {
		plain, sp := voiceView(t, kittest.Options{W: 300, H: 300}, d, nil, nil)
		plain.Frame()
		with, sw := voiceView(t, kittest.Options{W: 300, H: 300}, d, pinned(st, 0.9), nil)
		with.Frame()
		ip, iw := kittest.ImageOf(plain), kittest.ImageOf(with)
		cx, cy := sp.Bounds().X+d/2, sp.Bounds().Y+d/2
		if sw.Bounds() != sp.Bounds() {
			t.Fatalf("the avatar moved: %v -> %v", sp.Bounds(), sw.Bounds())
		}
		for _, off := range [][2]float32{{-0.8, 0}, {0.8, 0}, {0, -0.8}, {0, 0.8}, {0.55, 0.55}} {
			x, y := cx+off[0]*d/2, cy+off[1]*d/2
			if a, b := kittest.PixelAt(ip, x, y), kittest.PixelAt(iw, x, y); !kittest.Near(a, b, 1) {
				t.Errorf("style %d: the avatar at (%v,%v) is %v with the visualizer, %v without", st, x, y, b, a)
			}
		}
	}
}

// At full level the visualizer in the 72 DIP card paints nothing inside the name's box, the card's border or above its padding: the
// picture of the card with it differs from the picture without it only around the avatar.
func TestVoiceDoesNotTouchTheNameOrTheCardEdge(t *testing.T) {
	render := func(v *VoiceViz) (*ui.Tester, CallCardResult, ui.AccessInfo, ui.Rect) {
		var card CallCardResult
		var av ui.Rect
		tt := stretchView(t, kittest.Options{W: 360, H: 500}, func(c *ui.Context, env theme.Env) {
			p := frCard()
			p.Voice = v
			card = CallCard(c, p)
		})
		tt.Frame()
		tt.Frame()
		name, _ := tt.AccessByRole(ui.RoleHeading, "")
		av = ui.Rect{X: card.Rect.X + card.Rect.W/2 - tokens.CallCardAvatar/2, Y: card.Rect.Y + tokens.BorderWidth + tokens.CallCardPad + tokens.CallCardAvatarAbove, W: tokens.CallCardAvatar, H: tokens.CallCardAvatar}
		return tt, card, name, av
	}
	base, card, name, av := render(nil)
	ib := kittest.ImageOf(base)
	for _, st := range []VoiceStyle{VoiceHalo, VoiceBlob, VoiceRipples} {
		v := pinned(st, 1)
		v.Reach = tokens.VoiceReachCard
		tt, _, _, _ := render(v)
		iv := kittest.ImageOf(tt)
		changed := 0
		for y := card.Rect.Y; y < card.Rect.Y+card.Rect.H; y++ {
			for x := card.Rect.X - 4; x < card.Rect.X+card.Rect.W+4; x++ {
				if kittest.Near(kittest.PixelAt(ib, x, y), kittest.PixelAt(iv, x, y), 1) {
					continue
				}
				changed++
				inName := x >= name.Bounds.X && x <= name.Bounds.X+name.Bounds.W && y >= name.Bounds.Y && y <= name.Bounds.Y+name.Bounds.H
				if inName {
					t.Fatalf("style %d paints on the name at (%v,%v)", st, x, y)
				}
				if y < card.Rect.Y+tokens.BorderWidth || x < card.Rect.X+tokens.BorderWidth || x > card.Rect.X+card.Rect.W-tokens.BorderWidth {
					t.Fatalf("style %d paints on the card's border or outside it at (%v,%v)", st, x, y)
				}
				if x < av.X-tokens.VoiceReachCard-1 || x > av.X+av.W+tokens.VoiceReachCard+1 || y < av.Y-tokens.VoiceReachCard-1 || y > av.Y+av.H+tokens.VoiceReachCard+1 {
					t.Fatalf("style %d paints far from the avatar at (%v,%v)", st, x, y)
				}
			}
		}
		if changed < 200 {
			t.Errorf("style %d changed only %d pixels: the check is vacuous", st, changed)
		}
	}
}

// The card reserves the room of the visualizer whatever the call and the setting do: its height and the name's box are identical
// with the visualizer on and loud, on and silent, switched off (the style Off and no visualizer at all) and for a held call.
func TestCallCardHeightNeverDependsOnTheVisualizer(t *testing.T) {
	measure := func(mod func(p *CallCardProps)) (float32, ui.Rect) {
		var card CallCardResult
		tt := stretchView(t, kittest.Options{W: 360, H: 600}, func(c *ui.Context, env theme.Env) {
			p := frCard()
			mod(&p)
			card = CallCard(c, p)
		})
		tt.Frame()
		tt.Frame()
		name, _ := tt.AccessByRole(ui.RoleHeading, "")
		return card.Rect.H, name.Bounds
	}
	h0, n0 := measure(func(p *CallCardProps) {})
	t.Logf("card height %v DIP (room for a reach of %v: %v above, %v below the avatar)", h0, tokens.VoiceReachCard, tokens.CallCardAvatarAbove, tokens.CallCardAvatarBelow)
	cases := map[string]func(p *CallCardProps){
		"loud":     func(p *CallCardProps) { p.Voice = pinned(VoiceBlob, 1); p.Voice.Reach = tokens.VoiceReachCard },
		"silent":   func(p *CallCardProps) { p.Voice = pinned(VoiceRipples, 0); p.Voice.Reach = tokens.VoiceReachCard },
		"off":      func(p *CallCardProps) { p.Voice = &VoiceViz{Style: VoiceOff, Meter: NewVoiceMeter()} },
		"held":     func(p *CallCardProps) { p.Held = true },
		"held+viz": func(p *CallCardProps) { p.Held = true; p.Voice = pinned(VoiceHalo, 0.5) },
	}
	for name, mod := range cases {
		if h, n := measure(mod); h != h0 || n != n0 {
			t.Errorf("%s: height %v, name %v; without a visualizer %v, %v", name, h, n, h0, n0)
		}
	}
}

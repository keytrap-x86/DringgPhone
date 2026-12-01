package kit

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// VoiceStyle is how the voice visualizer behind a call's avatar draws the remote party's loudness (docs/ui-spec.md 10).
// The zero value is the default, the living blob.
type VoiceStyle uint8

const (
	// VoiceBlob is two soft, wobbling shapes (the default).
	VoiceBlob VoiceStyle = iota
	// VoiceRipples is three rings that follow the level with a delay.
	VoiceRipples
	// VoiceHalo is two plain discs that grow with the level.
	VoiceHalo
	// VoiceOff draws nothing (the caller then passes no visualizer at all).
	VoiceOff
)

// voiceFrames is the clock of the smoothing: its steps are tuned for tokens.PulseFrameRate frames a second.
const voiceFrames = float64(tokens.PulseFrameRate)

// maxVoiceStep bounds what one paint may advance (frames at PulseFrameRate): a paint after a long pause (a hidden window,
// the first one after the idle wait) takes a few steps, never a jump through the whole history.
const maxVoiceStep = 6

// VoiceTarget is the mapped level of a raw 0..1 reading of the core (already logarithmic): 0 up to tokens.VoiceGate (hiss),
// 1 from tokens.VoiceFull, linear between. NaN, negative and out of range readings are safe.
func VoiceTarget(raw float32) float32 {
	if !(raw > tokens.VoiceGate) { // false for NaN too
		return 0
	}
	return min((raw-tokens.VoiceGate)/(tokens.VoiceFull-tokens.VoiceGate), 1)
}

// VoiceSmooth moves the smoothed level s toward target by `frames` frames at tokens.PulseFrameRate: fast attack and slow
// release (s += (target-s) * k, k = tokens.VoiceAttack up, tokens.VoiceRelease down), frame-time independent
// (k becomes 1-(1-k)^frames), and 0 once it is below tokens.VoiceSnapZero.
func VoiceSmooth(s, target, frames float32) float32 {
	k := tokens.VoiceRelease
	if target > s {
		k = tokens.VoiceAttack
	}
	if frames != 1 {
		k = 1 - float32(math.Pow(float64(1-k), float64(frames)))
	}
	s += (target - s) * k
	if s < tokens.VoiceSnapZero {
		return 0
	}
	return s
}

// voiceExtent is the fixed part and the amplitude of the outermost edge of a style at level 1, for an avatar of radius r:
// edge = fixed + scale*amp (the blob at the crest of its wobble, the ripples' last ring, the halo's outer disc).
func voiceExtent(style VoiceStyle, r float32) (fixed, amp float32) {
	switch style {
	case VoiceRipples:
		return tokens.VoiceRippleBase, r * (float32(tokens.VoiceRipples-1)*tokens.VoiceRippleStep + tokens.VoiceRippleGrow)
	case VoiceHalo:
		return tokens.VoiceHaloBase0, r * tokens.VoiceHaloGrow0
	}
	return tokens.VoiceBlobBase, r * tokens.VoiceBlobGrow0 * (tokens.VoiceBlobMin + tokens.VoiceBlobW)
}

// VoiceReachScale is the factor (at most 1) the amplitude of a style gets so that, at level 1, its outermost edge lands exactly
// `reach` DIPs beyond the edge of an avatar of the given diameter (never beyond): each style fills the reach it is given. With no
// limit, or room to spare, the spec's numbers stay (1). The rings are stroked inside their radius, so the edge is the radius.
func VoiceReachScale(style VoiceStyle, diameter, reach float32) float32 {
	if reach <= 0 || diameter <= 0 || style == VoiceOff {
		return 1
	}
	fixed, amp := voiceExtent(style, diameter/2)
	return min(1, max(0, reach-fixed)/amp)
}

// BlobRadius is the radius of layer 0 or 1 of the living blob at angle b (radians) and time t (seconds) for an avatar of radius
// r and a smoothed level lvl; scale is VoiceReachScale. The wobble w mixes three sines (spec: 3b, 5b, 2b).
func BlobRadius(r, lvl float32, layer int, b, t float64, scale float32) float32 {
	l := float64(layer)
	w := math.Sin(3*b+t*(2.1+l))*0.5 + math.Sin(5*b-t*(3.3-l))*0.3 + math.Sin(2*b+t*1.3+l*2)*0.2
	grow := tokens.VoiceBlobGrow0
	if layer == 1 {
		grow = tokens.VoiceBlobGrow1
	}
	return r + tokens.VoiceBlobBase + lvl*r*grow*scale*(tokens.VoiceBlobMin+tokens.VoiceBlobW*float32(w))
}

// HaloRadius is the radius of disc 0 or 1 of the soft halo.
func HaloRadius(r, lvl float32, disc int, scale float32) float32 {
	if disc == 1 {
		return r + tokens.VoiceHaloBase1 + lvl*r*tokens.VoiceHaloGrow1*scale
	}
	return r + tokens.VoiceHaloBase0 + lvl*r*tokens.VoiceHaloGrow0*scale
}

// RippleRing is the radius and alpha of ring k (0..2) of the voice ripples driven by the delayed level h; ok is false for
// a ring that is not drawn (h below tokens.VoiceRippleMin).
func RippleRing(r, h float32, k int, scale float32) (radius, alpha float32, ok bool) {
	if h < tokens.VoiceRippleMin {
		return 0, 0, false
	}
	radius = r + tokens.VoiceRippleBase + float32(k)*r*tokens.VoiceRippleStep*scale + h*r*tokens.VoiceRippleGrow*scale
	alpha = min(1, h*tokens.VoiceRippleAlphaGain) * (tokens.VoiceRippleAlpha - float32(k)*tokens.VoiceRippleAlphaFall)
	return radius, alpha, true
}

// VoiceMeter carries the level of one call's remote voice from its poller to the painter, and the painter's own state.
//
// Concurrency: Set and Raw (the raw reading) are atomic and may be called from any goroutine, so the poller never touches
// the UI. Everything else belongs to the painter, which runs on the UI thread: the smoothed level, the history of the
// ripples, the time of the last frame and the reusable blob path (nothing is allocated per frame). One meter belongs to
// one visualizer box at a time.
type VoiceMeter struct {
	raw atomic.Uint32 // math.Float32bits of the last raw reading
	// born and painted (UnixNano of the wall clock) say whether anyone looks: the painter stamps every paint, so a poller can stop
	// reading while the window is minimized, occluded or scrolled away (MyGo then paints nothing).
	born, painted atomic.Int64

	// painter state (UI thread only)
	lvl     float32
	last    time.Time // time of the last advance; zero while idle
	epoch   time.Time // t of the wobble counts from here
	acc     float32   // frames not yet written to the history
	hist    [tokens.VoiceHistory]float32
	head    int // hist[head] is the newest sample
	holdTo  time.Time
	path    ui.Path
	paints  int // how many times the painter ran (tests)
	pinned  bool
	pinLvl  float32
	pinTime float64
}

// NewVoiceMeter returns a meter at level 0.
func NewVoiceMeter() *VoiceMeter {
	m := &VoiceMeter{}
	m.born.Store(time.Now().UnixNano())
	return m
}

// Touch records a paint of the visualizer (the painter does it on every paint; tests may).
func (m *VoiceMeter) Touch() { m.painted.Store(time.Now().UnixNano()) }

// Visible reports whether the visualizer was painted within d, or the meter is younger than d (it has had no chance yet). Any
// goroutine. A hidden window paints nothing, so the poller of a meter that is not visible has nothing to feed.
func (m *VoiceMeter) Visible(d time.Duration) bool {
	last := max(m.painted.Load(), m.born.Load())
	return time.Since(time.Unix(0, last)) <= d
}

// Set stores the latest raw reading (0..1, linear) of the poller. Any goroutine.
func (m *VoiceMeter) Set(raw float32) { m.raw.Store(math.Float32bits(raw)) }

// Raw is the latest raw reading.
func (m *VoiceMeter) Raw() float32 { return math.Float32frombits(m.raw.Load()) }

// Pin fixes the smoothed level and the animation time (seconds) for tests and renders: the painter draws exactly these,
// advances nothing and asks for no frame. Painter side: call it on the UI thread or before the window runs.
func (m *VoiceMeter) Pin(level float32, t float64) {
	m.pinned, m.pinLvl, m.pinTime = true, level, t
}

// Paints is the number of times the painter ran (for tests).
func (m *VoiceMeter) Paints() int { return m.paints }

// Level is the smoothed level of the last paint.
func (m *VoiceMeter) Level() float32 {
	if m.pinned {
		return m.pinLvl
	}
	return m.lvl
}

// at returns the level n frames ago (0 is the newest).
func (m *VoiceMeter) at(n int) float32 {
	return m.hist[(m.head-n%tokens.VoiceHistory+tokens.VoiceHistory)%tokens.VoiceHistory]
}

func (m *VoiceMeter) push(v float32) {
	m.head = (m.head + 1) % tokens.VoiceHistory
	m.hist[m.head] = v
}

func (m *VoiceMeter) historyEmpty() bool {
	for _, v := range m.hist {
		if v != 0 {
			return false
		}
	}
	return true
}

// advance moves the smoothing and the history to time now toward the gated raw reading, and reports whether the
// visualizer is still moving (a level or a history that is not 0, or speech). It is idempotent for the same instant.
func (m *VoiceMeter) advance(now time.Time) (target float32, moving bool) {
	target = VoiceTarget(m.Raw())
	if m.epoch.IsZero() {
		m.epoch = now
	}
	if m.last.IsZero() {
		if target == 0 && m.lvl == 0 {
			return 0, false // idle and still silent: no state to advance
		}
		m.last = now.Add(-time.Second / time.Duration(voiceFrames)) // the first frame after the idle wait is one step
	}
	frames := float32(now.Sub(m.last).Seconds() * voiceFrames)
	if frames > 0 {
		frames = min(frames, maxVoiceStep)
		m.lvl = VoiceSmooth(m.lvl, target, frames)
		m.last = now
		// the history takes one sample per frame of the 30 fps clock, however often the painter runs
		m.acc += frames
		for m.acc >= 1 {
			m.acc--
			m.push(m.lvl)
		}
	}
	if m.lvl == 0 && target == 0 && m.historyEmpty() {
		m.last, m.acc = time.Time{}, 0 // the next speech starts a clean step
		return target, false
	}
	return target, true
}

// VoiceViz is what a card hands to the avatar it decorates: the style, the meter that carries the level, and the reach
// (DIPs beyond the avatar's edge) the shapes may not exceed in this place; 0 is no limit.
type VoiceViz struct {
	Style VoiceStyle
	Meter *VoiceMeter
	Reach float32
}

// on reports whether anything is to be drawn.
func (v *VoiceViz) on() bool { return v != nil && v.Meter != nil && v.Style != VoiceOff }

// VoiceBoxSide is the side of the painted box of an avatar of the given diameter: large enough for the style with the
// widest reach, VoiceBoxScale times the diameter and tokens.VoiceBoxPad, or exactly the limit where Reach limits it. The box is the
// same for every style and every level, so the layout never depends on them.
func VoiceBoxSide(diameter, reach float32) float32 {
	out := (tokens.VoiceBoxScale-1)*diameter/2 + tokens.VoiceBoxPad/2
	if reach > 0 {
		out = min(out, reach) // the shapes are scaled to end inside it (VoiceReachScale)
	}
	return diameter + 2*out
}

// VoiceAvatar draws an avatar with the voice visualizer behind it. With nothing to draw (v nil, Off) it is the plain Avatar,
// otherwise the avatar sits in a wrapper of its own size (so the layout is the same with the visualizer, without it and
// while silent) and the visualizer is an absolutely positioned, input-ignoring, accessibility-hidden box centred
// on it, painted BEFORE the avatar (ZIndex -1: absolutely positioned boxes would otherwise paint over it) so that the avatar is on top. Nothing is built per level: the box is painted
// (see voicePainter).
func VoiceAvatar(c *ui.Context, env theme.Env, p AvatarProps, v *VoiceViz) {
	if !v.on() {
		Avatar(c, p)
		return
	}
	size := p.Size
	if size <= 0 {
		size = tokens.AvatarMedium
	}
	w := ui.Box(c.Key(voiceAvatarKey{p.Key})).Size(size, size).Shrink(0)
	w.Children(func() {
		voiceBox(c, env, v, size)
		Avatar(c, p)
	})
}

// voiceAvatarKey keys the wrapper of an avatar by the avatar's own key, so that two decorated avatars may share a parent.
type voiceAvatarKey struct{ k any }

// voiceBox is the painted box, centred on its positioned parent of the given diameter.
func voiceBox(c *ui.Context, env theme.Env, v *VoiceViz, diameter float32) {
	side := VoiceBoxSide(diameter, v.Reach)
	off := (side - diameter) / 2
	ui.Box(c.Key("voice")).Absolute().Left(-off).Top(-off).Size(side, side).IgnoreInput(true).AccessHidden(true).ZIndex(-1).
		Draw(voicePainter(v.Meter, v.Style, env.P.CallLive, diameter, VoiceReachScale(v.Style, diameter, v.Reach), env.ReduceMotion))
}

// voicePainter returns the Draw callback of the visualizer. It is painted, not built (as pulsePainter): it reads the raw
// level from the meter, smooths it by the time between paints and asks the window for the next paint itself, so a speaking
// remote costs 30 repaints a second and no view build, and a silent one only a re-check every tokens.VoiceIdleCheck.
// Under reduced motion nothing moves: a still ring while the remote speaks (held tokens.VoiceHold after the last sound).
func voicePainter(m *VoiceMeter, style VoiceStyle, col ui.Color, diameter, scale float32, still bool) func(p *ui.Painter, r ui.Rect) {
	radius := diameter / 2
	width := tokens.VoiceRippleWidth
	if diameter < tokens.VoiceSmallAvatar {
		width = tokens.VoiceRippleWidthSmall
	}
	return func(p *ui.Painter, r ui.Rect) {
		m.paints++
		m.Touch()
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		circle := func(rad float32, c ui.Color) {
			p.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, c, rad)
		}
		if m.pinned {
			if still {
				if m.pinLvl > 0 {
					m.stillRing(p, cx, cy, radius, col)
				}
				return
			}
			m.draw(p, style, col, cx, cy, radius, scale, width, m.pinLvl, m.pinTime, circle)
			return
		}
		now := p.Now()
		if still {
			if VoiceTarget(m.Raw()) > 0 {
				m.holdTo = now.Add(tokens.VoiceHold)
			}
			if now.Before(m.holdTo) {
				m.stillRing(p, cx, cy, radius, col)
			}
			p.After(tokens.VoiceIdleCheck) // only a change of speaking shows: a slow check, never a frame
			return
		}
		if _, moving := m.advance(now); !moving {
			p.After(tokens.VoiceIdleCheck)
			return
		}
		p.AnimationFrameRate(tokens.PulseFrameRate)
		m.draw(p, style, col, cx, cy, radius, scale, width, m.lvl, now.Sub(m.epoch).Seconds(), circle)
	}
}

// stillRing is the reduced-motion form: a PulseStaticWidth ring PulseStaticGap beyond the avatar's edge.
func (m *VoiceMeter) stillRing(p *ui.Painter, cx, cy, radius float32, col ui.Color) {
	g := tokens.PulseStaticGap + tokens.PulseStaticWidth
	rad := radius + g
	p.Stroke(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, col, rad, tokens.PulseStaticWidth)
}

// draw paints the style at smoothed level lvl and time t. Nothing is drawn at level 0 (the ripples still draw the history).
func (m *VoiceMeter) draw(p *ui.Painter, style VoiceStyle, col ui.Color, cx, cy, r, scale, width, lvl float32, t float64, circle func(float32, ui.Color)) {
	switch style {
	case VoiceHalo:
		if lvl <= 0 {
			return
		}
		circle(HaloRadius(r, lvl, 0, scale), col.Alpha(tokens.VoiceHaloAlpha0))
		circle(HaloRadius(r, lvl, 1, scale), col.Alpha(tokens.VoiceHaloAlpha1))
	case VoiceRipples:
		for k := 0; k < tokens.VoiceRipples; k++ {
			h := m.rippleLevel(k, lvl)
			rad, a, ok := RippleRing(r, h, k, scale)
			if !ok {
				continue
			}
			p.Stroke(ui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad}, col.Alpha(a), rad, width)
		}
	default: // VoiceBlob
		if lvl <= 0 {
			return
		}
		for layer := 0; layer < 2; layer++ {
			a := tokens.VoiceBlobAlpha0
			if layer == 1 {
				a = tokens.VoiceBlobAlpha1
			}
			path := &m.path
			path.Reset()
			for i := 0; i < tokens.VoiceBlobPoints; i++ {
				b := 2 * math.Pi * float64(i) / tokens.VoiceBlobPoints
				rad := BlobRadius(r, lvl, layer, b, t, scale)
				x, y := cx+rad*float32(math.Cos(b)), cy+rad*float32(math.Sin(b))
				if i == 0 {
					path.MoveTo(x, y)
				} else {
					path.LineTo(x, y)
				}
			}
			path.Close()
			p.FillPath(path, col.Alpha(a))
		}
	}
}

// rippleLevel is the level that drives ring k: the history k*VoiceRippleDelay frames ago; a pinned meter has no history,
// so its rings are driven by the pinned level.
func (m *VoiceMeter) rippleLevel(k int, lvl float32) float32 {
	if m.pinned {
		return lvl
	}
	return m.at(k * tokens.VoiceRippleDelay)
}

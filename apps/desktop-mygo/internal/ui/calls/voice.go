package calls

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/ui/shell"
)

// The voice visualizer behind the avatar of the call on screen (docs/ui-spec.md 10).
//
// Ownership. The Dest owns one voiceEntry per call whose visualizer is on screen: a kit.VoiceMeter (the painter's state and the
// atomic latest reading) and a voicePoller (one goroutine). The poller reads the level through Services.VoiceLevel, which BLOCKS
// on the core's engine thread, so it never runs on the UI goroutine and never goes through a lane (a queued read would sit in
// front of Hang up and its result would rebuild the view through Window.Update). It writes the reading into the meter's atomic and
// nothing else: it never touches UI state. The painter reads the atomic, smooths it and asks for its own frames (kit/voice.go),
// so the level costs no view build.
//
// Lifecycle. Everything starts and stops from reconcileVoice, a pure function of the destination's state (wanted): it runs at the
// start of every build of the destination and in Left and Hidden (the window closes), so a poller exists exactly while the card
// (or the compact surface) of a call with flowing media is on screen and the style is not Off. A stop is a non-blocking close of
// the poller's channel from the UI goroutine; the goroutine exits after the read in flight (stopped, done are observable).

// voicePollEvery is the period of the poller: 25 reads a second, inside the 20 to 30 Hz the painter is worth.
const voicePollEvery = 40 * time.Millisecond

// voicePollBackoff is the period after a failed read (the engine is not running, the call is unknown to it): a failing poll costs
// a read four times a second until the call leaves the screen.
const voicePollBackoff = 250 * time.Millisecond

// voiceStale is how long the painter may stay silent (a minimized, occluded or scrolled-away window paints nothing; a visible
// visualizer paints at least every tokens.VoiceIdleCheck) before the poller stops reading the engine; it resumes with the next paint.
const voiceStale = 1500 * time.Millisecond

// voiceReader reads the level of a call; it blocks (Services.VoiceLevel).
type voiceReader func(call domain.CallID) (float32, bool)

// voicePoller is one polling goroutine (its reads pause while the meter is not painted: see voiceStale). The zero value is not usable: startVoicePoller.
type voicePoller struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// startVoicePoller starts the goroutine that reads the level of call every period (a failed read: voicePollBackoff and the meter
// falls to 0) into meter, until Stop. It reads once at once. Start and Stop are called on the UI goroutine; read runs only on
// the poller's goroutine.
func startVoicePoller(read voiceReader, call domain.CallID, meter *kit.VoiceMeter, every, backoff, stale time.Duration) *voicePoller {
	p := &voicePoller{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		defer meter.Set(0)
		wait := time.Duration(0)
		timer := time.NewTimer(wait)
		defer timer.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-timer.C:
			}
			if !meter.Visible(stale) { // nobody sees the visualizer: no engine round trip
				meter.Set(0)
				wait = backoff
				timer.Reset(wait)
				continue
			}
			level, ok := read(call)
			select {
			case <-p.stop: // stopped while the read was in flight: its value is not published
				return
			default:
			}
			if ok {
				meter.Set(level)
				wait = every
			} else {
				meter.Set(0)
				wait = backoff
			}
			timer.Reset(wait)
		}
	}()
	return p
}

// Stop asks the goroutine to end. It never blocks (the read in flight may wait for the engine thread) and is idempotent.
func (p *voicePoller) Stop() { p.once.Do(func() { close(p.stop) }) }

// Done is closed when the goroutine has ended.
func (p *voicePoller) Done() <-chan struct{} { return p.done }

// voiceEntry is the visualizer of one call.
type voiceEntry struct {
	meter *kit.VoiceMeter
	poll  *voicePoller
}

// voiceCall says which call's visualizer is on screen, and how (the pure function the lifecycle follows). It mirrors the
// branches of cardBlock: an open transfer panel, a consultation panel and the in-call keypad replace the card, so none shows
// the avatar; otherwise the card of the call shows it when the media flows (the call is active and not held). The style Off shows
// nothing.
func (d *Dest) voiceCall(f shell.Frame) (domain.CallInfo, bool) {
	if f.Snap.VoiceViz == present.VoiceVisualizerOff {
		return domain.CallInfo{}, false
	}
	s := f.Snap.State
	if t := d.transfer; t != nil {
		if _, in := s.Calls[t.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if m := d.move; m != nil {
		if _, in := s.Calls[m.call]; in {
			return domain.CallInfo{}, false
		}
	}
	if cs, ok := d.svc.Consultation().Get(); ok {
		if _, in := s.Calls[cs.Source]; in {
			return domain.CallInfo{}, false
		}
	}
	call, ok := d.cardCall(f)
	if !ok || !voiceFlowing(call) {
		return domain.CallInfo{}, false
	}
	if k, ok := d.keypad.Get(); ok && k == call.ID {
		return domain.CallInfo{}, false
	}
	return call, true
}

// voiceFlowing reports whether the call's media flows: answered, not held on either side, not ended. A ringing, connecting or
// ended call has none (the ringing halo is another thing and stays).
func voiceFlowing(c domain.CallInfo) bool {
	return c.State == domain.CallActive && c.Media == domain.MediaActive && !c.HoldRequested
}

// reconcileVoice makes the pollers match voiceCall: one for the call on screen, none for any other. Idempotent and cheap (a map
// lookup per build); UI goroutine only.
func (d *Dest) reconcileVoice(f shell.Frame) {
	want, on := d.voiceCall(f)
	for id, e := range d.voice {
		if !on || id != want.ID {
			e.poll.Stop()
			delete(d.voice, id)
		}
	}
	if !on {
		return
	}
	if _, ok := d.voice[want.ID]; ok {
		return
	}
	if d.voice == nil {
		d.voice = map[domain.CallID]*voiceEntry{}
	}
	meter := kit.NewVoiceMeter()
	d.voice[want.ID] = &voiceEntry{meter: meter, poll: startVoicePoller(d.svc.VoiceLevel, want.ID, meter, voicePollEvery, voicePollBackoff, voiceStale)}
}

// stopVoice stops every poller (the destination is left, the window closes).
func (d *Dest) stopVoice() {
	for id, e := range d.voice {
		e.poll.Stop()
		delete(d.voice, id)
	}
}

// voiceViz is what the card of call hands to its avatar: the visualizer of the call in the style of the preference, limited to
// reach DIPs beyond the avatar; nil when the call has none (not flowing, Off, or its poller is not running yet).
func (d *Dest) voiceViz(f shell.Frame, call domain.CallInfo, reach float32) *kit.VoiceViz {
	e, ok := d.voice[call.ID]
	if !ok {
		return nil
	}
	return &kit.VoiceViz{Style: voiceStyle(f.Snap.VoiceViz), Meter: e.meter, Reach: reach}
}

// voiceStyle maps the preference to the kit's style.
func voiceStyle(v present.VoiceVisualizer) kit.VoiceStyle {
	switch v {
	case present.VoiceVisualizerRipples:
		return kit.VoiceRipples
	case present.VoiceVisualizerHalo:
		return kit.VoiceHalo
	case present.VoiceVisualizerOff:
		return kit.VoiceOff
	}
	return kit.VoiceBlob
}

// VoicePollers is the number of pollers running (tests).
func (d *Dest) VoicePollers() int { return len(d.voice) }

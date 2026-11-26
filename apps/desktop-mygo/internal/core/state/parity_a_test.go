package state

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// CORE-018: CallMedia keeps the codec when the event carries an empty one, and sets media and srtp_active.
func TestParityAMediaCodecOnlyWhenNonEmpty(t *testing.T) {
	s := fold(timed{cs(domain.CallActive), 0},
		timed{domain.CallMediaEvent{Call: call, State: domain.MediaActive, SrtpActive: true, Codec: "opus"}, 1})
	s = Reduce(s, domain.CallMediaEvent{Call: call, State: domain.MediaLocalHold, SrtpActive: false, Codec: ""}, t0)
	c := s.Calls[call]
	if c.Codec != "opus" {
		t.Errorf("an empty codec must not erase the known one: %q", c.Codec)
	}
	if c.Media != domain.MediaLocalHold || c.SrtpActive {
		t.Errorf("media and srtp_active are always set: %+v", c)
	}
}

// CORE-020: audio focus moves on ACTIVE after Inactive or LocalHold; a remote resume or a repeated ACTIVE does not move it.
func TestParityAAudioFocusMovesOnlyOnLocalActivation(t *testing.T) {
	other := domain.CallID(8)
	a := fold(timed{cs(domain.CallActive), 0}, timed{media(domain.MediaActive), 0})
	if a.AudioFocus != domain.Some(call) {
		t.Fatal("first ACTIVE takes the focus")
	}
	s := Reduce(a, csFull(other, domain.CallActive, domain.DirectionOutgoing, "sip:o@x", 0, ""), t0)
	s = Reduce(s, domain.CallMediaEvent{Call: other, State: domain.MediaActive}, t0)
	if s.AudioFocus != domain.Some(other) {
		t.Fatal("ACTIVE after Inactive moves the focus")
	}
	// a repeated ACTIVE on the first call does not take it back
	s = Reduce(s, media(domain.MediaActive), t0)
	if s.AudioFocus != domain.Some(other) {
		t.Error("a repeated ACTIVE must not move the focus")
	}
	// remote hold then remote resume does not move it
	s = Reduce(s, media(domain.MediaRemoteHold), t0)
	s = Reduce(s, media(domain.MediaActive), t0)
	if s.AudioFocus != domain.Some(other) {
		t.Error("a remote resume must not move the focus")
	}
	// local hold then ACTIVE does
	s = Reduce(s, media(domain.MediaLocalHold), t0)
	s = Reduce(s, media(domain.MediaActive), t0)
	if s.AudioFocus != domain.Some(call) {
		t.Error("resume after a local hold takes the focus")
	}
}

// CORE-035, CORE-036: presence, DTMF and unknown events change nothing, also for a live call.
func TestParityAPresenceDtmfAndUnknownEventsChangeNothing(t *testing.T) {
	s := fold(timed{cs(domain.CallActive), 0}, timed{reg(domain.RegistrationRegistered, 200, ""), 0})
	for _, e := range []domain.Event{
		domain.PresenceEvent{Subscription: 1},
		domain.DtmfEvent{Call: call, Digit: '5'},
		domain.DtmfEvent{Call: 99, Digit: '5'},
		domain.UnknownEvent{TypeID: 5},
	} {
		mustEqual(t, Reduce(s, e, at(9)), s, "%v", e)
	}
}

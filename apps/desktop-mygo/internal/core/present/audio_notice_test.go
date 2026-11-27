package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

func ringingOutEv() domain.Event {
	return domain.CallStateEvent{Call: 1, Account: 1, State: domain.CallRinging, Direction: domain.DirectionOutgoing, RemoteURI: "sip:600@x"}
}

func audioEv(st domain.AudioState, reason string) domain.Event {
	return domain.AudioStateEvent{State: st, Reason: reason}
}

// Rust: audio_notice.rs::opening_failed_open_closed_transitions
// CORE-198 CORE-201
func TestAudioNoticeOpeningFailedOpenClosedTransitions(t *testing.T) {
	s := foldEvents(ringingOutEv(), audioEv(domain.AudioOpening, ""))
	eq(t, s.Audio, state.AudioOpeningStatus())
	n := MakeAudioNotice(en, s).Unwrap()
	eq(t, n.Kind, AudioNoticeConnecting)
	eq(t, n.Text, "Connecting audio…")
	s = state.Reduce(s, audioEv(domain.AudioOpen, ""), t0)
	eq(t, s.Audio, state.AudioOpenStatus())
	isTrue(t, MakeAudioNotice(en, s).IsNone())
	s = state.Reduce(s, audioEv(domain.AudioOpening, ""), t0) // other devices selected: OPEN -> OPENING
	eq(t, MakeAudioNotice(en, s).Unwrap().Kind, AudioNoticeConnecting)
	s = state.Reduce(s, audioEv(domain.AudioFailed, "device busy"), t0)
	n = MakeAudioNotice(en, s).Unwrap()
	eq(t, n.Kind, AudioNoticeFailed)
	eq(t, n.Text, "Audio could not be started: device busy")
	isTrue(t, strings.Contains(n.Detail.Unwrap(), "continues"))
	s = state.Reduce(s, audioEv(domain.AudioOpening, ""), t0) // FAILED -> OPENING (retry)
	eq(t, s.Audio, state.AudioOpeningStatus())
	s = state.Reduce(s, audioEv(domain.AudioClosed, ""), t0)
	eq(t, s.Audio, state.AudioIdleStatus())
	isTrue(t, MakeAudioNotice(en, s).IsNone())
}

// Rust: audio_notice.rs::waiting_for_session_shows_connecting_only_while_a_call_is_live
// CORE-199
func TestAudioNoticeWaitingForSessionShowsConnectingOnlyWhileACallIsLive(t *testing.T) {
	s := foldEvents(ringingOutEv(), audioEv(domain.AudioWaitingForSession, ""))
	eq(t, s.Audio, state.AudioWaitingForSessionStatus())
	n := MakeAudioNotice(en, s).Unwrap()
	eq(t, n.Kind, AudioNoticeConnecting)
	eq(t, n.Text, "Connecting audio…")
	eq(t, optStr(n.Detail), "None")
	isTrue(t, MakeAudioNotice(en, foldEvents(audioEv(domain.AudioWaitingForSession, ""))).IsNone())
	s = state.Reduce(s, audioEv(domain.AudioOpening, ""), t0) // the session became active
	eq(t, MakeAudioNotice(en, s).Unwrap().Kind, AudioNoticeConnecting)
}

// Rust: audio_notice.rs::no_notice_without_a_live_call_and_calls_are_untouched
// CORE-197
func TestAudioNoticeNoNoticeWithoutALiveCallAndCallsAreUntouched(t *testing.T) {
	s := foldEvents(audioEv(domain.AudioFailed, "x"))
	isTrue(t, MakeAudioNotice(en, s).IsNone(), "no call: nothing to say")
	withCall := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, "x"))
	isTrue(t, MakeAudioNotice(en, withCall).IsSome())
	eq(t, len(withCall.Calls), 1)
	eq(t, withCall.Calls[1].State, domain.CallRinging, "a failed device never ends the call")
	ended := state.Reduce(withCall, domain.CallStateEvent{Call: 1, Account: 1, State: domain.CallEnded, Direction: domain.DirectionOutgoing}, t0)
	isTrue(t, MakeAudioNotice(en, ended).IsNone(), "stale failure does not linger after the call")
}

// Rust: audio_notice.rs::unknown_and_none_audio_states_are_ignored_and_reason_is_untrusted
// CORE-200 CORE-201
func TestAudioNoticeUnknownAndNoneAudioStatesAreIgnoredAndReasonIsUntrusted(t *testing.T) {
	s := foldEvents(ringingOutEv(), audioEv(domain.AudioOpening, ""))
	isTrue(t, state.Reduce(s, audioEv(domain.AudioNotAnAudioState, ""), t0).Equal(s))
	isTrue(t, state.Reduce(s, audioEv(domain.AudioStateFromRaw(42), ""), t0).Equal(s))
	hostile := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, "bad\u202E\x07\nreason"))
	eq(t, MakeAudioNotice(en, hostile).Unwrap().Text, "Audio could not be started: bad reason")
	empty := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, ""))
	eq(t, MakeAudioNotice(en, empty).Unwrap().Text, "Audio could not be started")
}

// new (no Rust test): CORE-199 the connecting/failed helper texts and French.
func TestAudioNoticeTexts(t *testing.T) {
	eq(t, AudioConnectingText(en), "Connecting audio…")
	isTrue(t, AudioConnectingText(fr) != AudioConnectingText(en))
	isTrue(t, AudioFailedDetail(fr) != AudioFailedDetail(en))
	s := foldEvents(ringingOutEv(), audioEv(domain.AudioFailed, "x"))
	isTrue(t, MakeAudioNotice(fr, s).Unwrap().Text != MakeAudioNotice(en, s).Unwrap().Text)
}

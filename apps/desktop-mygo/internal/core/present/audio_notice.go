package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// The notice about the sound device ("Connecting audio...", "Audio could not be started: ...") derived from
// AppState.Audio and the live calls (the Swift app's `AudioNotice` shows the same texts). Ported through Rust
// `presentation/audio_notice.rs`.
//
// Design: the device is only relevant while a call is live, so no notice is shown without one (a stale Failed would
// otherwise linger after the call; the core retries on the next call). A failure never ends a call: the notice says
// the call goes on without sound.

// AudioNoticeKind is the kind of an [AudioNotice].
type AudioNoticeKind int

// AudioNoticeKind values.
const (
	// AudioNoticeConnecting is neutral progress.
	AudioNoticeConnecting AudioNoticeKind = iota
	// AudioNoticeFailed uses the error colour, with the reason.
	AudioNoticeFailed
)

// AudioNotice is the notice about the sound device.
type AudioNotice struct {
	Kind   AudioNoticeKind
	Text   string
	Detail domain.Option[string]
}

// AudioConnectingText is "Connecting audio...".
func AudioConnectingText(loc i18n.Localizer) string { return loc.T(i18n.ConnectingAudio) }

// AudioFailedDetail is the detail of the failed notice (the call goes on).
func AudioFailedDetail(loc i18n.Localizer) string { return loc.T(i18n.AudioFailedDetail) }

// MakeAudioNotice is the notice for the state; absent when there is nothing to say.
func MakeAudioNotice(loc i18n.Localizer, s *state.AppState) domain.Option[AudioNotice] {
	if len(s.LiveCalls()) == 0 {
		return domain.None[AudioNotice]()
	}
	switch s.Audio.Kind {
	case state.AudioOpening, state.AudioWaitingForSession:
		return domain.Some(AudioNotice{Kind: AudioNoticeConnecting, Text: AudioConnectingText(loc), Detail: domain.None[string]()})
	case state.AudioFailed:
		r := Sanitize(s.Audio.Reason, 120)
		text := loc.T(i18n.AudioCouldNotStart)
		if r != "" {
			text = loc.Tr(i18n.AudioCouldNotStartReason, i18n.A("reason", r))
		}
		return domain.Some(AudioNotice{Kind: AudioNoticeFailed, Text: text, Detail: domain.Some(AudioFailedDetail(loc))})
	}
	// Idle and Open
	return domain.None[AudioNotice]()
}

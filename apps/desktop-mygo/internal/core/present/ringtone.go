package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// Incoming-call sound is independent of window focus, notifications and the selected tab. Ported through Rust
// `presentation/ringtone.rs`.

// ShouldRing is true while the engine runs and some call is Incoming and not yet answered or declined by the user.
// Answering or declining one call silences only that call; the ringtone stops after the last incoming call leaves
// the Incoming state. Outgoing ringback never rings, and a stopped engine never rings (shutdown can leave stale call
// entries).
func ShouldRing(s *state.AppState) bool {
	if s.Engine.Kind != state.EngineRunning {
		return false
	}
	for _, c := range s.Calls {
		if c.State == domain.CallIncoming && !c.UserHandled {
			return true
		}
	}
	return false
}

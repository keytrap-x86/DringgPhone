package vm

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
)

// Ringing reports whether a call or incoming handoff rings in the snapshot.
func Ringing(st *state.AppState, h intents.HandoffSnapshot) bool {
	if len(HandoffRinging(h)) > 0 {
		return true
	}
	if st == nil {
		return false
	}
	for _, c := range st.LiveCalls() {
		if c.State == domain.CallIncoming {
			return true
		}
	}
	return false
}

// RingTracker tracks the calls and incoming handoffs that are currently ringing so callers can
// detect the edge when a new ringing call or handoff appears. UI goroutine only; zero value ready.
type RingTracker struct {
	calls    map[domain.CallID]bool
	handoffs map[string]bool
}

// Observe updates the tracked ringing calls and handoffs from the snapshot and reports whether any
// ringing call or incoming handoff was not ringing in the previous observation.
func (t *RingTracker) Observe(st *state.AppState, h intents.HandoffSnapshot) bool {
	fresh := false
	var nowCalls map[domain.CallID]bool
	if st != nil {
		for _, c := range st.LiveCalls() {
			if c.State != domain.CallIncoming {
				continue
			}
			if nowCalls == nil {
				nowCalls = map[domain.CallID]bool{}
			}
			nowCalls[c.ID] = true
			if !t.calls[c.ID] {
				fresh = true
			}
		}
	}
	t.calls = nowCalls

	var nowHandoffs map[string]bool
	for _, id := range HandoffRinging(h) {
		if nowHandoffs == nil {
			nowHandoffs = map[string]bool{}
		}
		nowHandoffs[id] = true
		if !t.handoffs[id] {
			fresh = true
		}
	}
	t.handoffs = nowHandoffs
	return fresh
}

// HasHandoff reports whether id was ringing in the latest observation.
func (t *RingTracker) HasHandoff(id string) bool {
	return t.handoffs[id]
}

// CallCount reports how many calls were ringing in the latest observation.
func (t *RingTracker) CallCount() int {
	return len(t.calls)
}

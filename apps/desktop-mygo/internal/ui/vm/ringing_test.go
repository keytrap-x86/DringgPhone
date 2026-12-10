package vm_test

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/ui/vm"
)

func stateWithCalls(calls ...domain.CallInfo) *state.AppState {
	st := state.NewAppState()
	for _, c := range calls {
		st.Calls[c.ID] = c
	}
	return st
}

func handoffWith(incoming ...intents.IncomingHandoff) intents.HandoffSnapshot {
	return intents.HandoffSnapshot{Incoming: incoming}
}

func TestRinging(t *testing.T) {
	tests := []struct {
		name string
		st   *state.AppState
		h    intents.HandoffSnapshot
		want bool
	}{
		{
			name: "nil state and empty handoff",
			st:   nil,
			want: false,
		},
		{
			name: "empty state and empty handoff",
			st:   state.NewAppState(),
			want: false,
		},
		{
			name: "only non-incoming calls",
			st: stateWithCalls(
				domain.CallInfo{ID: 1, State: domain.CallActive},
				domain.CallInfo{ID: 2, State: domain.CallDialing},
				domain.CallInfo{ID: 3, State: domain.CallEnded},
			),
			want: false,
		},
		{
			name: "single incoming call",
			st:   stateWithCalls(domain.CallInfo{ID: 1, State: domain.CallIncoming}),
			want: true,
		},
		{
			name: "incoming call alongside active call",
			st: stateWithCalls(
				domain.CallInfo{ID: 1, State: domain.CallActive},
				domain.CallInfo{ID: 2, State: domain.CallIncoming},
			),
			want: true,
		},
		{
			name: "non-ringing incoming handoffs",
			st:   state.NewAppState(),
			h: handoffWith(
				intents.IncomingHandoff{ID: "h1", Phase: intents.TargetClaiming},
				intents.IncomingHandoff{ID: "h2", Phase: intents.TargetConnecting},
				intents.IncomingHandoff{ID: "h3", Phase: intents.TargetConnected},
				intents.IncomingHandoff{ID: "h4", Phase: intents.TargetLost},
			),
			want: false,
		},
		{
			name: "ringing incoming handoff with empty state",
			st:   state.NewAppState(),
			h:    handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
			want: true,
		},
		{
			name: "ringing incoming handoff with nil state",
			st:   nil,
			h:    handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
			want: true,
		},
		{
			name: "both incoming call and ringing handoff",
			st:   stateWithCalls(domain.CallInfo{ID: 1, State: domain.CallIncoming}),
			h:    handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := vm.Ringing(tc.st, tc.h); got != tc.want {
				t.Errorf("Ringing() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRingTracker(t *testing.T) {
	type step struct {
		desc        string
		st          *state.AppState
		h           intents.HandoffSnapshot
		wantFresh   bool
		wantCalls   int
		wantHandoff []string
		wantAbsent  []string
	}

	tests := []struct {
		name  string
		steps []step
	}{
		{
			name: "incoming call lifecycle and re-ringing",
			steps: []step{
				{
					desc:       "idle frame",
					st:         state.NewAppState(),
					wantFresh:  false,
					wantCalls:  0,
					wantAbsent: []string{"h1"},
				},
				{
					desc:      "first incoming call starts ringing",
					st:        stateWithCalls(domain.CallInfo{ID: 1, State: domain.CallIncoming}),
					wantFresh: true,
					wantCalls: 1,
				},
				{
					desc:      "repeated frame for same ringing call",
					st:        stateWithCalls(domain.CallInfo{ID: 1, State: domain.CallIncoming}),
					wantFresh: false,
					wantCalls: 1,
				},
				{
					desc: "second simultaneous incoming call arrives",
					st: stateWithCalls(
						domain.CallInfo{ID: 1, State: domain.CallIncoming},
						domain.CallInfo{ID: 2, State: domain.CallIncoming},
					),
					wantFresh: true,
					wantCalls: 2,
				},
				{
					desc: "repeated frame for both ringing calls",
					st: stateWithCalls(
						domain.CallInfo{ID: 1, State: domain.CallIncoming},
						domain.CallInfo{ID: 2, State: domain.CallIncoming},
					),
					wantFresh: false,
					wantCalls: 2,
				},
				{
					desc: "first call answered while second still rings",
					st: stateWithCalls(
						domain.CallInfo{ID: 1, State: domain.CallActive},
						domain.CallInfo{ID: 2, State: domain.CallIncoming},
					),
					wantFresh: false,
					wantCalls: 1,
				},
				{
					desc: "second call ends",
					st: stateWithCalls(
						domain.CallInfo{ID: 1, State: domain.CallActive},
						domain.CallInfo{ID: 2, State: domain.CallEnded},
					),
					wantFresh: false,
					wantCalls: 0,
				},
				{
					desc:      "re-ringing after termination triggers fresh edge",
					st:        stateWithCalls(domain.CallInfo{ID: 2, State: domain.CallIncoming}),
					wantFresh: true,
					wantCalls: 1,
				},
			},
		},
		{
			name: "incoming handoff lifecycle and re-ringing",
			steps: []step{
				{
					desc:        "first incoming handoff starts ringing",
					st:          state.NewAppState(),
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   true,
					wantCalls:   0,
					wantHandoff: []string{"h1"},
					wantAbsent:  []string{"h2"},
				},
				{
					desc:        "repeated frame for same handoff",
					st:          state.NewAppState(),
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   false,
					wantCalls:   0,
					wantHandoff: []string{"h1"},
				},
				{
					desc: "second simultaneous handoff arrives",
					st:   state.NewAppState(),
					h: handoffWith(
						intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming},
						intents.IncomingHandoff{ID: "h2", Phase: intents.TargetIncoming},
					),
					wantFresh:   true,
					wantCalls:   0,
					wantHandoff: []string{"h1", "h2"},
				},
				{
					desc: "first handoff moves past incoming phase",
					st:   state.NewAppState(),
					h: handoffWith(
						intents.IncomingHandoff{ID: "h1", Phase: intents.TargetClaiming},
						intents.IncomingHandoff{ID: "h2", Phase: intents.TargetIncoming},
					),
					wantFresh:   false,
					wantCalls:   0,
					wantHandoff: []string{"h2"},
					wantAbsent:  []string{"h1"},
				},
				{
					desc:       "all handoffs gone",
					st:         state.NewAppState(),
					wantFresh:  false,
					wantCalls:  0,
					wantAbsent: []string{"h1", "h2"},
				},
				{
					desc:        "handoff re-rings after leaving",
					st:          state.NewAppState(),
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   true,
					wantCalls:   0,
					wantHandoff: []string{"h1"},
				},
			},
		},
		{
			name: "combined call and handoff with nil state",
			steps: []step{
				{
					desc:        "nil state with ringing handoff",
					st:          nil,
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   true,
					wantCalls:   0,
					wantHandoff: []string{"h1"},
				},
				{
					desc:        "call arrives while handoff still ringing",
					st:          stateWithCalls(domain.CallInfo{ID: 7, State: domain.CallIncoming}),
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   true,
					wantCalls:   1,
					wantHandoff: []string{"h1"},
				},
				{
					desc:        "steady state with both ringing",
					st:          stateWithCalls(domain.CallInfo{ID: 7, State: domain.CallIncoming}),
					h:           handoffWith(intents.IncomingHandoff{ID: "h1", Phase: intents.TargetIncoming}),
					wantFresh:   false,
					wantCalls:   1,
					wantHandoff: []string{"h1"},
				},
				{
					desc:       "call ends and handoff ends",
					st:         state.NewAppState(),
					wantFresh:  false,
					wantCalls:  0,
					wantAbsent: []string{"h1"},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var tr vm.RingTracker
			if tr.CallCount() != 0 || tr.HasHandoff("any") {
				t.Fatalf("zero-value tracker not empty: CallCount=%d HasHandoff=%v", tr.CallCount(), tr.HasHandoff("any"))
			}
			for _, s := range tc.steps {
				if got := tr.Observe(s.st, s.h); got != s.wantFresh {
					t.Errorf("%s: Observe() = %v, want %v", s.desc, got, s.wantFresh)
				}
				if got := tr.CallCount(); got != s.wantCalls {
					t.Errorf("%s: CallCount() = %d, want %d", s.desc, got, s.wantCalls)
				}
				for _, id := range s.wantHandoff {
					if !tr.HasHandoff(id) {
						t.Errorf("%s: HasHandoff(%q) = false, want true", s.desc, id)
					}
				}
				for _, id := range s.wantAbsent {
					if tr.HasHandoff(id) {
						t.Errorf("%s: HasHandoff(%q) = true, want false", s.desc, id)
					}
				}
			}
		})
	}
}

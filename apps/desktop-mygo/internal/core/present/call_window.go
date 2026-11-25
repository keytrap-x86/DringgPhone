package present

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// CallWindowPolicy decides when the call window should show or close. The zero value is ready to use. Not safe for
// concurrent use.
type CallWindowPolicy struct {
	live     map[domain.CallID]struct{}
	hadCards bool
}

// CallWindowChange is what the call window should do after a state change.
type CallWindowChange struct {
	Show  bool
	Close bool
}

// Observe folds a new state: Show when a live call appeared that was not live at the previous observation, Close when
// the last card (live or ended) disappeared.
func (p *CallWindowPolicy) Observe(s *state.AppState) CallWindowChange {
	live := map[domain.CallID]struct{}{}
	show := false
	for _, c := range s.LiveCalls() {
		live[c.ID] = struct{}{}
		if _, was := p.live[c.ID]; !was {
			show = true
		}
	}
	change := CallWindowChange{Show: show, Close: p.hadCards && len(s.Calls) == 0}
	p.live = live
	p.hadCards = len(s.Calls) != 0
	return change
}

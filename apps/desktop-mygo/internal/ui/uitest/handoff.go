package uitest

import (
	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
)

// "Move to device" on the fake: the test scripts Handoff (the model's snapshot) and HandoffInputs (what the realtime client and
// the preferences know); the intents are recorded (Asked) and answered on the CALL lane with HandoffErr (nil: accepted). The
// availability is the real intents.HandoffAvailabilityFor over the store's state and the scripted inputs. ParkSettings is the
// in-memory per-account setting, validated as the real core does.

// SetHandoff publishes a handoff snapshot and inputs.
func (f *Fake) SetHandoff(h intents.HandoffSnapshot, in intents.HandoffInputs) {
	f.mu.Lock()
	f.handoff, f.handoffIn = h, in
	f.mu.Unlock()
	f.Publish()
}

// HandoffAvailability is app.Core.HandoffAvailability.
func (f *Fake) HandoffAvailability(s app.Snapshot, call domain.CallID) intents.HandoffAvailability {
	a := intents.HandoffAvailabilityFor(s.State, f.Rig.Store.Rules(), call, s.HandoffInputs)
	if src, ok := s.Handoff.Source.Get(); ok && !src.Phase.IsFinal() && a.Available {
		a.Available, a.Reason = false, intents.RefuseBusy
	}
	return a
}

func (f *Fake) handoffOp(done func(error)) {
	f.onCall(func() {
		f.mu.Lock()
		err := f.HandoffErr
		f.mu.Unlock()
		if done != nil {
			f.post(func() { done(err) })
		}
	})
}

// BeginHandoff records the request.
func (f *Fake) BeginHandoff(call domain.CallID, targets []string, party string, done func(error)) {
	f.ask("handoff-begin %d %v", call, targets)
	f.handoffOp(done)
}

// CancelHandoff records the request.
func (f *Fake) CancelHandoff(done func(error)) {
	f.ask("handoff-cancel")
	f.handoffOp(done)
}

// AcceptHandoff records the request.
func (f *Fake) AcceptHandoff(id string, done func(error)) {
	f.ask("handoff-accept %s", id)
	f.handoffOp(done)
}

// DeclineHandoff records the request.
func (f *Fake) DeclineHandoff(id string, done func(error)) {
	f.ask("handoff-decline %s", id)
	f.handoffOp(done)
}

// ParkSettings reads the in-memory setting of an account.
func (f *Fake) ParkSettings(profile domain.UUID) domain.ParkSettings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.park[profile]
}

// SetParkSettings validates and keeps the setting on the SLOW lane.
func (f *Fake) SetParkSettings(profile domain.UUID, s domain.ParkSettings, done func(domain.ParkProblem)) {
	f.ask("park %s %q %q", profile, s.Template, s.Slots)
	f.onSlow(func() {
		_, p := s.Check()
		f.mu.Lock()
		switch p {
		case domain.ParkNotConfigured:
			delete(f.park, profile)
			p = domain.ParkOK
		case domain.ParkOK:
			if f.park == nil {
				f.park = map[domain.UUID]domain.ParkSettings{}
			}
			f.park[profile] = s
		}
		f.mu.Unlock()
		if done != nil {
			f.post(func() { done(p) })
		}
	})
}

// HandoffFetchPeers records the request (the test publishes the devices with SetHandoff).
func (f *Fake) HandoffFetchPeers(call domain.CallID) { f.ask("handoff-peers %d", call) }

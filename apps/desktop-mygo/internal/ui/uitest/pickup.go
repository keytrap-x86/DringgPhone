package uitest

import "dringgphone/desktop/internal/core/domain"

// The per-account call pickup code on the fake: kept in memory, published with the snapshot (Snapshot.PickupCodes).

// maps2 copies the codes (the snapshot's map is the screens' to read, never ours to change later).
func maps2(m map[domain.UUID]string) map[domain.UUID]string {
	out := make(map[domain.UUID]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// PickupCode reads the in-memory code of an account.
func (f *Fake) PickupCode(profile domain.UUID) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pickup[profile]
}

// SetPickupCode validates and keeps the code on the SLOW lane.
func (f *Fake) SetPickupCode(profile domain.UUID, code string, done func(domain.PickupProblem)) {
	f.ask("pickup %s %q", profile, code)
	f.onSlow(func() {
		t, p := domain.CheckPickupCode(code)
		f.mu.Lock()
		switch p {
		case domain.PickupNotConfigured:
			delete(f.pickup, profile)
			p = domain.PickupOK
		case domain.PickupOK:
			if f.pickup == nil {
				f.pickup = map[domain.UUID]string{}
			}
			f.pickup[profile] = t
		}
		f.mu.Unlock()
		if done != nil {
			f.post(func() { done(p) })
		}
	})
}

// PickupAlone reads whether the code of an account is dialled alone.
func (f *Fake) PickupAlone(profile domain.UUID) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pickupAlone[profile]
}

// SetPickupAlone keeps the choice on the SLOW lane.
func (f *Fake) SetPickupAlone(profile domain.UUID, alone bool, done func()) {
	f.ask("pickup-alone %s %t", profile, alone)
	f.onSlow(func() {
		f.mu.Lock()
		if f.pickupAlone == nil {
			f.pickupAlone = map[domain.UUID]bool{}
		}
		if alone {
			f.pickupAlone[profile] = true
		} else {
			delete(f.pickupAlone, profile)
		}
		f.mu.Unlock()
		if done != nil {
			f.post(done)
		}
	})
}

func maps3(m map[domain.UUID]bool) map[domain.UUID]bool {
	out := make(map[domain.UUID]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

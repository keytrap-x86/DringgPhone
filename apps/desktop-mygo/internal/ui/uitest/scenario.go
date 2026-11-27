package uitest

import (
	"dringgphone/desktop/internal/core/domain"
)

// Typical remote parties of the scenarios (a display name makes the card read like a contact).
const (
	Alice = `"Alice Martin" <sip:602@sip.example.org>`
	Bob   = `"Bob Durand" <sip:+33456789012@sip.example.org>`
	Carl  = `"Carl Dupont" <sip:710@sip.example.org>`
)

// AddAccount saves an account in the store (the real intent, over the fake engine) and returns its engine id and its uuid.
// It is not registered yet: see Register.
func (f *Fake) AddAccount(title, user, host string) (domain.AccountID, domain.UUID) {
	f.t.Helper()
	id := domain.UUID{0xB0, byte(len(f.Rig.Store.State().Profiles) + 1)}
	st := domain.NewStoredAccount(id, user, host)
	st.DisplayName = domain.Some(title)
	if err := f.Rig.Store.SaveAccount(st, domain.NoSecret()); err != nil {
		f.t.Fatal(err)
	}
	for _, p := range f.Rig.Store.State().Profiles {
		if p.ID() == id {
			eid, _ := p.EngineID.Get()
			f.Publish()
			return eid, id
		}
	}
	f.t.Fatal("uitest: the account was not saved")
	return 0, id
}

// Register reports the account registered.
func (f *Fake) Register(a domain.AccountID) {
	f.Send(domain.NewRegistrationEvent(a, domain.RegistrationRegistered, 200, "OK"))
}

// RegistrationFailed reports a failed registration.
func (f *Fake) RegistrationFailed(a domain.AccountID, status int32, reason string) {
	f.Send(domain.NewRegistrationEvent(a, domain.RegistrationFailed, status, reason))
}

// Registering reports a registration in progress.
func (f *Fake) Registering(a domain.AccountID) {
	f.Send(domain.NewRegistrationEvent(a, domain.RegistrationInProgress, 0, ""))
}

// Outgoing starts an outgoing call in the given state (CallDialing or CallRinging).
func (f *Fake) Outgoing(call domain.CallID, a domain.AccountID, uri string, st domain.CallState) {
	f.Send(domain.NewCallStateEvent(call, a, st, domain.DirectionOutgoing, uri, 0, ""))
}

// Incoming makes a call ring.
func (f *Fake) Incoming(call domain.CallID, a domain.AccountID, uri string) {
	f.Send(domain.NewCallStateEvent(call, a, domain.CallIncoming, domain.DirectionIncoming, uri, 0, ""))
}

// Connect makes a call connected with audio and SRTP.
func (f *Fake) Connect(call domain.CallID, a domain.AccountID, uri string, dir domain.CallDirection) {
	f.Send(domain.NewCallStateEvent(call, a, domain.CallActive, dir, uri, 200, "OK"),
		domain.NewCallMediaEvent(call, domain.MediaActive, true, "PCMU/8000"))
}

// Media reports a media state change of a call.
func (f *Fake) Media(call domain.CallID, m domain.MediaState) {
	f.Send(domain.NewCallMediaEvent(call, m, true, "PCMU/8000"))
}

// End ends a call.
func (f *Fake) End(call domain.CallID, a domain.AccountID, uri string, dir domain.CallDirection, status int32, reason string) {
	f.Send(domain.NewCallStateEvent(call, a, domain.CallEnded, dir, uri, status, reason))
}

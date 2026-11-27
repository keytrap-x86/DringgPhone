package intents

import (
	"strings"
	"unicode"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// ConsultationPhase is where a supervised (attended) transfer stands.
type ConsultationPhase int

// ConsultationPhase values.
const (
	// ConsultCalling: the consultation call is being set up.
	ConsultCalling ConsultationPhase = iota
	// ConsultReady: the consultation call is answered; the transfer can be completed.
	ConsultReady
	// ConsultCompleting: the transfer was requested; waiting for its outcome.
	ConsultCompleting
	// ConsultFailed: the consultation ended or the transfer failed.
	ConsultFailed
)

// Consultation is one supervised transfer: the source call is held while the consultation call is made.
type Consultation struct {
	Source      domain.CallID
	Call        domain.CallID
	Destination string
	Phase       ConsultationPhase
}

// SupervisedTransferModel is the supervised (attended) transfer state machine: consultation call, its phase,
// begin/complete/cancel/reconcile against the source call. Not safe for concurrent use: the caller serialises (Rust's
// `&mut self`). Begin, Complete, Cancel and Reconcile block on the engine. The zero value is ready.
type SupervisedTransferModel struct {
	session *Consultation
}

func (m *SupervisedTransferModel) failure(store *Store, msg i18n.Msg) error {
	return failure(store.cfg.Loc, i18n.ActionTransfer, store.cfg.Loc.T(msg))
}

// Snapshot is the consultation with its phase derived from the current state (Completing and Failed are sticky),
// absent when there is none.
func (m *SupervisedTransferModel) Snapshot(st *state.AppState) domain.Option[Consultation] {
	if m.session == nil {
		return domain.None[Consultation]()
	}
	s := *m.session
	if s.Phase != ConsultCompleting && s.Phase != ConsultFailed {
		switch call, ok := st.Calls[s.Call]; {
		case ok && call.IsEnded():
			s.Phase = ConsultFailed
		case ok && call.State == domain.CallActive:
			s.Phase = ConsultReady
		default:
			s.Phase = ConsultCalling
		}
	}
	return domain.Some(s)
}

// Begin holds the source call (unless it is already held), then calls destination on the SAME account as the source.
// When the dial fails, a source that was held by Begin is resumed. Errors are returned for inline display (the hold
// and the resume also write to the banner, as the hold/switch intents do).
//
// As in Rust (kept): when the source stops being active between the hold and the dial, the hold is not undone; and a
// failing resume replaces the dial error.
func (m *SupervisedTransferModel) Begin(store *Store, source domain.CallID, destination string) error {
	if m.session != nil {
		return m.failure(store, i18n.FinishConsultationFirst)
	}
	destination = strings.TrimSpace(destination)
	if destination == "" || len(destination) > 4096 || strings.ContainsFunc(destination, unicode.IsControl) {
		return m.failure(store, i18n.EnterNumberOrAddress)
	}
	st := store.State()
	call, ok := st.Calls[source]
	if !ok {
		return m.failure(store, i18n.CallNoLongerActive)
	}
	if call.State != domain.CallActive || !store.cfg.Rules.CanStartTransfer(call.Transfer) {
		return m.failure(store, i18n.CallNoLongerActive)
	}
	if len(st.LiveCalls()) >= engine.MaxCalls {
		return m.failure(store, i18n.ConsultationLimit)
	}
	account, ok := call.Account.Get()
	if !ok {
		return m.failure(store, i18n.CallNoLongerActive)
	}
	wasHeld := call.IsLocallyHeld()
	if !wasHeld {
		if err := store.Hold(source); err != nil {
			return err
		}
	}
	if c, ok := store.State().Calls[source]; !ok || c.State != domain.CallActive || c.Account != domain.Some(account) {
		return m.failure(store, i18n.CallNoLongerActive)
	}
	id, err := store.PlaceCallOn(account, destination)
	if err != nil {
		if !wasHeld {
			if err2 := store.SwitchTo(source); err2 != nil {
				return err2
			}
		}
		return err
	}
	m.session = &Consultation{Source: source, Call: id, Destination: destination, Phase: ConsultCalling}
	return nil
}

// Complete asks the core to transfer the source call to the answered consultation call. The session then waits for
// the outcome (phase Completing).
func (m *SupervisedTransferModel) Complete(store *Store, source domain.CallID) error {
	session, ok := m.Snapshot(store.State()).Get()
	if !ok || session.Source != source {
		return m.failure(store, i18n.NoConsultation)
	}
	if session.Phase != ConsultReady {
		return m.failure(store, i18n.WaitForConsultation)
	}
	if err := store.TransferAttended(source, session.Call); err != nil {
		return err
	}
	if m.session != nil {
		m.session.Phase = ConsultCompleting
	}
	return nil
}

// Cancel hangs up the consultation call (when it is not ended) and resumes the source. Refused while the transfer
// outcome is awaited. The decisions use the state read before the hang-up, and the stored phase (not Snapshot's).
func (m *SupervisedTransferModel) Cancel(store *Store, source domain.CallID) error {
	if m.session == nil || m.session.Source != source {
		return m.failure(store, i18n.NoConsultation)
	}
	session := *m.session
	if session.Phase == ConsultCompleting {
		return m.failure(store, i18n.WaitForTransferOutcome)
	}
	st := store.State()
	hangUp := session.Phase != ConsultFailed
	if c, ok := st.Calls[session.Call]; ok {
		hangUp = !c.IsEnded()
	}
	if hangUp {
		if err := store.HangUp(session.Call); err != nil {
			return err
		}
	}
	if c, ok := st.Calls[source]; ok && c.State == domain.CallActive {
		if err := store.SwitchTo(source); err != nil {
			return err
		}
	}
	m.session = nil
	return nil
}

// Reconcile follows the calls: when the transfer succeeded or the source is gone, the consultation call is hung up
// (when still live) and the session ends; a failed REFER or an ended consultation marks the session Failed (the
// calls are kept; Cancel resumes the source). Call it after every change of the state.
func (m *SupervisedTransferModel) Reconcile(store *Store) error {
	if m.session == nil {
		return nil
	}
	session := *m.session
	st := store.State()
	source, haveSource := st.Calls[session.Source]
	succeeded := haveSource && source.Transfer.IsSome() && source.Transfer.Unwrap().Phase == domain.PhaseSucceeded
	consult, haveConsult := st.Calls[session.Call]
	consultLive := session.Phase != ConsultFailed
	if haveConsult {
		consultLive = !consult.IsEnded()
	}
	if succeeded || !haveSource || source.IsEnded() {
		if (succeeded || session.Phase != ConsultCompleting) && consultLive {
			if err := store.HangUp(session.Call); err != nil {
				return err
			}
		}
		m.session = nil
		return nil
	}
	sourceTransferFailed := source.Transfer.IsSome() && source.Transfer.Unwrap().Phase == domain.PhaseFailed
	if (session.Phase == ConsultCompleting && sourceTransferFailed) ||
		(session.Phase != ConsultCompleting && haveConsult && consult.IsEnded()) {
		m.session.Phase = ConsultFailed
	}
	return nil
}

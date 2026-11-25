package present

import (
	"strconv"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// How the progress of a blind transfer is shown on a call card or row. Ported from `TransferPresentation.swift`,
// extended with the "outcome unknown" case (dringg.h `dg_call_transfer`): after ACCEPTED a call may simply end with no
// final transfer state, and that must never read as a failure.

// TransferKind is the kind of a [TransferPresentation].
type TransferKind int

// TransferKind values.
const (
	TransferKindInProgress TransferKind = iota
	TransferKindSucceeded
	TransferKindFailed
	// TransferKindOutcomeUnknown: the call ended after the transfer was requested/accepted without a final state.
	// Neutral, not an error.
	TransferKindOutcomeUnknown
)

// TransferPresentation is how a transfer's progress reads.
type TransferPresentation struct {
	Kind TransferKind
	Text string
	// Detail is a longer explanation (tooltip) where the short text needs one.
	Detail domain.Option[string]
}

// IsDismissible: failures and unknown outcomes can be dismissed (the user may also just retry a failure).
func (p TransferPresentation) IsDismissible() bool {
	return p.Kind == TransferKindFailed || p.Kind == TransferKindOutcomeUnknown
}

// TransferOutcomeUnknownText is the short text of an unknown outcome.
func TransferOutcomeUnknownText(loc i18n.Localizer) string { return loc.T(i18n.TransferOutcomeUnknown) }

// TransferOutcomeUnknownDetail is the explanation of an unknown outcome.
func TransferOutcomeUnknownDetail(loc i18n.Localizer) string {
	return loc.T(i18n.TransferOutcomeUnknownDetail)
}

func newTransferPresentation(kind TransferKind, text string) TransferPresentation {
	return TransferPresentation{Kind: kind, Text: text}
}

// MakeTransferPresentation is absent when no transfer was started, or when the failure / unknown-outcome message was
// dismissed.
func MakeTransferPresentation(loc i18n.Localizer, progress domain.Option[domain.TransferProgress]) domain.Option[TransferPresentation] {
	p, ok := progress.Get()
	if !ok {
		return domain.None[TransferPresentation]()
	}
	some := func(t TransferPresentation) domain.Option[TransferPresentation] { return domain.Some(t) }
	switch p.Phase {
	case domain.PhaseRequested:
		return some(newTransferPresentation(TransferKindInProgress, loc.T(i18n.TransferRequested)))
	case domain.PhaseAccepted:
		return some(newTransferPresentation(TransferKindInProgress, loc.T(i18n.TransferAccepted)))
	case domain.PhaseProgress:
		switch p.SipStatus {
		case 100:
			return some(newTransferPresentation(TransferKindInProgress, loc.T(i18n.TransferringTrying)))
		case 180, 183:
			return some(newTransferPresentation(TransferKindInProgress, loc.T(i18n.TransferringRinging)))
		case 0:
			return some(newTransferPresentation(TransferKindInProgress, loc.T(i18n.Transferring)))
		default:
			return some(newTransferPresentation(TransferKindInProgress, loc.Tr(i18n.TransferringStatus, i18n.A("status", p.SipStatus))))
		}
	case domain.PhaseSucceeded:
		return some(newTransferPresentation(TransferKindSucceeded, loc.T(i18n.CallTransferred)))
	case domain.PhaseFailed:
		if p.MessageDismissed {
			return domain.None[TransferPresentation]()
		}
		return some(newTransferPresentation(TransferKindFailed, TransferFailureText(loc, p.SipStatus, p.Reason)))
	case domain.PhaseOutcomeUnknown:
		if p.MessageDismissed {
			return domain.None[TransferPresentation]()
		}
		return some(TransferPresentation{
			Kind:   TransferKindOutcomeUnknown,
			Text:   TransferOutcomeUnknownText(loc),
			Detail: domain.Some(TransferOutcomeUnknownDetail(loc)),
		})
	}
	// The Rust match is exhaustive over the six phases; an out-of-range Go value has no presentation.
	return domain.None[TransferPresentation]()
}

// TransferFailureText is "Transfer failed (486 Busy Here)". The reason comes from the network, so it is sanitised and
// shortened.
func TransferFailureText(loc i18n.Localizer, status int32, reason string) string {
	r := Sanitize(reason, 80)
	inner := r
	if status > 0 {
		inner = strconv.FormatInt(int64(status), 10)
		if r != "" {
			inner += " " + r
		}
	}
	if inner == "" {
		return loc.T(i18n.TransferFailed)
	}
	return loc.Tr(i18n.TransferFailedDetail, i18n.A("detail", inner))
}

// CanStartTransfer: a new transfer can be started: nothing is in flight. (The core also refuses a second one.)
func CanStartTransfer(t domain.Option[domain.TransferProgress]) bool {
	p, ok := t.Get()
	return !(ok && p.IsInProgress())
}

package present

import (
	"strings"
	"testing"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

func tp(phase domain.TransferPhase, status int32, reason string, dismissed bool) domain.Option[TransferPresentation] {
	return MakeTransferPresentation(en, domain.Some(domain.TransferProgress{Phase: phase, SipStatus: status, Reason: reason, MessageDismissed: dismissed}))
}

func tText(phase domain.TransferPhase, status int32) string {
	return tp(phase, status, "", false).Unwrap().Text
}

// Rust: transfer.rs::state_mapping
// CORE-395, CORE-396, CORE-397, CORE-398, CORE-399, CORE-400, CORE-401, CORE-402
func TestStateMapping(t *testing.T) {
	isTrue(t, MakeTransferPresentation(en, domain.None[domain.TransferProgress]()).IsNone())
	eq(t, tText(domain.PhaseRequested, 0), "Transfer requested\u2026")
	eq(t, tText(domain.PhaseAccepted, 202), "Transfer accepted\u2026")
	eq(t, tText(domain.PhaseProgress, 100), "Transferring: trying\u2026")
	eq(t, tText(domain.PhaseProgress, 180), "Transferring: ringing\u2026")
	eq(t, tText(domain.PhaseProgress, 183), "Transferring: ringing\u2026")
	eq(t, tText(domain.PhaseProgress, 0), "Transferring\u2026")
	eq(t, tText(domain.PhaseProgress, 182), "Transferring (182)\u2026")
	eq(t, tText(domain.PhaseSucceeded, 200), "Transferred")
	for _, ph := range []domain.TransferPhase{domain.PhaseRequested, domain.PhaseAccepted, domain.PhaseProgress} {
		eq(t, tp(ph, 0, "", false).Unwrap().Kind, TransferKindInProgress)
	}
	eq(t, tp(domain.PhaseSucceeded, 0, "", false).Unwrap().Kind, TransferKindSucceeded)
	isTrue(t, !tp(domain.PhaseSucceeded, 0, "", false).Unwrap().IsDismissible())
}

// Rust: transfer.rs::failure_message_has_status_and_reason_and_is_dismissible
// CORE-403, CORE-404, CORE-406
func TestFailureMessageHasStatusAndReasonAndIsDismissible(t *testing.T) {
	f := tp(domain.PhaseFailed, 400, "Bad Request", false).Unwrap()
	eq(t, f.Text, "Transfer failed (400 Bad Request)")
	eq(t, f.Kind, TransferKindFailed)
	isTrue(t, f.IsDismissible())
	eq(t, tp(domain.PhaseFailed, 486, "", false).Unwrap().Text, "Transfer failed (486)")
	eq(t, tp(domain.PhaseFailed, 0, "no final status in time", false).Unwrap().Text, "Transfer failed (no final status in time)")
	eq(t, tp(domain.PhaseFailed, 0, "", false).Unwrap().Text, "Transfer failed")
	isTrue(t, tp(domain.PhaseFailed, 486, "Busy", true).IsNone(), "a dismissed failure is gone")
}

// Rust: transfer.rs::failure_reason_from_the_network_is_sanitised
// CORE-404
func TestFailureReasonFromTheNetworkIsSanitised(t *testing.T) {
	hostile := "Busy\u202E\u0007\nHere" + strings.Repeat("x", 500)
	text := tp(domain.PhaseFailed, 486, hostile, false).Unwrap().Text
	isTrue(t, !hasAnyRune(text, func(c rune) bool { return c == '\u202E' || c == '\u0007' || c == '\n' }))
	isTrue(t, utf8.RuneCountInString(text) < 120)
	isTrue(t, strings.HasPrefix(text, "Transfer failed (486 Busy"))
}

// Rust: transfer.rs::second_transfer_disabled_while_one_is_in_flight
// CORE-407, CORE-445, CORE-520
func TestSecondTransferDisabledWhileOneIsInFlight(t *testing.T) {
	isTrue(t, CanStartTransfer(domain.None[domain.TransferProgress]()))
	for _, ph := range []domain.TransferPhase{domain.PhaseRequested, domain.PhaseAccepted, domain.PhaseProgress} {
		isTrue(t, !CanStartTransfer(domain.Some(domain.NewTransferProgress(ph))), ph)
	}
	for _, ph := range []domain.TransferPhase{domain.PhaseFailed, domain.PhaseSucceeded, domain.PhaseOutcomeUnknown} {
		isTrue(t, CanStartTransfer(domain.Some(domain.NewTransferProgress(ph))), ph)
	}
}

// Rust: transfer.rs::outcome_unknown_is_never_a_failure
// CORE-405, CORE-406
func TestOutcomeUnknownIsNeverAFailure(t *testing.T) {
	u := tp(domain.PhaseOutcomeUnknown, 202, "Accepted", false).Unwrap()
	eq(t, u.Kind, TransferKindOutcomeUnknown)
	eq(t, u.Text, "Transfer outcome unknown")
	isTrue(t, !strings.Contains(strings.ToLower(u.Text), "fail"))
	isTrue(t, !strings.Contains(strings.ToLower(u.Detail.UnwrapOr("")), "fail"))
	isTrue(t, u.IsDismissible())
	isTrue(t, tp(domain.PhaseOutcomeUnknown, 0, "", true).IsNone())
}

// new (no Rust test)
func TestOutcomeUnknownCarriesALocalisedDetail(t *testing.T) {
	u := MakeTransferPresentation(fr, domain.Some(domain.NewTransferProgress(domain.PhaseOutcomeUnknown))).Unwrap()
	eq(t, u.Text, TransferOutcomeUnknownText(fr))
	eq(t, u.Detail, domain.Some(TransferOutcomeUnknownDetail(fr)))
	isTrue(t, u.Text != TransferOutcomeUnknownText(en))
}

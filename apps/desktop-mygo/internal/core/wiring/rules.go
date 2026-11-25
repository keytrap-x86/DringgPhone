package wiring

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// Rules implements intents.Rules over package present. The Localizer is the one the caller passes per call (the
// store passes its own).
type Rules struct{}

var _ intents.Rules = Rules{}

// CallDisabledReason is present.CallDisabledReason.
func (Rules) CallDisabledReason(loc i18n.Localizer, eng state.EngineStatus, hasAccounts, hasRegistered bool, text string, placing bool, liveCalls int) domain.Option[string] {
	return present.CallDisabledReason(loc, eng, hasAccounts, hasRegistered, text, placing, liveCalls)
}

// Destination is present.Destination.
func (Rules) Destination(text string) string { return present.Destination(text) }

// IsDTMFCharacter is present.IsDTMFCharacter.
func (Rules) IsDTMFCharacter(c rune) bool { return present.IsDTMFCharacter(c) }

// DTMFTarget is present.DTMFTarget.
func (Rules) DTMFTarget(focused domain.Option[domain.CallInfo]) domain.Option[domain.CallID] {
	return present.DTMFTarget(focused)
}

// SanitiseChange is present.SanitiseChange.
func (Rules) SanitiseChange(old, new string) string { return present.SanitiseChange(old, new) }

// CanStartTransfer is present.CanStartTransfer.
func (Rules) CanStartTransfer(t domain.Option[domain.TransferProgress]) bool {
	return present.CanStartTransfer(t)
}

// Sanitize is present.Sanitize.
func (Rules) Sanitize(raw string, maxCharacters int) string {
	return present.Sanitize(raw, maxCharacters)
}

// SanitizeDefault is present.SanitizeDefault.
func (Rules) SanitizeDefault(raw string) string { return present.SanitizeDefault(raw) }

// HistoryRow is the row function for intents.HistoryRows with the Localizer bound (present.MakeHistoryRow).
func HistoryRow(loc i18n.Localizer) func(domain.HistoryEntry, present.TimeContext) present.HistoryRowPresentation {
	return func(e domain.HistoryEntry, ctx present.TimeContext) present.HistoryRowPresentation {
		return present.MakeHistoryRow(loc, e, ctx)
	}
}

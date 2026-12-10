package present

import (
	"strings"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/textutil"
)

// Registration pill and the secondary notice under it. Ported from `StatePresentation.swift` (registration part) and
// `RegistrationNotice.swift` through Rust `presentation/registration.rs`. Core retry policy (dringg.h,
// `dg_reg_state`): 401, 407 and 403 are never retried automatically; everything else is.

func sipDetail(sipStatus int32, reason string) string {
	if reason == "" {
		return "SIP " + itoa(sipStatus)
	}
	return "SIP " + itoa(sipStatus) + " " + reason
}

func sipTechnicalDetail(sipStatus int32, reason string, maxChars int) domain.Option[string] {
	r := Sanitize(strings.TrimSpace(reason), maxChars) // remote text: untrusted
	switch {
	case sipStatus > 0:
		return domain.Some(sipDetail(sipStatus, r))
	case r != "":
		return domain.Some(r)
	default:
		return domain.None[string]()
	}
}

func sipErrorMessage(loc i18n.Localizer, sipStatus int32, forCall bool) string {
	switch sipStatus {
	case 401, 403, 407:
		return loc.S(i18n.SipErrSignInFailed)
	case 404, 410:
		return loc.S(i18n.SipErrNumberUnreachable)
	case 408, 504:
		return loc.S(i18n.SipErrTimedOut)
	case 480:
		return loc.S(i18n.SipErrTemporarilyUnavailable)
	case 500, 502, 503:
		return loc.S(i18n.SipErrProviderUnavailable)
	default:
		if forCall {
			return loc.S(i18n.SipErrCallFailed)
		}
		return loc.S(i18n.SipErrConnectionFailed)
	}
}

// RegistrationPresentation is the registration pill of an account.
func RegistrationPresentation(loc i18n.Localizer, state domain.RegistrationState, sipStatus int32, reason string, network platform.NetworkStatus) StatePresentation {
	// No usable network: a bare "Failed" or a stale "Registered" would mislead. `Unregistered` (user turned it off)
	// stays.
	if network == platform.NetworkOffline && state != domain.RegistrationUnregistered {
		return NewStatePresentation(colorStateWarn(), StaticIcon(IconWifiOff), loc.T(i18n.NoNetwork), domain.Some(loc.T(i18n.NoNetworkConnection)))
	}
	tech := sipTechnicalDetail(sipStatus, reason, 120)
	switch state {
	case domain.RegistrationRegistered:
		return NewStatePresentationWithTechnical(colorStateOK(), StaticIcon(IconCheckCircleFilled), loc.T(i18n.Registered), noDetail(), tech)
	case domain.RegistrationInProgress:
		return NewStatePresentationWithTechnical(colorStateWarn(), SpinnerIcon(), loc.T(i18n.Registering), noDetail(), tech)
	case domain.RegistrationFailed:
		text := loc.T(i18n.Failed)
		if sipStatus >= 400 {
			text = sipErrorMessage(loc, sipStatus, false)
		}
		return NewStatePresentationWithTechnical(colorStateError(), StaticIcon(IconWarningFilled), text, noDetail(), tech)
	case domain.RegistrationUnregistered:
		return NewStatePresentationWithTechnical(colorStateEnded(), StaticIcon(IconPhoneDownFilled), loc.T(i18n.NotRegistered), noDetail(), tech)
	}
	// Rust RegistrationState::Unknown(_)
	return NewStatePresentationWithTechnical(colorStateEnded(), StaticIcon(IconQuestionCircle), loc.T(i18n.Unknown), noDetail(), tech)
}

// MediaLostReason is the reason text the core uses (`kMediaLostReason` in core/src/engine.cpp), with SIP status 408.
// Why a call ended with the core's media-liveness guard: after a network change the call got no audio for 15 s.
const MediaLostReason = "no media after network change"

// IsConnectionLost is Rust `CallEndReason::is_connection_lost`.
func IsConnectionLost(sipStatus int32, reason string) bool {
	return sipStatus == 408 && textutil.RustToLower(strings.TrimSpace(reason)) == MediaLostReason
}

// NoticeAction is an action offered by a [RegistrationNotice].
type NoticeAction int

// NoticeAction values.
const (
	// NoticeEdit opens Settings > Accounts on this account.
	NoticeEdit NoticeAction = iota
	// NoticeTryAgain is `set_registered(true)`.
	NoticeTryAgain
)

// NoticeKind is the kind of a [RegistrationNotice].
type NoticeKind int

// NoticeKind values.
const (
	NoticeOffline NoticeKind = iota
	NoticeRejected
	NoticeWillRetry
)

// RegistrationNotice is the secondary notice under the registration pill.
type RegistrationNotice struct {
	Kind            NoticeKind
	Text            string
	Actions         []NoticeAction
	TechnicalDetail domain.Option[string]
}

// OfflineNoticeText is the text of the offline notice.
func OfflineNoticeText(loc i18n.Localizer) string { return loc.T(i18n.NoNetworkConnection) }

// RejectedNoticeText is the text of the rejected notice.
func RejectedNoticeText(loc i18n.Localizer) string { return loc.T(i18n.SignInRejected) }

// IsAuthRejection: 401, 403 and 407 are never retried by the core.
func IsAuthRejection(sipStatus int32) bool {
	return sipStatus == 401 || sipStatus == 403 || sipStatus == 407
}

// MakeRegistrationNotice is absent when there is nothing to add. The offline state takes precedence over any failure
// text; an account the user switched off (Unregistered) never gets a notice. reason is remote text: sanitised here.
func MakeRegistrationNotice(loc i18n.Localizer, state domain.RegistrationState, sipStatus int32, reason string, network platform.NetworkStatus) domain.Option[RegistrationNotice] {
	if network == platform.NetworkOffline {
		if state == domain.RegistrationUnregistered {
			return domain.None[RegistrationNotice]()
		}
		return domain.Some(RegistrationNotice{Kind: NoticeOffline, Text: OfflineNoticeText(loc)})
	}
	if state != domain.RegistrationFailed {
		return domain.None[RegistrationNotice]()
	}
	tech := sipTechnicalDetail(sipStatus, reason, 80)
	if IsAuthRejection(sipStatus) {
		return domain.Some(RegistrationNotice{
			Kind:            NoticeRejected,
			Text:            RejectedNoticeText(loc),
			Actions:         []NoticeAction{NoticeEdit, NoticeTryAgain},
			TechnicalDetail: tech,
		})
	}
	what := loc.T(i18n.CouldNotReachServer)
	if sipStatus >= 400 {
		what = sipErrorMessage(loc, sipStatus, false)
	}
	return domain.Some(RegistrationNotice{
		Kind:            NoticeWillRetry,
		Text:            loc.Tr(i18n.WillRetryAutomatically, i18n.A("what", what)),
		TechnicalDetail: tech,
	})
}

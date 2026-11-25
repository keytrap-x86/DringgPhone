package present

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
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

// RegistrationPresentation is the registration pill of an account.
func RegistrationPresentation(loc i18n.Localizer, state domain.RegistrationState, sipStatus int32, reason string, network platform.NetworkStatus) StatePresentation {
	// No usable network: a bare "Failed" or a stale "Registered" would mislead. `Unregistered` (user turned it off)
	// stays.
	if network == platform.NetworkOffline && state != domain.RegistrationUnregistered {
		return NewStatePresentation(ColorStateWarn, StaticIcon(IconWifiOff), loc.T(i18n.NoNetwork), domain.Some(loc.T(i18n.NoNetworkConnection)))
	}
	reason = Sanitize(reason, 120) // remote text: untrusted
	var detail domain.Option[string]
	switch {
	case sipStatus > 0:
		detail = domain.Some(sipDetail(sipStatus, reason))
	case reason != "":
		detail = domain.Some(reason)
	}
	switch state {
	case domain.RegistrationRegistered:
		return NewStatePresentation(ColorStateOK, StaticIcon(IconCheckCircleFilled), loc.T(i18n.Registered), detail)
	case domain.RegistrationInProgress:
		return NewStatePresentation(ColorStateWarn, SpinnerIcon(), loc.T(i18n.Registering), detail)
	case domain.RegistrationFailed:
		text := loc.T(i18n.Failed)
		if sipStatus > 0 {
			text = loc.Tr(i18n.CallFailedStatus, i18n.A("status", sipStatus))
		}
		return NewStatePresentation(ColorStateError, StaticIcon(IconWarningFilled), text, detail)
	case domain.RegistrationUnregistered:
		return NewStatePresentation(ColorStateEnded, StaticIcon(IconPhoneDownFilled), loc.T(i18n.NotRegistered), detail)
	}
	// Rust RegistrationState::Unknown(_)
	return NewStatePresentation(ColorStateEnded, StaticIcon(IconQuestionCircle), loc.T(i18n.Unknown), detail)
}

// MediaLostReason is the reason text the core uses (`kMediaLostReason` in core/src/engine.cpp), with SIP status 408.
// Why a call ended with the core's media-liveness guard: after a network change the call got no audio for 15 s.
const MediaLostReason = "no media after network change"

// IsConnectionLost is Rust `CallEndReason::is_connection_lost`.
func IsConnectionLost(sipStatus int32, reason string) bool {
	return sipStatus == 408 && rustToLower(strings.TrimSpace(reason)) == MediaLostReason
}

// rustToLower is str::to_lowercase for what differs from strings.ToLower in a way that can matter: U+0130 lowercases
// to "i" + U+0307 in Rust (full mapping), to "i" in Go.
func rustToLower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "\u0130", "i\u0307"))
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
	Kind    NoticeKind
	Text    string
	Actions []NoticeAction
}

// OfflineNoticeText is the text of the offline notice.
func OfflineNoticeText(loc i18n.Localizer) string { return loc.T(i18n.NoNetworkConnection) }

// RejectedNoticeText is the text of the rejected notice.
func RejectedNoticeText(loc i18n.Localizer) string { return loc.T(i18n.SignInRejected) }

// IsAuthRejection: 401, 403 and 407 are never retried by the core.
func IsAuthRejection(sipStatus int32) bool {
	return sipStatus == 401 || sipStatus == 403 || sipStatus == 407
}

// rustUpperFirst uppercases the first character like Rust's char::to_uppercase (full mapping: a few characters
// expand, e.g. the sharp s and the Latin ligatures).
func rustUpperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	var first string
	switch r {
	case '\u00DF':
		first = "SS"
	case '\uFB00':
		first = "FF"
	case '\uFB01':
		first = "FI"
	case '\uFB02':
		first = "FL"
	case '\uFB03':
		first = "FFI"
	case '\uFB04':
		first = "FFL"
	case '\uFB05', '\uFB06':
		first = "ST"
	default:
		first = string(unicode.ToUpper(r))
	}
	return first + s[n:]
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
	if IsAuthRejection(sipStatus) {
		return domain.Some(RegistrationNotice{
			Kind:    NoticeRejected,
			Text:    RejectedNoticeText(loc),
			Actions: []NoticeAction{NoticeEdit, NoticeTryAgain},
		})
	}
	r := Sanitize(strings.TrimSpace(reason), 80)
	var what string
	switch {
	case sipStatus > 0:
		what = sipDetail(sipStatus, r)
	case r == "":
		what = loc.T(i18n.CouldNotReachServer)
	default:
		what = rustUpperFirst(r)
	}
	return domain.Some(RegistrationNotice{Kind: NoticeWillRetry, Text: loc.Tr(i18n.WillRetryAutomatically, i18n.A("what", what))})
}

package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

const (
	on  = platform.NetworkOnline
	off = platform.NetworkOffline
)

// Rust: registration.rs::registration_pill
// CORE-315
func TestRegistrationPill(t *testing.T) {
	f := RegistrationPresentation(en, domain.RegistrationFailed, 403, "Forbidden", on)
	eq(t, f.Text, "Sign-in failed")
	eq(t, optStr(f.Detail), "None")
	eq(t, optStr(f.TechnicalDetail), "Some(SIP 403 Forbidden)")
	eq(t, RegistrationPresentation(en, domain.RegistrationInProgress, 0, "", on).Text, "Registering\u2026")
	eq(t, RegistrationPresentation(en, domain.RegistrationRegistered, 200, "OK", on).Color, ColorStateOK)
	eq(t, RegistrationPresentation(en, domain.RegistrationFailed, 0, "", on).Text, "Failed")
	eq(t, RegistrationPresentation(en, domain.RegistrationUnregistered, 0, "", on).Text, "Not registered")
	eq(t, optStr(RegistrationPresentation(en, domain.RegistrationState(42), 0, "x", on).TechnicalDetail), "Some(x)")
}

// Rust: registration.rs::pill_while_offline
// CORE-313
func TestPillWhileOffline(t *testing.T) {
	for _, s := range []domain.RegistrationState{domain.RegistrationRegistered, domain.RegistrationInProgress, domain.RegistrationFailed, domain.RegistrationState(9)} {
		p := RegistrationPresentation(en, s, 403, "x", off)
		eq(t, p.Text, "No network")
		eq(t, p.Color, ColorStateWarn)
	}
	eq(t, RegistrationPresentation(en, domain.RegistrationUnregistered, 0, "", off).Text, "Not registered", "user turned it off: stays")
}

// Rust: registration.rs::auth_rejections_are_not_promised_a_retry
// CORE-323, CORE-324, CORE-327, CORE-657
func TestAuthRejectionsAreNotPromisedARetry(t *testing.T) {
	for _, st := range []int32{401, 403, 407} {
		n := MakeRegistrationNotice(en, domain.RegistrationFailed, st, "Forbidden", on).Unwrap()
		eq(t, n.Kind, NoticeRejected)
		eq(t, n.Text, "Sign-in rejected \u2014 check the username and password")
		isTrue(t, !strings.Contains(n.Text, "retry"))
		eqSlice(t, n.Actions, []NoticeAction{NoticeEdit, NoticeTryAgain})
	}
}

// Rust: registration.rs::other_failures_retry_automatically
// CORE-328, CORE-329, CORE-657
func TestOtherFailuresRetryAutomatically(t *testing.T) {
	n := MakeRegistrationNotice(en, domain.RegistrationFailed, 503, "Service Unavailable", on).Unwrap()
	eq(t, n.Kind, NoticeWillRetry)
	eq(t, n.Text, "Provider temporarily unavailable \u2014 will retry automatically")
	eq(t, optStr(n.TechnicalDetail), "Some(SIP 503 Service Unavailable)")
	isTrue(t, len(n.Actions) == 0)
	t408 := MakeRegistrationNotice(en, domain.RegistrationFailed, 408, "", on).Unwrap()
	eq(t, t408.Text, "Request timed out \u2014 will retry automatically")
	eq(t, optStr(t408.TechnicalDetail), "Some(SIP 408)")
	eq(t, MakeRegistrationNotice(en, domain.RegistrationFailed, 0, "", on).Unwrap().Text, "Could not reach the server \u2014 will retry automatically")
	dns := MakeRegistrationNotice(en, domain.RegistrationFailed, 0, "dns lookup failed", on).Unwrap()
	eq(t, dns.Text, "Could not reach the server \u2014 will retry automatically")
	eq(t, optStr(dns.TechnicalDetail), "Some(dns lookup failed)")
}

// Rust: registration.rs::offline_takes_precedence_and_healthy_has_no_notice
// CORE-322, CORE-325, CORE-326, CORE-657
func TestOfflineTakesPrecedenceAndHealthyHasNoNotice(t *testing.T) {
	for _, st := range []domain.RegistrationState{domain.RegistrationFailed, domain.RegistrationRegistered, domain.RegistrationInProgress} {
		n := MakeRegistrationNotice(en, st, 403, "", off).Unwrap()
		eq(t, n.Kind, NoticeOffline)
		eq(t, n.Text, "No network connection")
		eq(t, len(n.Actions), 0)
	}
	isTrue(t, MakeRegistrationNotice(en, domain.RegistrationUnregistered, 0, "", off).IsNone())
	// Rust also lists Unknown(3); in Go raw 3 is Failed (FromRaw is the identity), so only an unknown value > 3 is checked.
	for _, st := range []domain.RegistrationState{domain.RegistrationRegistered, domain.RegistrationInProgress, domain.RegistrationUnregistered} {
		isTrue(t, MakeRegistrationNotice(en, st, 0, "", on).IsNone(), st)
	}
	isTrue(t, MakeRegistrationNotice(en, domain.RegistrationState(77), 0, "", on).IsNone(), "unknown state")
}

// Rust: registration.rs::hostile_reason_is_sanitised
// CORE-330
func TestHostileReasonIsSanitised(t *testing.T) {
	n := MakeRegistrationNotice(en, domain.RegistrationFailed, 500, "bad\u202E\nthing", on).Unwrap()
	eq(t, n.Text, "Provider temporarily unavailable \u2014 will retry automatically")
	eq(t, optStr(n.TechnicalDetail), "Some(SIP 500 bad thing)")
}

// new (no Rust test) CORE-314
func TestRegistrationPillSanitisesTheReasonTo120Characters(t *testing.T) {
	p := RegistrationPresentation(en, domain.RegistrationFailed, 0, "a\u202E"+strings.Repeat("b", 300), on)
	d := p.TechnicalDetail.Unwrap()
	eq(t, len([]rune(d)), 121)
	isTrue(t, !strings.Contains(d, "\u202E"))
}

// new (no Rust test) CORE-321, CORE-658
func TestIsConnectionLostRequiresTheExactStatusAndText(t *testing.T) {
	isTrue(t, IsConnectionLost(408, "  No Media After Network Change \n"))
	isTrue(t, !IsConnectionLost(480, MediaLostReason))
	isTrue(t, !IsConnectionLost(408, "no media"))
	isTrue(t, !IsConnectionLost(408, "no medi\u0130a after network change"))
}

// Plain-language primary text and preserved sanitized technical detail for SIP 401, 403, 404, 408, 480, 486, 503, 603.
func TestSipCodesUsePlainLanguageWithTechnicalDetail(t *testing.T) {
	regCases := []struct {
		code       int32
		reason     string
		wantPill   string
		wantNotice string
		wantTech   string
	}{
		{401, "Unauthorized", "Sign-in failed", "Sign-in rejected \u2014 check the username and password", "SIP 401 Unauthorized"},
		{403, "Forbidden", "Sign-in failed", "Sign-in rejected \u2014 check the username and password", "SIP 403 Forbidden"},
		{404, "Not Found", "Number or address not reachable", "Number or address not reachable \u2014 will retry automatically", "SIP 404 Not Found"},
		{408, "Request Timeout", "Request timed out", "Request timed out \u2014 will retry automatically", "SIP 408 Request Timeout"},
		{480, "Temporarily Unavailable", "Temporarily unavailable", "Temporarily unavailable \u2014 will retry automatically", "SIP 480 Temporarily Unavailable"},
		{503, "Service Unavailable", "Provider temporarily unavailable", "Provider temporarily unavailable \u2014 will retry automatically", "SIP 503 Service Unavailable"},
	}
	for _, tc := range regCases {
		pill := RegistrationPresentation(en, domain.RegistrationFailed, tc.code, tc.reason, on)
		eq(t, pill.Text, tc.wantPill, tc.code)
		isTrue(t, !strings.Contains(pill.Text, "SIP"), tc.code)
		eq(t, optStr(pill.Detail), "None", tc.code)
		eq(t, pill.TechnicalDetail.Unwrap(), tc.wantTech, tc.code)

		notice := MakeRegistrationNotice(en, domain.RegistrationFailed, tc.code, tc.reason, on).Unwrap()
		eq(t, notice.Text, tc.wantNotice, tc.code)
		isTrue(t, !strings.Contains(notice.Text, "SIP"), tc.code)
		eq(t, notice.TechnicalDetail.Unwrap(), tc.wantTech, tc.code)

		// French parity: no raw SIP codes in primary text, technical detail preserved.
		pillFr := RegistrationPresentation(fr, domain.RegistrationFailed, tc.code, tc.reason, on)
		isTrue(t, !strings.Contains(pillFr.Text, "SIP"), tc.code)
		eq(t, pillFr.TechnicalDetail.Unwrap(), tc.wantTech, tc.code)
	}

	callCases := []struct {
		code     int32
		reason   string
		wantText string
		wantTech string
	}{
		{401, "Unauthorized", "Sign-in failed", "SIP 401 Unauthorized"},
		{403, "Forbidden", "Sign-in failed", "SIP 403 Forbidden"},
		{404, "Not Found", "Number or address not reachable", "SIP 404 Not Found"},
		{408, "Request Timeout", "Request timed out", "SIP 408 Request Timeout"},
		{480, "Temporarily Unavailable", "Temporarily unavailable", "SIP 480 Temporarily Unavailable"},
		{486, "Busy Here", "Busy", "SIP 486 Busy Here"},
		{503, "Service Unavailable", "Provider temporarily unavailable", "SIP 503 Service Unavailable"},
		{603, "Decline", "Declined", "SIP 603 Decline"},
	}
	for _, tc := range callCases {
		in := NewCallPresentationInput(domain.CallEnded)
		in.SipStatus, in.Reason = tc.code, tc.reason
		got := CallPresentation(en, in)
		eq(t, got.Text, tc.wantText, tc.code)
		isTrue(t, !strings.Contains(got.Text, "SIP"), tc.code)
		eq(t, got.TechnicalDetail.Unwrap(), tc.wantTech, tc.code)
	}
}

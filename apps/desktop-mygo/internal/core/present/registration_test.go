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
	eq(t, f.Text, "Failed: 403")
	eq(t, optStr(f.Detail), "Some(SIP 403 Forbidden)")
	eq(t, RegistrationPresentation(en, domain.RegistrationInProgress, 0, "", on).Text, "Registering\u2026")
	eq(t, RegistrationPresentation(en, domain.RegistrationRegistered, 200, "OK", on).Color, ColorStateOK)
	eq(t, RegistrationPresentation(en, domain.RegistrationFailed, 0, "", on).Text, "Failed")
	eq(t, RegistrationPresentation(en, domain.RegistrationUnregistered, 0, "", on).Text, "Not registered")
	eq(t, optStr(RegistrationPresentation(en, domain.RegistrationState(42), 0, "x", on).Detail), "Some(x)")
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
	eq(t, n.Text, "SIP 503 Service Unavailable \u2014 will retry automatically")
	isTrue(t, len(n.Actions) == 0)
	eq(t, MakeRegistrationNotice(en, domain.RegistrationFailed, 408, "", on).Unwrap().Text, "SIP 408 \u2014 will retry automatically")
	eq(t, MakeRegistrationNotice(en, domain.RegistrationFailed, 0, "", on).Unwrap().Text, "Could not reach the server \u2014 will retry automatically")
	eq(t, MakeRegistrationNotice(en, domain.RegistrationFailed, 0, "dns lookup failed", on).Unwrap().Text, "Dns lookup failed \u2014 will retry automatically")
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
	eq(t, n.Text, "SIP 500 bad thing \u2014 will retry automatically")
}

// new (no Rust test) CORE-314
func TestRegistrationPillSanitisesTheReasonTo120Characters(t *testing.T) {
	p := RegistrationPresentation(en, domain.RegistrationFailed, 0, "a\u202E"+strings.Repeat("b", 300), on)
	d := p.Detail.Unwrap()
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

// new: the first letter of a retry reason is uppercased with Rust's full mapping (expanding characters included).
func TestRetryReasonFirstLetterUsesRustFullUppercase(t *testing.T) {
	for in, want := range map[string]string{
		"ßa down":           "SSa down",
		"ŉx":                "ʼNx",
		"ǰ gone":            "J̌ gone",
		"ΐx":                "Ϊ́x",
		"ᾀx":                "ἈΙx",
		"ևx":                "ԵՒx",
		"ﬓx":                "ՄՆx",
		"ﬁnal failure":      "FInal failure",
		"dns lookup failed": "Dns lookup failed",
	} {
		got := MakeRegistrationNotice(en, domain.RegistrationFailed, 0, in, on).Unwrap().Text
		eq(t, got, want+" — will retry automatically", in)
	}
}

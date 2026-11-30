package present

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/state"
)

// Rust: dial.rs::destination_only_trims
// CORE-252 CORE-529
// PLAT-045: the Rust core destination helper used by links only trims whitespace.
func TestDestinationOnlyTrims(t *testing.T) {
	eq(t, Destination("  600 \n"), "600")
	eq(t, Destination("sip:a b@x"), "sip:a b@x", "inner content untouched: the core validates")
	eq(t, Destination("(555) 12"), "(555) 12")
}

// Rust: dial.rs::paste_sanitising
// CORE-253
func TestPasteSanitising(t *testing.T) {
	eq(t, SanitisePaste(" (555) 123-4567\n"), "5551234567")
	eq(t, SanitisePaste("+49 30 1234.5678"), "+493012345678")
	eq(t, SanitisePaste("sip:alice@example.com\r\n"), "sip:alice@example.com")
	eq(t, SanitisePaste("sip:a@x\r\nInjected: header"), "sip:a@xInjected: header", "CR/LF removed")
	eq(t, SanitisePaste("alice@example.com"), "alice@example.com")
	eq(t, SanitisePaste("   "), "")
	eq(t, SanitisePaste("---"), "---", "no digit: not a number, kept as typed")
}

// Rust: dial.rs::only_multi_character_changes_are_sanitised
// CORE-254
func TestOnlyMultiCharacterChangesAreSanitised(t *testing.T) {
	eq(t, SanitiseChange("55", "555"), "555")
	eq(t, SanitiseChange("", "(555) 1"), "5551")
	eq(t, SanitiseChange("5", "5 "), "5 ", "typing is never rewritten")
}

// Rust: dial.rs::keys_and_labels
// CORE-250 CORE-251
func TestKeysAndLabels(t *testing.T) {
	var digits strings.Builder
	for _, k := range Keys {
		digits.WriteRune(k.Digit)
	}
	eq(t, digits.String(), "123456789*0#")
	eq(t, Keys[1].Letters, "ABC")
	eq(t, AccessibilityLabel(en, '2', "ABC"), "2, A B C")
	eq(t, AccessibilityLabel(en, '*', ""), "star")
	eq(t, AccessibilityLabel(en, '#', ""), "pound")
	eq(t, AccessibilityLabel(en, '0', "+"), "0")
	isTrue(t, IsDTMFCharacter('#') && IsDTMFCharacter('0') && !IsDTMFCharacter('+') && !IsDTMFCharacter('a'))
}

// Rust: dial.rs::dtmf_target_only_for_connected_unheld_call
// CORE-255 CORE-436
func TestDtmfTargetOnlyForConnectedUnheldCall(t *testing.T) {
	a := func(st domain.CallState, m domain.MediaState) domain.CallInfo {
		return with(call(st), func(c *domain.CallInfo) { c.Media = m })
	}
	isTrue(t, DTMFTarget(domain.Some(a(domain.CallActive, domain.MediaActive))).IsSome())
	isTrue(t, DTMFTarget(domain.Some(a(domain.CallActive, domain.MediaInactive))).IsNone(), "the core refuses tones until media is ACTIVE")
	isTrue(t, DTMFTarget(domain.None[domain.CallInfo]()).IsNone())
	for _, st := range []domain.CallState{domain.CallDialing, domain.CallRinging, domain.CallEnded} {
		isTrue(t, DTMFTarget(domain.Some(a(st, domain.MediaInactive))).IsNone())
	}
	isTrue(t, DTMFTarget(domain.Some(a(domain.CallActive, domain.MediaLocalHold))).IsNone())
	isTrue(t, DTMFTarget(domain.Some(a(domain.CallActive, domain.MediaRemoteHold))).IsNone())
	held := with(a(domain.CallActive, domain.MediaActive), func(c *domain.CallInfo) { c.HoldRequested = true })
	isTrue(t, DTMFTarget(domain.Some(held)).IsNone(), "hold requested but not yet reported: no tones")
}

// Rust: dial.rs::disabled_reasons
func TestDisabledReasons(t *testing.T) {
	r := func(e state.EngineStatus, accounts, reg bool, text string, placing bool) domain.Option[string] {
		return CallDisabledReason(en, e, accounts, reg, text, placing, 0)
	}
	run := state.EngineRunningStatus()
	isTrue(t, r(run, true, true, "600", false).IsNone())
	eq(t, optStr(r(run, false, false, "600", false)), "Some(Add an account first.)")
	eq(t, optStr(r(run, true, false, "600", false)), "Some(No account is registered.)")
	eq(t, optStr(r(run, true, true, "  ", false)), "Some(Enter a number or address.)")
	isTrue(t, r(state.EngineStartingStatus(), true, true, "6", false).IsSome())
	isTrue(t, r(state.EngineStoppedStatus(), true, true, "6", false).IsSome())
	isTrue(t, r(state.EngineFailedStatus(domain.NewPresentableError("t", "d")), true, true, "6", false).IsSome())
	isTrue(t, r(run, true, true, "6", true).IsSome())
	isTrue(t, CallDisabledReason(en, run, true, true, "6", false, 3).IsNone())
	eq(t, optStr(CallDisabledReason(en, run, true, true, "6", false, 4)), "Some(Maximum of 4 calls reached. End a call first.)")
}

// The core refuses "user@host" (owner report, Windows, 2026-11-30: the call-back of a recent call failed): a dial surface
// gives it the sip: scheme; a URI, a number and a bare user part pass unchanged.
func TestDialURIAddsTheSchemeToAnAddress(t *testing.T) {
	for in, want := range map[string]string{
		"2015@centrex.example.org":       "sip:2015@centrex.example.org",
		"  bob@example.org ":             "sip:bob@example.org",
		"sip:bob@example.org":            "sip:bob@example.org",
		"SIPS:bob@example.org":           "SIPS:bob@example.org",
		"+33123456789":                   "+33123456789",
		"710":                            "710",
		"":                               "",
		"sip:2015@centrex.example.org:5": "sip:2015@centrex.example.org:5",
	} {
		if got := DialURI(in); got != want {
			t.Errorf("DialURI(%q) = %q, want %q", in, got, want)
		}
	}
}

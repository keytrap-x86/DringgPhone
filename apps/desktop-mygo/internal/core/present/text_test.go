package present

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"
)

// Rust: text.rs::sanitisation_table
// CORE-378, CORE-379, CORE-382, CORE-383, CORE-385
func TestSanitisationTable(t *testing.T) {
	rows := []struct{ name, input, expected string }{
		{"plain", "Alice", "Alice"},
		{"control characters dropped", "Al\u0000i\u0007ce\u001B[31m", "Alice[31m"},
		{"newline and tab become one space", "Alice\r\n\tSmith", "Alice Smith"},
		{"RTL override", "\u202Egpj.exe", "gpj.exe"},
		{"bidi isolates and marks", "A\u2066B\u2069\u200FC\u200E", "ABC"},
		{"zero width", "A\u200B\u200D\uFEFFB", "AB"},
		{"line and paragraph separators", "A\u2028B\u2029C", "ABC"},
		{"private use", "A\uE000B", "AB"},
		{"whitespace collapsed", "   A     B   ", "A B"},
		{"markup stays literal text", "<b>bold</b> **x** [l](http://e)", "<b>bold</b> **x** [l](http://e)"},
		{"only invisible characters", "\u202E\u200B\u0007", ""},
		{"empty", "", ""},
	}
	for _, r := range rows {
		eq(t, SanitizeDefault(r.input), r.expected, r.name)
	}
	capped := SanitizeDefault(strings.Repeat("a", 5_000))
	eq(t, utf8.RuneCountInString(capped), MaxCharacters+1, "64 characters and an ellipsis")
	isTrue(t, strings.HasSuffix(capped, "\u2026"))
}

// Rust: text.rs::noncharacters_and_nbsp_and_nel
// CORE-379, CORE-380
func TestNoncharactersAndNbspAndNel(t *testing.T) {
	eq(t, SanitizeDefault("A\uFFFFB\uFDD0C"), "ABC")
	eq(t, SanitizeDefault("A\u00A0\u3000B"), "A B", "space separators collapse to one space")
	eq(t, SanitizeDefault("A\u0085B"), "AB", "NEL is a control character")
}

// Rust: text.rs::combining_mark_flood_is_limited
// CORE-381
func TestCombiningMarkFloodIsLimited(t *testing.T) {
	zalgo := "a" + strings.Repeat("\u0301", 100) + "b"
	out := SanitizeDefault(zalgo)
	isTrue(t, utf8.RuneCountInString(out) <= 2+1+1)
	isTrue(t, strings.HasSuffix(out, "b"))
}

// Rust: text.rs::pathologically_long_input_is_bounded
// CORE-384
func TestPathologicallyLongInputIsBounded(t *testing.T) {
	huge := strings.Repeat("x", 5_000_000)
	isTrue(t, utf8.RuneCountInString(SanitizeDefault(huge)) <= MaxCharacters+1)
	isTrue(t, utf8.RuneCountInString(CallerNameFromURI(en, huge)) <= MaxCharacters+1)
}

// Rust: text.rs::caller_name_from_uris
// CORE-388, CORE-389
func TestCallerNameFromUris(t *testing.T) {
	eq(t, CallerNameFromURI(en, "\"Alice\" <sip:alice@example.com>"), "Alice")
	eq(t, CallerNameFromURI(en, "sip:600@pbx;tag=1"), "600@pbx")
	eq(t, CallerNameFromURI(en, ""), "Unknown caller")
	eq(t, CallerNameFromURI(en, "\u202E\u200B"), "Unknown caller")
	eq(t, CallerNameFromURI(en, "<sip:\u202E12345@evil>"), "12345@evil")
	eq(t, CallerNameFromURI(en, "\"\u202Eevil\u0007\nname\" <sip:x@y>"), "evil name")
}

// Rust: text.rs::duration_format
// CORE-394
func TestDurationFormat(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0.0, "00:00"}, {59.9, "00:59"}, {61.0, "01:01"}, {3599.0, "59:59"}, {3600.0, "1:00:00"},
		{3725.0, "1:02:05"}, {-4.0, "00:00"}, {math.NaN(), "00:00"}, {math.Inf(1), "00:00"},
	}
	for _, c := range cases {
		eq(t, FormatDuration(c.in), c.want, c.in)
	}
}

// Rust: text.rs::accented_names_are_intact
func TestAccentedNamesAreIntact(t *testing.T) {
	uri := "\"BALL Eug\u00E8ne\" <sip:612@pbx>;tag=1"
	eq(t, RemotePartyName(en, uri), "BALL Eug\u00E8ne")
	eq(t, CallerNameFromURI(en, uri), "BALL Eug\u00E8ne")
	eq(t, SanitizeDefault("Zo\u00EB Fran\u00E7ois \U0001F4DE"), "Zo\u00EB Fran\u00E7ois \U0001F4DE")
	// Truncation is on characters, never inside a code point.
	long := strings.Repeat("\u00E8", 200)
	eq(t, SanitizeDefault(long), strings.Repeat("\u00E8", MaxCharacters)+"\u2026")
}

// Rust: text.rs::remote_party_names
// CORE-392
func TestRemotePartyNames(t *testing.T) {
	eq(t, RemotePartyName(en, "sip:600@pbx"), "600@pbx")
	eq(t, RemotePartyName(en, "\"Alice\" <sip:1001@pbx>"), "Alice")
	eq(t, RemotePartyName(en, "<sip:1001@pbx;transport=tcp>"), "1001@pbx")
	eq(t, RemotePartyName(en, ""), "Unknown")
	eq(t, RemotePartyName(en, "SIP:Bob@X"), "Bob@X")
	eq(t, RemotePartyName(en, "sips:sip:x@y"), "x@y")
	eq(t, RemotePartyName(en, "<>"), "Unknown")
}

// Rust: text.rs::remote_addresses_are_clean_display_text
// CORE-391
func TestRemoteAddressesAreCleanDisplayText(t *testing.T) {
	eq(t, RemotePartyAddress("\"BALL Eug\u00E8ne\" <sip:2024-visionic@217.169.242.153>;tag=123"), "2024-visionic@217.169.242.153")
	eq(t, RemotePartyAddress("\"Desk <West>\" <sips:desk@example.com;transport=tls?subject=hello>"), "desk@example.com")
	eq(t, RemotePartyAddress("SIP:Bob@X;transport=tcp"), "Bob@X")
	eq(t, RemotePartyAddress("sip:alice@example.com?reply-to=bob@pbx"), "alice@example.com")
	eq(t, RemotePartyAddress("tel:+33123456789;phone-context=example.com"), "+33123456789")
	eq(t, RemotePartyAddress("<sip:\u202Ealice\u0007@example.com>"), "alice@example.com")
	eq(t, RemotePartyAddress("<>"), "")
	eq(t, RemotePartyAddress("\"Alice\" <sip:broken"), "")
	isTrue(t, utf8.RuneCountInString(RemotePartyAddress(strings.Repeat("x", 5_000_000))) <= 121)
}

// Rust: text.rs::damaged_display_names_fall_back_to_the_address_without_guessing
// CORE-393, CORE-392
func TestDamagedDisplayNamesFallBackToTheAddressWithoutGuessing(t *testing.T) {
	eq(t, RemotePartyName(en, "\"BALL Eug\u00E8ne\" <sip:2024-visionic@pbx>"), "BALL Eug\u00E8ne")
	eq(t, RemotePartyName(en, "\"BALL Eug\uFFFDne\" <sip:2024-visionic@pbx>"), "2024-visionic@pbx")
	eq(t, CallerNameFromURI(en, "\"BALL Eug\uFFFDne\" <sip:2024-visionic@pbx>"), "2024-visionic@pbx")
	eq(t, RemotePartyName(en, "\"Desk <West>\" <sip:desk@pbx>"), "Desk <West>")
	eq(t, RemotePartyName(en, "\"\uFFFD\" <sip:\uFFFD@pbx>"), "Unknown")
}

// new (no Rust test) CORE-386
func TestSanitizeDeviceNameHasNoLimit(t *testing.T) {
	long := strings.Repeat("m", 500)
	eq(t, SanitizeDeviceName("  "+long+"\u202E\u0007  "), long, "no character limit, same removals")
	eq(t, utf8.RuneCountInString(SanitizeDefault(long)), MaxCharacters+1)
}

// new (no Rust test) CORE-650, CORE-651
func TestRemotePartyNameKeepsInnerWhitespaceOfTheName(t *testing.T) {
	eq(t, RemotePartyName(en, "\"  Alice  \" <sip:x@y>"), "  Alice  ")
	eq(t, RemotePartyName(en, "\"\" <sip:x@y>"), "x@y", "an empty name falls through to the address")
	eq(t, RemotePartyName(en, "\"\"\"Bob\"\"\" <sip:x@y>"), "Bob", "all outer quotes are trimmed")
}

// new (no Rust test) CORE-653
func TestCallerNameFromUriOfEmptyNameAddressIsUnknown(t *testing.T) {
	eq(t, CallerNameFromURI(en, "<>"), "Unknown")
	eq(t, CallerNameFromURI(en, "   "), "Unknown caller")
	eq(t, CallerNameFromURI(fr, ""), "Appelant inconnu")
}

package links

import (
	"strings"
	"testing"
	"unicode"
)

func ok(t *testing.T, raw string) string {
	t.Helper()
	r, err := ParseCallLink(raw)
	if err != nil {
		t.Fatalf("%q: %v", raw, err)
	}
	return r.Destination
}

func bad(t *testing.T, raw string) LinkError {
	t.Helper()
	_, err := ParseCallLink(raw)
	if err == nil {
		t.Fatalf("%q accepted", raw)
	}
	return err.(LinkError)
}

// Rust: links.rs::accepted_links_table
// Parity rows: PLAT-032, PLAT-037, PLAT-038, PLAT-039, PLAT-042, PLAT-043.
func TestAcceptedLinksTable(t *testing.T) {
	rows := [][2]string{
		{"sip:alice@example.com", "sip:alice@example.com"},
		{"SIP:alice@example.com", "sip:alice@example.com"},
		{"sips:alice@example.com:5061", "sips:alice@example.com:5061"},
		{"sip:600@pbx.local", "sip:600@pbx.local"},
		{"sip:example.com", "sip:example.com"},
		{"sip://alice@example.com", "sip:alice@example.com"},
		{"sip:alice@[2001:db8::1]:5060", "sip:alice@[2001:db8::1]:5060"},
		{"sip:alice:secret@example.com", "sip:alice@example.com"},
		{"sip:alice@example.com;transport=tcp", "sip:alice@example.com"},
		{"sip:alice@example.com?Subject=hi&Priority=urgent", "sip:alice@example.com"},
		{"sip:%2B4930123@example.com", "sip:+4930123@example.com"},
		{"sip:+1-555;phone-context=x@example.com", "sip:+1-555;phone-context=x@example.com"},
		{"tel:+1-555-123-4567", "+15551234567"},
		{"tel:+49 (30) 1234.5678", "+493012345678"},
		{"tel:%2B4930123", "+4930123"},
		{"tel:600;phone-context=example.com", "600"},
		{"tel:*21#", "*21#"},
		{"  tel:600  ", "600"},
	}
	for _, r := range rows {
		if got := ok(t, r[0]); got != r[1] {
			t.Errorf("%q: got %q want %q", r[0], got, r[1])
		}
	}
	if r, _ := ParseCallLink("tel:600"); r.Scheme != SchemeTel {
		t.Error("scheme tel")
	}
	if r, _ := ParseCallLink("sips:a@b"); r.Scheme != SchemeSips {
		t.Error("scheme sips")
	}
}

// Rust: links.rs::hostile_links_table
// Parity rows: PLAT-032, PLAT-034, PLAT-035, PLAT-036, PLAT-037, PLAT-038, PLAT-040, PLAT-041, PLAT-043, PLAT-044.
func TestHostileLinksTable(t *testing.T) {
	long := "sip:" + strings.Repeat("a", 600) + "@example.com"
	longResult := "sip:" + strings.Repeat("a", 300) + "@example.com"
	rows := []struct {
		raw  string
		want LinkError
	}{
		{"https://example.com", ErrNotACallLink},
		{"--trace", ErrNotACallLink},
		{"", ErrNotACallLink},
		{"sip:alice@example.com\r\nVia: evil", malformed("control characters")},
		{"sip:alice\u0007@example.com", malformed("control characters")},
		{"sip:alice%0D%0AVia:%20x@example.com", malformed("encoded control or non-ASCII characters")},
		{"sip:alice@example.com%0d%0a", malformed("encoded control or non-ASCII characters")},
		{"sip:alice%00@example.com", malformed("encoded control or non-ASCII characters")},
		{"sip:al%ZZice@example.com", malformed("bad percent-encoding")},
		{"sip:alice@example.com%", malformed("bad percent-encoding")},
		{"sip:älice@example.com", malformed("non-ASCII characters")},
		{"sip:alice@exämple.com", malformed("non-ASCII characters")},
		{"sip:alice@‮moc.elpmaxe", malformed("non-ASCII characters")},
		{"sip:alice@%C3%A4.com", malformed("encoded control or non-ASCII characters")},
		{"sip:alice@exa mple.com", malformed("invalid host")},
		{"sip:alice@example.com:0", malformed("invalid host")},
		{"sip:alice@example.com:99999", malformed("invalid host")},
		{"sip:alice@[not-v6]", malformed("invalid host")},
		{"sip:", malformed("invalid host")},
		{"sip:@example.com", malformed("invalid user part")},
		{"sip:a<b>@example.com", malformed("invalid user part")},
		{"tel:1-800-FLOWERS", malformed("letters in a telephone number")},
		{"tel:abc", malformed("letters in a telephone number")},
		{"tel:12+34", malformed("'+' only at the start")},
		{"tel:---", malformed("no digits")},
		{"tel:600<script>", malformed("letters in a telephone number")},
		{"tel:600<>&", malformed("invalid characters in a telephone number")},
		{"tel:%0A600", malformed("encoded control or non-ASCII characters")},
		{long, ErrTooLong},
		{longResult, ErrTooLong},
		{strings.Repeat("x", 1000), ErrNotACallLink},
	}
	for _, r := range rows {
		if got := bad(t, r.raw); got != r.want {
			t.Errorf("%q: got %+v want %+v", r.raw, got, r.want)
		}
	}
}

// Rust: links.rs::links_are_picked_from_arguments
// DEVIATION (F9): a launch keeps ONE link (the first); Rust kept every link-looking argument up to a bound.
func TestLinksArePickedFromArguments(t *testing.T) {
	args := []string{"--trace", "tel:600", "sip:a@b", "SIPS:c@d", "file.txt", "tel:1", "tel:2"}
	if got := CallLinksIn(args, 3); strings.Join(got, ",") != "tel:600" {
		t.Errorf("got %v", got)
	}
	if n := len(CallLinksIn(args, 10)); n != 1 {
		t.Errorf("got %d", n)
	}
	if n := len(CallLinksIn(args, 0)); n != 0 {
		t.Errorf("max 0: %d", n)
	}
	if got := CallLinksIn([]string{"--trace", "x"}, 3); got == nil || len(got) != 0 {
		t.Errorf("no link: %#v", got)
	}
}

// new (F9): hostile argument vectors. Link mode honours NO flag and keeps the first link only.
func TestParseInvocationTable(t *testing.T) {
	const open = OpenLinkFlag
	rows := []struct {
		name  string
		args  []string
		kind  InvocationKind
		flags []string
		link  string
	}{
		{"no arguments", nil, InvocationNormal, []string{}, ""},
		{"flags only", []string{"--start-in-tray", "--x"}, InvocationNormal, []string{"--start-in-tray", "--x"}, ""},
		{"plain link", []string{"tel:600"}, InvocationLink, nil, "tel:600"},
		{"flag before the link", []string{"--start-in-tray", "tel:600"}, InvocationLink, nil, "tel:600"},
		{"flag after the link", []string{"tel:600", "--start-in-tray"}, InvocationLink, nil, "tel:600"},
		{"second link", []string{"tel:1", "sip:a@b"}, InvocationLink, nil, "tel:1"},
		{"open-link and link", []string{open, "sip:a@b"}, InvocationLink, nil, "sip:a@b"},
		{"open-link, link, injected flag (windows %1 quote break-out)", []string{open, `sip:a`, "--some-flag", "x", ""}, InvocationLink, nil, "sip:a"},
		{"open-link, link, injected second link", []string{open, "tel:1", "tel:2"}, InvocationLink, nil, "tel:1"},
		{"one argument with quotes and a flag inside", []string{`sip:a" --some-flag x "`}, InvocationLink, nil, `sip:a" --some-flag x "`},
		{"malformed link still switches the mode", []string{"--start-in-tray", "sip:"}, InvocationLink, nil, "sip:"},
		{"open-link with nothing after it", []string{open}, InvocationLink, nil, ""},
		{"open-link followed by a flag-looking value", []string{open, "--start-in-tray"}, InvocationLink, nil, ""},
		{"open-link followed by a flag, then a link", []string{open, "--start-in-tray", "tel:1"}, InvocationLink, nil, ""},
		{"flags before open-link are dropped", []string{"--start-in-tray", open, "tel:1"}, InvocationLink, nil, "tel:1"},
		{"a link before open-link is not the link", []string{"tel:9", open, "tel:1"}, InvocationLink, nil, "tel:1"},
		{"two open-links: the first wins", []string{open, "--x", open, "tel:1"}, InvocationLink, nil, ""},
		{"open-link as a link value", []string{open, open}, InvocationLink, nil, ""},
		{"leading space link", []string{"  sip:a@b"}, InvocationLink, nil, "  sip:a@b"},
		{"not a scheme we handle", []string{"https://example.com", "--x"}, InvocationNormal, []string{"https://example.com", "--x"}, ""},
	}
	for _, r := range rows {
		got := ParseInvocation(r.args)
		if got.Kind != r.kind || got.Link != r.link || strings.Join(got.Flags, "\x00") != strings.Join(r.flags, "\x00") || (r.kind == InvocationLink && got.Flags != nil) {
			t.Errorf("%s: %q -> %+v", r.name, r.args, got)
		}
		if got.HasLink() != (r.link != "") {
			t.Errorf("%s: HasLink", r.name)
		}
	}
	// the arguments slice is never aliased by Flags
	in := []string{"--a"}
	inv := ParseInvocation(in)
	inv.Flags[0] = "--b"
	if in[0] != "--a" {
		t.Error("aliased")
	}
}

// Rust: links.rs::results_never_contain_controls_or_spaces
func TestResultsNeverContainControlsOrSpaces(t *testing.T) {
	for _, raw := range []string{"tel:+1 555 1234", "sip:%20alice@x", "sip:alice@x?%0d%0a"} {
		if r, err := ParseCallLink(raw); err == nil {
			for _, c := range r.Destination {
				if unicode.IsControl(c) || c == ' ' {
					t.Errorf("%q -> %q", raw, r.Destination)
				}
			}
		}
	}
}

// new (no Rust test): ASCII-only scheme case folding (Go strings.ToLower would accept these).
// Parity rows: PLAT-032.
func TestSchemeCaseFoldingIsASCIIOnly(t *testing.T) {
	for _, raw := range []string{"sİp:a@b", "ſip:a@b", "sipK:a@b", "telİ:1"} {
		if got := bad(t, raw); got != ErrNotACallLink {
			t.Errorf("%q: %+v", raw, got)
		}
		if LooksLikeCallLink(raw) {
			t.Errorf("%q looks like a link", raw)
		}
	}
}

// new (no Rust test): IPv6 literals; zones are rejected like Rust Ipv6Addr, IPv4 in brackets is not IPv6.
// Parity rows: PLAT-040.
func TestIPv6LiteralRules(t *testing.T) {
	for _, raw := range []string{"sip:a@[fe80::1%25eth0]", "sip:a@[1.2.3.4]", "sip:a@[::1", "sip:a@::1", "sip:a@[]"} {
		if got := bad(t, raw); got != malformed(ReasonHost) {
			t.Errorf("%q: %+v", raw, got)
		}
	}
	for _, raw := range []string{"sip:a@[::1]", "sip:a@[::ffff:1.2.3.4]:5060"} {
		ok(t, raw)
	}
}

// new (no Rust test): `%+A` (Rust from_str_radix accepts a sign) is still rejected, with the bad-percent text.
// Parity rows: PLAT-044.
func TestSignedHexEscapeIsRejected(t *testing.T) {
	for _, raw := range []string{"sip:%+Aa@b", "tel:%+4", "sip:a@b%-1"} {
		if got := bad(t, raw); got.Kind != KindMalformed {
			t.Errorf("%q: %+v", raw, got)
		}
	}
	if got := bad(t, "sip:%+Aa@b"); got != malformed(ReasonPercent) {
		t.Errorf("text %+v", got)
	}
}

// new (no Rust test): boundaries of the length limits and of the port range.
// Parity rows: PLAT-034, PLAT-040, PLAT-041.
func TestLimitsBoundaries(t *testing.T) {
	raw := "tel:" + strings.Repeat("1", MaxLinkLen-4)
	if got := bad(t, raw); got != ErrTooLong { // 508 digits: result > 256
		t.Errorf("%+v", got)
	}
	if got := bad(t, raw+"1"); got != ErrTooLong {
		t.Errorf("%+v", got)
	}
	ok(t, "tel:"+strings.Repeat("1", MaxDialLen-1)) // 255 digits
	ok(t, "sips:a@b:65535")
	if got := bad(t, "sips:a@b:65536"); got != malformed(ReasonHost) {
		t.Errorf("%+v", got)
	}
	if got := bad(t, "sip:a@"+strings.Repeat("a", 254)); got != malformed(ReasonHost) {
		t.Errorf("%+v", got)
	}
	if got := bad(t, "sip:a@.example.com"); got != malformed(ReasonHost) {
		t.Errorf("%+v", got)
	}
}

// new (no Rust test): invalid UTF-8 arguments (possible in Go, impossible in Rust &str) are rejected, never panic.
// Parity rows: PLAT-036.
func TestInvalidUTF8Argument(t *testing.T) {
	if got := bad(t, "sip:a\xff@b"); got != malformed(ReasonNonASCII) {
		t.Errorf("%+v", got)
	}
	if got := CallLinksIn([]string{"\xff", "tel:1"}, 5); len(got) != 1 || got[0] != "tel:1" {
		t.Error("picked")
	}
	if len(CallLinksIn([]string{"tel:1"}, -1)) != 0 {
		t.Error("negative max")
	}
}

// Value-taking flags: the value of such a flag is data of the flag, never a link; a link launch still honours no flag;
// --help / -h anywhere wins over everything.
func TestParseInvocationValueFlagsAndHelp(t *testing.T) {
	const open = OpenLinkFlag
	vf := []string{"--autopilot", "--watchdog", "--exit-after", "--lang"}
	rows := []struct {
		name  string
		args  []string
		kind  InvocationKind
		flags []string
		link  string
		help  bool
	}{
		{"autopilot destination that looks like a link stays a flag value", []string{"--autopilot", "sip:1001@x"}, InvocationNormal, []string{"--autopilot", "sip:1001@x"}, "", false},
		{"lang value that looks like a link", []string{"--lang", "sip:x"}, InvocationNormal, []string{"--lang", "sip:x"}, "", false},
		{"watchdog and exit-after values", []string{"--watchdog", "tel:1", "--exit-after", "sip:2"}, InvocationNormal, []string{"--watchdog", "tel:1", "--exit-after", "sip:2"}, "", false},
		{"a value flag consumes whatever follows, flags included", []string{"--lang", "--null-audio", "--trace"}, InvocationNormal, []string{"--lang", "--null-audio", "--trace"}, "", false},
		{"a real link after the value is still a link launch", []string{"--autopilot", "sip:1001@x", "tel:600"}, InvocationLink, nil, "tel:600", false},
		{"a real link before the flag is a link launch and honours no flag", []string{"tel:600", "--autopilot", "sip:1001@x"}, InvocationLink, nil, "tel:600", false},
		{"the Windows %1 break-out is a link even after a value flag's value", []string{"--lang", "fr", `sip:a`, "--autopilot", "x"}, InvocationLink, nil, "sip:a", false},
		{"open-link as the value of a value flag is data", []string{"--lang", open, "tel:1"}, InvocationLink, nil, "tel:1", false},
		{"open-link as the value of a value flag, no link left", []string{"--lang", open}, InvocationNormal, []string{"--lang", open}, "", false},
		{"value flag as the last argument has no value", []string{"--null-audio", "--autopilot"}, InvocationNormal, []string{"--null-audio", "--autopilot"}, "", false},
		{"the value of a value flag that is itself a value flag: the next argument is a link", []string{"--lang", "--autopilot", "sip:z"}, InvocationLink, nil, "sip:z", false},
		{"the value of a value flag that is itself a value flag, its value consumed", []string{"--lang", "--autopilot", "x", "sip:z"}, InvocationLink, nil, "sip:z", false},
		{"open-link still wins over earlier flag values", []string{"--autopilot", "sip:1@x", open, "tel:2"}, InvocationLink, nil, "tel:2", false},
		{"help alone", []string{"--help"}, InvocationNormal, []string{"--help"}, "", true},
		{"-h alone", []string{"-h"}, InvocationNormal, []string{"-h"}, "", true},
		{"help with a link", []string{"sip:1@x", "--help"}, InvocationLink, nil, "sip:1@x", true},
		{"help before a link", []string{"-h", "tel:1"}, InvocationLink, nil, "tel:1", true},
		{"help after open-link", []string{open, "tel:1", "--help"}, InvocationLink, nil, "tel:1", true},
		{"help as the value of a value flag still wins", []string{"--lang", "--help"}, InvocationNormal, []string{"--lang", "--help"}, "", true},
		{"help with an autopilot run", []string{"--autopilot", "x", "--help"}, InvocationNormal, []string{"--autopilot", "x", "--help"}, "", true},
		{"no help", []string{"--helpx", "-hh"}, InvocationNormal, []string{"--helpx", "-hh"}, "", false},
	}
	for _, r := range rows {
		got := ParseInvocation(r.args, vf...)
		if got.Kind != r.kind || got.Link != r.link || got.Help != r.help || strings.Join(got.Flags, "\x00") != strings.Join(r.flags, "\x00") || (r.kind == InvocationLink && got.Flags != nil) {
			t.Errorf("%s: %q -> %+v", r.name, r.args, got)
		}
	}
	// without the set the old behaviour stays: the value is scanned
	if got := ParseInvocation([]string{"--autopilot", "sip:1001@x"}); got.Kind != InvocationLink {
		t.Errorf("without value flags the argument is scanned: %+v", got)
	}
	if got := CallLinksIn([]string{"--autopilot", "sip:1@x"}, 3, vf...); len(got) != 0 {
		t.Errorf("CallLinksIn with value flags: %v", got)
	}
	// hostile vectors stay refused as links
	for _, raw := range []string{"sip:a@b\r\nX", "sip:a%0d%0a@b", "tel:abc"} {
		if _, err := ParseCallLink(raw); err == nil {
			t.Errorf("%q must stay refused", raw)
		}
	}
}

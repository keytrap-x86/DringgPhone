// Package links turns command-line arguments and forwarded launches into call links (`sip:`, `sips:`, `tel:`). It is a
// port of `dringg-app-platform/src/links.rs` and is PURE: no MyGo, no operating system, no file.
//
// A link is a dial request that only PRE-FILLS the dial field. Nothing here dials: a link is untrusted input (any web
// page can open one), so the user always presses Call.
//
// What is kept: `sip[s]:user@host[:port]` (URI parameters after the host and headers `?...` are dropped, a password in
// the user part is dropped) and the number of `tel:` (visual separators removed by textutil.SanitisePaste, parameters
// dropped). Rejected: control characters (raw or percent-encoded), non-ASCII, letters in a telephone number, malformed
// percent-encoding, hosts with characters outside [A-Za-z0-9.-] and anything but a plain IPv6 literal, anything longer
// than MaxLinkLen (raw) or MaxDialLen (result).
//
// DOC VERSUS CODE (PLAT-039, deliberately kept like the Rust CODE and its test, not like its doc comment): `;`
// parameters that appear BEFORE the `@` stay in the destination (`sip:+1-555;phone-context=x@example.com` keeps them);
// only parameters after the host are dropped.
package links

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"dringgphone/desktop/internal/core/textutil"
)

const (
	// MaxLinkLen is the longest raw argument that is looked at (bytes).
	MaxLinkLen = 512
	// MaxDialLen is the longest destination put into the dial field (bytes).
	MaxDialLen = 256
)

// Scheme is one of the three call-link schemes.
type Scheme int

const (
	SchemeSip Scheme = iota + 1
	SchemeSips
	SchemeTel
)

// AllSchemes lists the schemes in the order of the Rust `LinkScheme::ALL`.
var AllSchemes = [3]Scheme{SchemeSip, SchemeSips, SchemeTel}

// String is the scheme text without the colon ("sip"); "" for an invalid value.
func (s Scheme) String() string {
	switch s {
	case SchemeSip:
		return "sip"
	case SchemeSips:
		return "sips"
	case SchemeTel:
		return "tel"
	}
	return ""
}

// DialRequest is what a link asks for: put Destination into the dial field and bring the window forward.
type DialRequest struct {
	Scheme      Scheme
	Destination string
}

// ErrorKind classifies a LinkError.
type ErrorKind int

const (
	// KindNotACallLink: not a sip:/sips:/tel: link (ignored silently).
	KindNotACallLink ErrorKind = iota + 1
	KindTooLong
	KindMalformed
)

// LinkError is a rejected link. It is comparable: tests compare it with ==.
type LinkError struct {
	Kind   ErrorKind
	Reason string // only for KindMalformed
}

func (e LinkError) Error() string {
	switch e.Kind {
	case KindNotACallLink:
		return "not a call link"
	case KindTooLong:
		return "call link too long"
	}
	return "malformed call link: " + e.Reason
}

// The rejection values.
var (
	ErrNotACallLink = LinkError{Kind: KindNotACallLink}
	ErrTooLong      = LinkError{Kind: KindTooLong}
)

func malformed(reason string) LinkError { return LinkError{Kind: KindMalformed, Reason: reason} }

// Reasons of KindMalformed errors (the Rust texts).
const (
	ReasonControl       = "control characters"
	ReasonNonASCII      = "non-ASCII characters"
	ReasonEncodedBad    = "encoded control or non-ASCII characters"
	ReasonPercent       = "bad percent-encoding"
	ReasonHost          = "invalid host"
	ReasonUser          = "invalid user part"
	ReasonTelLetters    = "letters in a telephone number"
	ReasonTelCharacters = "invalid characters in a telephone number"
	ReasonTelPlus       = "'+' only at the start"
	ReasonTelNoDigits   = "no digits"
)

// asciiLower lower-cases ASCII letters only (Rust to_ascii_lowercase). strings.ToLower would fold "ſip" and "sİp" onto
// "sip".
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

func schemeOf(s string) (Scheme, string, bool) {
	name, rest, ok := strings.Cut(s, ":")
	if !ok {
		return 0, "", false
	}
	switch asciiLower(name) {
	case "sip":
		return SchemeSip, rest, true
	case "sips":
		return SchemeSips, rest, true
	case "tel":
		return SchemeTel, rest, true
	}
	return 0, "", false
}

// LooksLikeCallLink is true for arguments that look like a call link (the scheme only; ParseCallLink decides the rest).
func LooksLikeCallLink(arg string) bool {
	_, _, ok := schemeOf(strings.TrimLeftFunc(arg, unicode.IsSpace))
	return ok
}

// OpenLinkFlag is the argument the registered handler commands put in front of the link (Windows registry command
// `"<exe>" --open-link "%1"`, Linux `Exec=<exe> --open-link %u`). Everything after it is DATA (see ParseInvocation).
const OpenLinkFlag = "--open-link"

// InvocationKind tells how a launch's command line is to be read.
type InvocationKind int

const (
	// InvocationNormal: no call link anywhere; Flags are the arguments as given.
	InvocationNormal InvocationKind = iota + 1
	// InvocationLink: a launch on behalf of a call link (OpenLinkFlag present, or any argument that looks like a link).
	// NO flag is honoured.
	InvocationLink
)

// Invocation is a command line read once, by ParseInvocation.
type Invocation struct {
	Kind InvocationKind
	// Help is true when "--help" or "-h" appears ANYWHERE in the arguments (as a value of a flag too): help wins over
	// everything, including a link, and never launches the app. The app prints its usage and exits 0.
	Help bool
	// Flags: InvocationNormal only: the raw arguments (the app decides which ones it knows). Always nil for InvocationLink,
	// so a flag smuggled in through a link can never be honoured.
	Flags []string
	// Link is the first link of an InvocationLink, raw and untrusted (ParseCallLink decides). Empty when there is none
	// (`--open-link` followed by nothing or by something that is not a link).
	Link string
}

// HasLink reports whether the invocation carries a link.
func (i Invocation) HasLink() bool { return i.Kind == InvocationLink && i.Link != "" }

// ParseInvocation is the ONLY way the app interprets its command line (everything that reads os.Args must go through it).
//
// valueFlags are the flags of the application that take the NEXT argument as their value (`--autopilot <destination>`,
// `--lang <code>`, ...). That value is data of the flag, never a candidate link: without this, `--autopilot sip:1001@x` would
// turn the whole launch into a link invocation (no flag honoured: an autopilot run silently becomes a normal, interactive
// launch). The arguments are classified left to right exactly as the application's own flag loop reads them (a value flag
// consumes the next argument, whatever it is), so the two can never disagree. A launch for a link still honours no flag.
//
// A link is untrusted input, and the shell that opens it may split it into several arguments (Windows substitutes `%1`
// textually: the link `sip:a" --flag x "` becomes extra arguments). So:
//
//   - "--help" or "-h" anywhere (a value position included) makes Help true, whatever else is present.
//   - If OpenLinkFlag is among the arguments (and is not the value of a value flag), or ANY other argument looks like a
//     call link (the scheme only: a malformed link is still a link, it must not turn into a normal launch that honours
//     flags), the result is an InvocationLink: no flag is honoured and only ONE link is kept.
//   - With OpenLinkFlag, the link is the argument right AFTER its first occurrence, when that looks like a link; everything
//     else (a flag-looking value, further arguments, arguments before the flag) is dropped as data.
//   - Without it, the link is the first argument (not the value of a value flag) that looks like a link.
//   - Otherwise it is a normal invocation and every argument is a flag.
func ParseInvocation(args []string, valueFlags ...string) Invocation {
	isValueFlag := func(a string) bool { return slices.Contains(valueFlags, a) }
	// value[i]: args[i] is the value of the flag before it.
	value := make([]bool, len(args))
	help := false
	for i := 0; i < len(args); i++ {
		if args[i] == "--help" || args[i] == "-h" {
			help = true
		}
		if isValueFlag(args[i]) && i+1 < len(args) {
			value[i+1] = true
			i++
			if args[i] == "--help" || args[i] == "-h" {
				help = true
			}
		}
	}
	for i, a := range args {
		if a != OpenLinkFlag || value[i] {
			continue
		}
		inv := Invocation{Kind: InvocationLink, Help: help}
		if i+1 < len(args) && LooksLikeCallLink(args[i+1]) {
			inv.Link = args[i+1]
		}
		return inv
	}
	for i, a := range args {
		if !value[i] && LooksLikeCallLink(a) {
			return Invocation{Kind: InvocationLink, Help: help, Link: a}
		}
	}
	return Invocation{Kind: InvocationNormal, Help: help, Flags: append([]string{}, args...)}
}

// CallLinksIn returns the call link of a launch (raw; at most max, and never more than ONE: see ParseInvocation). Flags
// and anything else are skipped. A max below 1 returns none. valueFlags are as in ParseInvocation.
func CallLinksIn(args []string, max int, valueFlags ...string) []string {
	out := []string{}
	if inv := ParseInvocation(args, valueFlags...); inv.HasLink() && max >= 1 {
		out = append(out, inv.Link)
	}
	return out
}

func hexVal(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// percentDecode decodes %XX. It fails on bad escapes and on decoded bytes outside printable ASCII (CR, LF, NUL,
// non-ASCII ...).
//
// DEVIATION (error text only): Rust's from_str_radix also accepts a sign, so `%+A` decodes to 0x0A and is rejected as
// "encoded control or non-ASCII characters". Go decodes hex digits by hand: `%+A` is "bad percent-encoding". Both reject.
func percentDecode(s string) (string, error) {
	b := []byte(s)
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if b[i] != '%' {
			out = append(out, b[i])
			i++
			continue
		}
		if i+3 > len(b) {
			return "", malformed(ReasonPercent)
		}
		hi, ok1 := hexVal(b[i+1])
		lo, ok2 := hexVal(b[i+2])
		if !ok1 || !ok2 {
			return "", malformed(ReasonPercent)
		}
		out = append(out, hi<<4|lo)
		i += 3
	}
	for _, c := range out {
		if c < 0x20 || c >= 0x7F {
			return "", malformed(ReasonEncodedBad)
		}
	}
	return string(out), nil
}

func isAlnum(c rune) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

func validHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		// Rust Ipv6Addr::from_str: IPv6 only, no zone.
		a, err := netip.ParseAddr(host[1 : len(host)-1])
		return err == nil && a.Is6() && a.Zone() == ""
	}
	for _, c := range host {
		if !isAlnum(c) && c != '.' && c != '-' {
			return false
		}
	}
	return !strings.HasPrefix(host, ".") && !strings.HasPrefix(host, "-")
}

func validPort(p string) bool {
	if p == "" || len(p) > 5 {
		return false
	}
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

func validHostPort(hp string) bool {
	if strings.HasPrefix(hp, "[") {
		if end := strings.Index(hp, "]"); end >= 0 {
			host, rest := hp[:end+1], hp[end+1:]
			if !validHost(host) {
				return false
			}
			if rest == "" {
				return true
			}
			port, ok := strings.CutPrefix(rest, ":")
			return ok && validPort(port)
		}
	}
	if i := strings.LastIndex(hp, ":"); i >= 0 {
		return validHost(hp[:i]) && validPort(hp[i+1:])
	}
	return validHost(hp)
}

// validUser: RFC 3261 `user` characters (unreserved + user-unreserved), plus `#` (decoded %23, a DTMF digit).
func validUser(u string) bool {
	if u == "" {
		return false
	}
	for _, c := range u {
		if !isAlnum(c) && !strings.ContainsRune("-_.!~*'()&=+$,;?/#", c) {
			return false
		}
	}
	return true
}

func firstOf(s, sep string) string {
	before, _, _ := strings.Cut(s, sep)
	return before
}

func parseSip(scheme Scheme, rest string) (string, error) {
	rest = strings.TrimPrefix(rest, "//")
	// Headers (?Subject=...) are never applied: dropped before decoding.
	rest = firstOf(rest, "?")
	userinfo, hostpart, hasUser := "", rest, false
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		userinfo, hostpart, hasUser = rest[:i], rest[i+1:], true
	}
	// URI parameters after the host (;transport=..., ;maddr=...) are dropped.
	hostport, err := percentDecode(firstOf(hostpart, ";"))
	if err != nil {
		return "", err
	}
	if !validHostPort(hostport) {
		return "", malformed(ReasonHost)
	}
	if !hasUser {
		return scheme.String() + ":" + hostport, nil
	}
	u, err := percentDecode(userinfo)
	if err != nil {
		return "", err
	}
	u = firstOf(u, ":") // user:password@ -> the password is dropped
	if !validUser(u) {
		return "", malformed(ReasonUser)
	}
	return scheme.String() + ":" + u + "@" + hostport, nil
}

func parseTel(rest string) (string, error) {
	rest = strings.TrimPrefix(rest, "//")
	number, err := percentDecode(firstOf(rest, ";"))
	if err != nil {
		return "", err
	}
	for _, c := range number {
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' {
			return "", malformed(ReasonTelLetters)
		}
	}
	for _, c := range number {
		if !(c >= '0' && c <= '9' || strings.ContainsRune("+*#-.() ", c)) {
			return "", malformed(ReasonTelCharacters)
		}
	}
	if strings.Contains(number[min(1, len(number)):], "+") {
		return "", malformed(ReasonTelPlus)
	}
	digits := textutil.SanitisePaste(number)
	if !strings.ContainsAny(digits, "0123456789") {
		return "", malformed(ReasonTelNoDigits)
	}
	return digits, nil
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// ParseCallLink parses one argument. Only successful results may be shown (pre-filled), never dialled automatically.
func ParseCallLink(raw string) (DialRequest, error) {
	if len(raw) > MaxLinkLen {
		if LooksLikeCallLink(raw) {
			return DialRequest{}, ErrTooLong
		}
		return DialRequest{}, ErrNotACallLink
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			if LooksLikeCallLink(raw) {
				return DialRequest{}, malformed(ReasonControl)
			}
			return DialRequest{}, ErrNotACallLink
		}
	}
	scheme, rest, ok := schemeOf(strings.TrimSpace(raw))
	if !ok {
		return DialRequest{}, ErrNotACallLink
	}
	if !isASCII(rest) {
		return DialRequest{}, malformed(ReasonNonASCII)
	}
	var dest string
	var err error
	if scheme == SchemeTel {
		dest, err = parseTel(rest)
	} else {
		dest, err = parseSip(scheme, rest)
	}
	if err != nil {
		return DialRequest{}, err
	}
	if len(dest) > MaxDialLen {
		return DialRequest{}, ErrTooLong
	}
	// What the dial field keeps after a paste (present.Destination: trimmed).
	return DialRequest{Scheme: scheme, Destination: strings.TrimSpace(dest)}, nil
}

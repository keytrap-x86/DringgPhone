package realtime

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
	"golang.org/x/text/secure/bidirule"
	"golang.org/x/text/unicode/bidi"

	"dringgphone/desktop/internal/core/domain"
)

// AccountProof is account_proof (lib.rs:218): the hex SHA-256 over
//
//	"DRINGGPHONE-ACCOUNT-V1\n" then, for host, username, auth username, password: <byte length> ":" <bytes>
//
// where host is the canonical host of settings.Domain (port, case and trailing dot dropped), and the auth username
// is settings.AuthUsername when non-empty, else settings.Username. The proof binds a hosted account to the exact
// provider credentials without sending the password. The byte buffer is zeroed afterwards; the revealed password
// string itself cannot be (Go strings are immutable).
var (
	accountProofReplacer = strings.NewReplacer("ß", "ss", "ẞ", "ss", "ς", "σ", "‌", "", "‍", "")
	hostCtrlReplacer     = strings.NewReplacer("\t", "", "\n", "", "\r", "")
	labelSepReplacer     = strings.NewReplacer("\u3002", ".", "\uff0e", ".", "\uff61", ".")
)

func AccountProof(settings domain.StoredAccount, password domain.Secret) (string, error) {
	d := accountProofReplacer.Replace(settings.Domain)
	host, err := canonicalHost(d)
	if err != nil {
		return "", Error(MsgInvalidDomain)
	}
	auth := settings.Username
	if a, ok := settings.AuthUsername.Get(); ok && a != "" {
		auth = a
	}
	bytes := []byte("DRINGGPHONE-ACCOUNT-V1\n")
	for _, field := range []string{host, settings.Username, auth, password.Reveal()} {
		bytes = append(bytes, strconv.Itoa(len(field))...)
		bytes = append(bytes, ':')
		bytes = append(bytes, field...)
	}
	proof := sha256Hex(bytes)
	clear(bytes)
	return proof, nil
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// canonicalHost reproduces what Rust gets from reqwest::Url::parse("https://<domain>") (the WHATWG URL parser of the
// url crate) followed by host_str().trim_matches(['[',']']).trim_end_matches('.').to_ascii_lowercase(), and rejects
// what the Rust code rejects (user info, password, a path other than "/", a query, a fragment).
//
// Implemented: the authority split, the port check, IPv4 (decimal, octal, hex, short forms) and IPv6 canonical
// forms, percent-decoding of the host, forbidden host code points, and UTS #46 mapping for non-ASCII names through
// golang.org/x/net/idna (already in go.mod as an indirect requirement). Deliberately stricter than the url crate (it
// fails closed): a path of "." or ".." segments and an input that is not valid UTF-8.
//
// Known differences from the Rust build, both deliberate or unavoidable:
//   - Toolchain dependence of the IDNA tables: the UTS #46 mapping, validity and joiner tables come from
//     golang.org/x/net/idna and golang.org/x/text, which follow the Unicode version of this Go toolchain (Unicode 17
//     with the pinned toolchain), whereas the Rust build uses the tables of its idna/url crates (Unicode 18). A
//     code point added or re-classified between the two versions can be mapped or refused differently; the proof of
//     such a domain then differs from the Rust one (a host with such a character would have to be re-claimed).
//   - Dot-segment paths ("example.com/.", "example.com/..") are rejected here and accepted by the url crate (which
//     normalises them to "/"). Failing closed is intentional: the domain field of an account never holds a path.
//
// Fail-closed hardening beyond x/net/idna (the url crate rejects all of these): an empty punycode label, also when
// it is next to an ideographic full stop (U+3002, U+FF0E and U+FF61 are mapped to "." first), an empty host
// (".", ".."), and the Bidi Rule evaluated on the MAPPED labels (see checkBidi). Empty labels in general ("a..b",
// "example.com..") are NOT refused: the url crate accepts them (idna VerifyDnsLength is off), so refusing them would
// change the proof of an account the Rust client accepts.
func canonicalHost(input string) (string, error) {
	if !utf8.ValidString(input) {
		return "", errBadHost
	}
	// Only the trailing C0 controls and spaces go: the leading ones of "https://"+domain are inside the authority.
	in := strings.TrimRightFunc(input, func(r rune) bool { return r <= 0x20 })
	in = hostCtrlReplacer.Replace(in)
	in = strings.TrimLeft(in, "/\\")
	end := strings.IndexAny(in, "/\\?#")
	authority, tail := in, ""
	if end >= 0 {
		authority, tail = in[:end], in[end:]
	}
	// The path must come out as "/": nothing, "/" or "\" after the authority. A query or a fragment is refused.
	if tail != "" && tail != "/" && tail != "\\" {
		return "", errBadHost
	}
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		if userinfo := authority[:at]; userinfo != "" && userinfo != ":" {
			return "", errBadHost
		}
		authority = authority[at+1:]
	}
	hostPart, port := authority, ""
	if strings.HasPrefix(authority, "[") {
		close := strings.IndexByte(authority, ']')
		if close < 0 {
			return "", errBadHost
		}
		hostPart = authority[:close+1]
		rest := authority[close+1:]
		if rest != "" {
			p, ok := strings.CutPrefix(rest, ":")
			if !ok {
				return "", errBadHost
			}
			port = p
		}
	} else if i := strings.LastIndexByte(authority, ':'); i >= 0 {
		hostPart, port = authority[:i], authority[i+1:]
	}
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 32)
		if err != nil || n > 65535 {
			return "", errBadHost
		}
	}
	var host string
	if strings.HasPrefix(hostPart, "[") {
		a, err := parseIPv6(hostPart[1 : len(hostPart)-1])
		if err != nil {
			return "", err
		}
		host = "[" + a + "]"
	} else {
		h, err := parseDomainHost(hostPart)
		if err != nil {
			return "", err
		}
		host = h
	}
	host = strings.Trim(host, "[]")
	host = strings.TrimRight(host, ".")
	if host == "" {
		return "", errBadHost
	}
	return strings.ToLower(host), nil
}

var errBadHost = Error(MsgInvalidDomain)

var idnaProfile = idna.New(
	idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false), idna.CheckHyphens(false),
	idna.CheckJoiners(true), idna.BidiRule(), idna.VerifyDNSLength(false),
)

// parseDomainHost is the WHATWG "host parser" for a non-IPv6 host.
func parseDomainHost(raw string) (string, error) {
	decoded := percentDecode(raw)
	if !utf8.ValidString(decoded) {
		decoded = strings.ToValidUTF8(decoded, "�")
	}
	// UTS #46 maps these label separators to "."; do it first so that the label checks below see the real labels.
	decoded = labelSepReplacer.Replace(decoded)
	if !validLabelShape(decoded) {
		return "", errBadHost
	}
	ascii := decoded
	if !isASCII(decoded) || hasPunycodeLabel(decoded) {
		a, err := idnaProfile.ToASCII(decoded)
		if err != nil {
			return "", errBadHost
		}
		ascii = a
		if !validLabelShape(ascii) || !checkBidi(ascii) {
			return "", errBadHost
		}
	} else {
		ascii = strings.ToLower(decoded)
	}
	if ascii == "" {
		return "", errBadHost
	}
	for i := 0; i < len(ascii); i++ {
		c := ascii[i]
		if c <= 0x20 || c == 0x7f || strings.IndexByte("#/:<>?@[\\]^|%", c) >= 0 {
			return "", errBadHost
		}
	}
	if endsInNumber(ascii) {
		return parseIPv4(ascii)
	}
	return ascii, nil
}

// validLabelShape refuses an empty punycode label ("xn--"), which the idna crate rejects. Other empty labels are
// accepted, as the url crate does (VerifyDnsLength is false: "a..b" and "example.com.." parse; the canonical form
// then drops every trailing dot, and a host that ends up empty is refused by canonicalHost).
func validLabelShape(host string) bool {
	for _, l := range strings.Split(host, ".") {
		if strings.EqualFold(l, "xn--") {
			return false
		}
	}
	return true
}

// checkBidi evaluates the Bidi Rule (RFC 5893) on the labels AFTER the UTS #46 mapping. golang.org/x/net/idna takes
// the bidi class of the unmapped character, so a character that maps to a right-to-left letter (U+2135..U+2138, which
// map to Hebrew letters) escapes its check, while the url crate rejects the name. ascii is the ToASCII result; its
// labels are decoded back to Unicode (the mapped form) and, when any label holds a character of class R, AL or AN
// (a "Bidi domain name"), every label must satisfy the Bidi Rule (golang.org/x/text/secure/bidirule). A domain without
// right-to-left characters is not subject to the rule and passes unchanged.
func checkBidi(ascii string) bool {
	u, err := idnaProfile.ToUnicode(ascii)
	if err != nil {
		return false
	}
	labels := strings.Split(u, ".")
	rtl := false
	for _, r := range u {
		props, _ := bidi.LookupRune(r)
		switch props.Class() {
		case bidi.R, bidi.AL, bidi.AN:
			rtl = true
		}
	}
	if !rtl {
		return true
	}
	for _, l := range labels {
		if l != "" && !bidirule.ValidString(l) {
			return false
		}
	}
	return true
}

// hasPunycodeLabel reports a label starting with "xn--" (any case): such a label must be validated, as the url crate
// does, even in an all-ASCII name.
func hasPunycodeLabel(s string) bool {
	for _, l := range strings.Split(s, ".") {
		if len(l) >= 4 && strings.EqualFold(l[:4], "xn--") {
			return true
		}
	}
	return false
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			b = append(b, byte(v))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return string(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// endsInNumber is the WHATWG "ends in a number" check.
func endsInNumber(s string) bool {
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" {
		if len(parts) == 1 {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	last := parts[len(parts)-1]
	if last != "" && strings.Trim(last, "0123456789") == "" {
		return true
	}
	_, ok := parseIPv4Number(last)
	return ok
}

// parseIPv4Number is the WHATWG "IPv4 number parser".
func parseIPv4Number(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}
	base := 10
	switch {
	case len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X"):
		s, base = s[2:], 16
	case len(s) >= 2 && s[0] == '0':
		s, base = s[1:], 8
	}
	if s == "" {
		return 0, true
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseIPv4(s string) (string, error) {
	parts := strings.Split(s, ".")
	if parts[len(parts)-1] == "" && len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	if len(parts) > 4 {
		return "", errBadHost
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, ok := parseIPv4Number(p)
		if !ok {
			return "", errBadHost
		}
		nums[i] = n
	}
	for i := 0; i < len(nums)-1; i++ {
		if nums[i] > 255 {
			return "", errBadHost
		}
	}
	limit := uint64(1)
	for i := 0; i < 5-len(nums); i++ {
		limit *= 256
	}
	last := nums[len(nums)-1]
	if last >= limit {
		return "", errBadHost
	}
	ipv4 := last
	for i := 0; i < len(nums)-1; i++ {
		m := uint64(1)
		for j := 0; j < 3-i; j++ {
			m *= 256
		}
		ipv4 += nums[i] * m
	}
	return strconv.FormatUint(ipv4>>24&255, 10) + "." + strconv.FormatUint(ipv4>>16&255, 10) + "." +
		strconv.FormatUint(ipv4>>8&255, 10) + "." + strconv.FormatUint(ipv4&255, 10), nil
}

// parseIPv6 parses and serialises as WHATWG does: lower-case hex without leading zeros, the first longest run of two
// or more zero groups compressed, and an IPv4-mapped address written in hex (not dotted, unlike netip).
func parseIPv6(s string) (string, error) {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is6() || a.Zone() != "" || !strings.Contains(s, ":") {
		return "", errBadHost
	}
	b := a.As16()
	var g [8]uint16
	for i := range g {
		g[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
	}
	bestStart, bestLen := -1, 0
	for i := 0; i < 8; {
		if g[i] != 0 {
			i++
			continue
		}
		j := i
		for j < 8 && g[j] == 0 {
			j++
		}
		if j-i > bestLen {
			bestStart, bestLen = i, j-i
		}
		i = j
	}
	if bestLen < 2 {
		bestStart = -1
	}
	var out strings.Builder
	for i := 0; i < 8; i++ {
		if i == bestStart {
			if i == 0 {
				out.WriteString("::")
			} else {
				out.WriteString(":")
			}
			i += bestLen - 1
			continue
		}
		out.WriteString(strconv.FormatUint(uint64(g[i]), 16))
		if i != 7 {
			out.WriteString(":")
		}
	}
	return out.String(), nil
}

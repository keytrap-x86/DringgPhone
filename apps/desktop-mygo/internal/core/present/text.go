package present

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/i18n"
)

// Untrusted remote strings (SIP display names and URIs) into text that is safe to show. Ported from
// `NotificationText.swift`, `RemoteParty` and `DurationFormat` through Rust `presentation/text.rs`.
//
// There is no Unicode general-category table in the standard library for these purposes, so the categories the Swift
// code drops are covered by explicit ranges: Cc (control), Cf (format, incl. bidi controls, zero-width), Zl/Zp,
// private use, and noncharacters. Unassigned code points that are not noncharacters are NOT detected (CORE-652).

// MaxCharacters is the default limit of [SanitizeDefault].
const MaxCharacters = 64

// maxScalars is the upper bound on scalars examined, so a pathological string cannot cost much.
const maxScalars = 256

const maxCombiningMarks = 2

// UnknownCaller is "Unknown caller" in the localizer's language.
func UnknownCaller(loc i18n.Localizer) string { return loc.T(i18n.UnknownCaller) }

type runeRange struct{ lo, hi rune }

func inRanges(c rune, rs []runeRange) bool {
	for _, r := range rs {
		if c >= r.lo && c <= r.hi {
			return true
		}
	}
	return false
}

var formatRanges = []runeRange{
	{0x00AD, 0x00AD}, {0x0600, 0x0605}, {0x061C, 0x061C}, {0x06DD, 0x06DD}, {0x070F, 0x070F}, {0x0890, 0x0891},
	{0x08E2, 0x08E2}, {0x180E, 0x180E}, {0x200B, 0x200F}, {0x202A, 0x202E}, {0x2060, 0x2064}, {0x2066, 0x206F},
	{0xFEFF, 0xFEFF}, {0xFFF9, 0xFFFB}, {0x110BD, 0x110BD}, {0x110CD, 0x110CD}, {0x13430, 0x1343F},
	{0x1BCA0, 0x1BCA3}, {0x1D173, 0x1D17A}, {0xE0001, 0xE0001}, {0xE0020, 0xE007F},
}

var combiningRanges = []runeRange{
	{0x0300, 0x036F}, {0x0483, 0x0489}, {0x0591, 0x05BD}, {0x05BF, 0x05BF}, {0x05C1, 0x05C2}, {0x05C4, 0x05C5},
	{0x05C7, 0x05C7}, {0x0610, 0x061A}, {0x064B, 0x065F}, {0x0670, 0x0670}, {0x06D6, 0x06DC}, {0x06DF, 0x06E4},
	{0x06E7, 0x06E8}, {0x06EA, 0x06ED}, {0x0E31, 0x0E31}, {0x0E34, 0x0E3A}, {0x0E47, 0x0E4E}, {0x1AB0, 0x1AFF},
	{0x1DC0, 0x1DFF}, {0x20D0, 0x20FF}, {0x3099, 0x309A}, {0xFE00, 0xFE0F}, {0xFE20, 0xFE2F},
}

var privateRanges = []runeRange{
	{0xE000, 0xF8FF}, {0xF0000, 0xFFFFD}, {0x100000, 0x10FFFD}, {0xFDD0, 0xFDEF},
}

func isFormat(c rune) bool { return inRanges(c, formatRanges) }

func isSeparatorLineOrPara(c rune) bool { return c == 0x2028 || c == 0x2029 }

func isPrivateOrNoncharacter(c rune) bool {
	return inRanges(c, privateRanges) || (uint32(c)&0xFFFE) == 0xFFFE
}

func isCombiningMark(c rune) bool { return inRanges(c, combiningRanges) }

// isDroppedInvisible: never reaches the screen: format, line/paragraph separators, private use, noncharacters.
func isDroppedInvisible(c rune) bool {
	return isFormat(c) || isSeparatorLineOrPara(c) || isPrivateOrNoncharacter(c)
}

// Sanitize removes what could mislead or disrupt a layout: control characters, bidirectional overrides, zero-width and
// other format characters, line/paragraph separators, private-use code points, runaway combining marks and unbounded
// length. Tab/CR/LF read as one space; runs of spaces collapse. A longer text is cut to maxCharacters characters and
// gets an ellipsis.
func Sanitize(raw string, maxCharacters int) string {
	return sanitizeWithLimits(raw, maxCharacters, maxScalars)
}

// SanitizeDeviceName: local OS device labels retain their complete name, while removing the same controls and
// misleading formatting as other display text (no character limit, no scalar limit).
func SanitizeDeviceName(raw string) string {
	return sanitizeWithLimits(raw, math.MaxInt, math.MaxInt)
}

func sanitizeWithLimits(raw string, maxCharacters, maxScalarCount int) string {
	var out strings.Builder
	marks := 0
	lastWasSpace := true // swallows leading whitespace
	seen := 0
	for _, c := range raw {
		if seen >= maxScalarCount {
			break
		}
		seen++
		switch {
		case unicode.IsControl(c):
			if (c == '\t' || c == '\n' || c == '\r') && !lastWasSpace {
				out.WriteByte(' ')
				lastWasSpace = true
			}
		case isDroppedInvisible(c):
			continue
		case unicode.IsSpace(c):
			if !lastWasSpace {
				out.WriteByte(' ')
				lastWasSpace = true
			}
		case isCombiningMark(c):
			marks++
			if marks <= maxCombiningMarks {
				out.WriteRune(c)
			}
		default:
			marks = 0
			lastWasSpace = false
			out.WriteRune(c)
		}
	}
	text := strings.Trim(out.String(), " ")
	if utf8.RuneCountInString(text) > maxCharacters {
		// take(max_characters) chars
		cut, n := 0, 0
		for i := range text {
			if n == maxCharacters {
				cut = i
				break
			}
			n++
		}
		text = strings.Trim(text[:cut], " ") + "\u2026"
	}
	return text
}

// SanitizeDefault is Sanitize with the default limit of 64 characters.
func SanitizeDefault(raw string) string { return Sanitize(raw, MaxCharacters) }

// sanitizeKeepingStructure removes only the characters that must never reach the parser or the screen, before URI
// parsing.
func sanitizeKeepingStructure(raw string) string {
	var out strings.Builder
	n := 0
	for _, c := range raw {
		if n >= 1024 {
			break
		}
		n++
		if c == '\t' || c == '\n' || c == '\r' {
			c = ' '
		}
		if unicode.IsControl(c) || isDroppedInvisible(c) {
			continue
		}
		out.WriteRune(c)
	}
	return out.String()
}

// CallerNameFromURI is the caller name for a notification title: the display name or user part of the remote URI,
// sanitised.
func CallerNameFromURI(loc i18n.Localizer, uri string) string {
	pre := sanitizeKeepingStructure(uri)
	if strings.TrimSpace(pre) == "" {
		return UnknownCaller(loc)
	}
	s := SanitizeDefault(RemotePartyName(loc, pre))
	if s == "" {
		return UnknownCaller(loc)
	}
	return s
}

// nameAddress splits a name-address without mistaking an angle bracket inside a quoted display name for the URI.
func nameAddress(raw string) (name, address string, ok bool) {
	quoted, escaped := false, false
	for i, c := range raw {
		switch {
		case escaped:
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case !quoted && c == '<':
			rest := raw[i+1:]
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				return "", "", false
			}
			return raw[:i], rest[:end], true
		}
	}
	return "", "", false
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// RemotePartyAddress is the display-only address: no display-name wrapper, URI scheme, transport parameters or
// headers. Never use this shortened, sanitised text as a dial target; the domain model retains the original URI.
func RemotePartyAddress(uri string) string {
	clean := sanitizeKeepingStructure(uri)
	trimmed := strings.TrimSpace(clean)
	core := trimmed
	if _, address, ok := nameAddress(trimmed); ok {
		core = strings.TrimSpace(address)
	}
	// Preserve the old name formatter's tolerance for nested schemes from legacy stored values.
	for _, scheme := range [...]string{"sips:", "sip:", "tel:"} {
		if len(core) >= len(scheme) && asciiLower(core[:len(scheme)]) == scheme {
			core = core[len(scheme):]
		}
	}
	hostStart := 0
	if i := strings.IndexByte(core, '@'); i >= 0 {
		hostStart = i + 1
	}
	if end := strings.IndexAny(core[hostStart:], ";?"); end >= 0 {
		core = core[:hostStart+end]
	}
	if strings.ContainsAny(core, "<>\uFFFD") {
		return ""
	}
	return Sanitize(core, 120)
}

// RemotePartyName is how a remote URI is shown: a readable display name, else user@host without scheme/parameters.
// A replacement character means the original name has already been lost during UTF-8 decoding; prefer the address
// instead of guessing an accented character or presenting a corrupted name.
func RemotePartyName(loc i18n.Localizer, uri string) string {
	clean := sanitizeKeepingStructure(uri)
	trimmed := strings.TrimSpace(clean)
	if trimmed == "" {
		return loc.T(i18n.Unknown)
	}
	if name, _, ok := nameAddress(trimmed); ok {
		name = strings.Trim(strings.TrimSpace(name), `"`)
		if name != "" && !strings.ContainsRune(name, '\uFFFD') {
			return name
		}
	}
	core := RemotePartyAddress(trimmed)
	if core == "" {
		return loc.T(i18n.Unknown)
	}
	return core
}

// FormatDuration is mm:ss, or h:mm:ss from one hour. Whole seconds, rounded down; negative (or NaN, infinite) clamps
// to zero.
func FormatDuration(t float64) string {
	var total uint64
	if !math.IsNaN(t) && !math.IsInf(t, 0) && t > 0 {
		f := math.Floor(t)
		if f >= 18446744073709551616.0 {
			total = math.MaxUint64
		} else {
			total = uint64(f)
		}
	}
	h, m, s := total/3600, (total%3600)/60, total%60
	if h > 0 {
		return strconv.FormatUint(h, 10) + ":" + pad2(m) + ":" + pad2(s)
	}
	return pad2(m) + ":" + pad2(s)
}

func pad2(n uint64) string {
	if n < 10 {
		return "0" + strconv.FormatUint(n, 10)
	}
	return strconv.FormatUint(n, 10)
}

func itoa(n int32) string { return strconv.FormatInt(int64(n), 10) }

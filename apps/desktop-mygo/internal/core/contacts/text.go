package contacts

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// asciiLower is Rust's str::to_ascii_lowercase.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// asciiEqualFold is Rust's str::eq_ignore_ascii_case (strings.EqualFold folds Unicode, which is different).
func asciiEqualFold(a, b string) bool {
	return len(a) == len(b) && asciiLower(a) == asciiLower(b)
}

// sanitisePaste is presentation::dial::sanitise_paste: removes control characters (CR/LF/tab), trims, and strips
// visual separators from telephone-style numbers ("(555) 123-4567" -> "5551234567"). SIP URIs and anything else
// are kept as typed.
func sanitisePaste(s string) string {
	noControls := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	t := strings.TrimSpace(noControls)
	looksLikeNumber := t != ""
	anyNumeric := false
	if looksLikeNumber {
		for _, r := range t {
			switch {
			case '0' <= r && r <= '9' || r == '+' || r == '*' || r == '#' || r == '-' || r == '(' || r == ')' || r == '.' || r == ' ' || r == ' ':
			default:
				looksLikeNumber = false
			}
			if unicode.IsNumber(r) {
				anyNumeric = true
			}
		}
	}
	if !looksLikeNumber || !anyNumeric {
		return t
	}
	return strings.Map(func(r rune) rune {
		if '0' <= r && r <= '9' || r == '+' || r == '*' || r == '#' {
			return r
		}
		return -1
	}, t)
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

// isCaseIgnorable approximates the Unicode Case_Ignorable property: Mn, Me, Cf, Lm, Sk and the MidLetter /
// MidNumLet / Single_Quote word-break characters.
func isCaseIgnorable(r rune) bool {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) {
		return true
	}
	switch r {
	case '\'', '.', ':', 0xB7, 0x387, 0x55F, 0x5F4, 0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return false
}

// rustToLower is Rust's str::to_lowercase: per-character lowercase with the two special cases the standard
// library handles, U+0130 (to "i" + U+0307) and the final sigma rule (U+03A3 becomes U+03C2 at the end of a word).
func rustToLower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		switch r {
		case 0x130:
			b.WriteString("i̇")
		case 0x3A3:
			if isFinalSigma(s, i) {
				b.WriteRune(0x3C2)
			} else {
				b.WriteRune(0x3C3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// isFinalSigma: preceded by a cased letter (skipping case-ignorable ones) and not followed by one.
func isFinalSigma(s string, at int) bool {
	before := false
	for i := at; i > 0; {
		r, n := utf8.DecodeLastRuneInString(s[:i])
		i -= n
		if isCaseIgnorable(r) {
			continue
		}
		before = isCased(r)
		break
	}
	if !before {
		return false
	}
	for i := at + 2; i < len(s); { // U+03A3 is two bytes in UTF-8
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if isCaseIgnorable(r) {
			continue
		}
		return !isCased(r)
	}
	return true
}

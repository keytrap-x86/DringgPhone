package textutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// RustToUpper is Rust's str::to_uppercase: per-character full uppercase mapping (a character can expand to up to
// three: 'ß' gives "SS", 'ŉ' gives "ʼN", 'ΐ' gives three). Go's unicode.ToUpper is the simple mapping, so the
// expansions come from a table generated from Rust (upper_table.go). Text that is not valid UTF-8 keeps its invalid
// bytes.
func RustToUpper(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteByte(s[i])
		} else {
			b.WriteString(rustUpperRune(r))
		}
		i += n
	}
	return b.String()
}

// RustToUpperFirst uppercases the first character like Rust `first.to_uppercase()` and keeps the rest unchanged.
func RustToUpperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || (r == utf8.RuneError && n == 1) {
		return s
	}
	return rustUpperRune(r) + s[n:]
}

func rustUpperRune(r rune) string {
	if e, ok := rustUpperExpansions[r]; ok {
		return e
	}
	return string(unicode.ToUpper(r))
}

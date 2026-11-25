package contacts

import "dringgphone/desktop/internal/core/textutil"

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

// sanitisePaste is presentation::dial::sanitise_paste (shared implementation of package textutil).
func sanitisePaste(s string) string { return textutil.SanitisePaste(s) }

// rustToLower is Rust's str::to_lowercase (shared implementation of package textutil).
func rustToLower(s string) string { return textutil.RustToLower(s) }

package textutil

import "strings"

// RustLines is Rust `str::lines`: split at LF, a final empty piece is dropped, and a CR directly before a LF is
// stripped. A CR that is not followed by LF (also at the very end of the text) stays. "" gives no lines.
func RustLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	terminatedLast := parts[len(parts)-1] == ""
	if terminatedLast {
		parts = parts[:len(parts)-1]
	}
	for i := range parts {
		if i < len(parts)-1 || terminatedLast {
			parts[i] = strings.TrimSuffix(parts[i], "\r")
		}
	}
	return parts
}

// RustFirstLine is Rust `text.lines().next().unwrap_or("")`.
func RustFirstLine(text string) string {
	if lines := RustLines(text); len(lines) > 0 {
		return lines[0]
	}
	return ""
}

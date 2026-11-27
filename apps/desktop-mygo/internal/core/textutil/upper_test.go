package textutil

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func hexString(t *testing.T, fields []string) string {
	t.Helper()
	var b strings.Builder
	for _, f := range fields {
		v, err := strconv.ParseUint(f, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		b.WriteRune(rune(v))
	}
	return b.String()
}

// RustToUpper equals Rust's str::to_uppercase for every code point, using testdata/rust_to_uppercase.txt (generated
// by `c.to_uppercase()` over all chars with rustc 1.100.0: "<hex> <count> <hex...>" for every char that changes).
func TestRustToUpperMatchesRustForEveryCodePoint(t *testing.T) {
	f, err := os.Open("testdata/rust_to_uppercase.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	changed := map[rune]bool{}
	multi, excluded := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.Fields(sc.Text())
		c64, _ := strconv.ParseUint(p[0], 16, 32)
		c := rune(c64)
		changed[c] = true
		want := hexString(t, p[2:])
		got := RustToUpper(string(c))
		if p[1] != "1" {
			multi++
		}
		if p[1] == "1" && unicode.ToUpper(c) != []rune(want)[0] {
			// Newer Unicode version in the Rust toolchain: Go keeps its own (documented, deliberate).
			excluded++
			if got != string(unicode.ToUpper(c)) {
				t.Errorf("U+%04X: %q", c, got)
			}
			continue
		}
		if got != want {
			t.Errorf("RustToUpper(U+%04X) = %q, want %q", c, got, want)
		}
		if first := RustToUpperFirst(string(c) + "abc"); first != want+"abc" {
			t.Errorf("RustToUpperFirst(U+%04X) = %q", c, first)
		}
	}
	if multi != 103 || len(rustUpperExpansions) != 103 {
		t.Errorf("multi-char expansions: file %d, table %d, want 103", multi, len(rustUpperExpansions))
	}
	if excluded != 20 {
		t.Errorf("code points that follow the Go Unicode version: %d, want 20", excluded)
	}
	for c := rune(0); c <= unicode.MaxRune; c++ {
		if !changed[c] && utf8.ValidRune(c) && RustToUpper(string(c)) != string(c) {
			t.Errorf("U+%04X changes but Rust leaves it", c)
		}
	}
}

func TestRustToUpperExamples(t *testing.T) {
	for in, want := range map[string]string{
		"":           "",
		"straße":     "STRASSE",
		"ŉx":         "ʼNX",
		"\u01f0":     "J\u030c",
		"\u0390":     "\u0399\u0308\u0301",
		"ᾳ":          "ΑΙ",
		"ﬁne":        "FINE",
		"և":          "ԵՒ",
		"ﬓ":          "ՄՆ",
		"abc é ÿ ǆ":  "ABC É Ÿ Ǆ",
		"a\xffb":     "A\xffB",
		"İ":          "İ",
		"ǅ":          "Ǆ",
		"\U0001E922": "\U0001E900",
	} {
		if got := RustToUpper(in); got != want {
			t.Errorf("RustToUpper(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"": "", "ŉote": "ʼNote", "ßa": "SSa", "\u01f0-x": "J\u030c-x", "ﬃx": "FFIx", "ready": "Ready", "\xffa": "\xffa",
		"ᾳb": "ΑΙb", "éa": "Éa", "1a": "1a",
	} {
		if got := RustToUpperFirst(in); got != want {
			t.Errorf("RustToUpperFirst(%q) = %q, want %q", in, got, want)
		}
	}
}

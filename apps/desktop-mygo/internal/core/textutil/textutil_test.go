package textutil

import "testing"

func TestRustToLower(t *testing.T) {
	for in, want := range map[string]string{
		"ABC":     "abc",
		"İ":       "i̇",
		"ΟΔΟΣ":    "οδος", // final sigma
		"ΣΑΣ ΣΑΣ": "σας σας",
		"Σ":       "σ",
		"":        "",
		"Straße":  "straße",
	} {
		if got := RustToLower(in); got != want {
			t.Errorf("RustToLower(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitisePaste(t *testing.T) {
	for in, want := range map[string]string{
		" (555) 123-4567\n":           "5551234567",
		"+49 30 1234.5678":            "+493012345678",
		"sip:alice@example.com\r\n":   "sip:alice@example.com",
		"sip:a@x\r\nInjected: header": "sip:a@xInjected: header",
		"---":                         "---",
		"   ":                         "",
		"+1 (555) 123":                "+1555123",
	} {
		if got := SanitisePaste(in); got != want {
			t.Errorf("SanitisePaste(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRustLines(t *testing.T) {
	for in, want := range map[string][]string{
		"":          nil,
		"a":         {"a"},
		"a\n":       {"a"},
		"a\r\n":     {"a"},
		"a\r":       {"a\r"},
		"a\r\nb\r":  {"a", "b\r"},
		"\n":        {""},
		"\nabc":     {"", "abc"},
		"a\n\n":     {"a", ""},
		"a\r\r\nb":  {"a\r", "b"},
		"a\rb\nc\n": {"a\rb", "c"},
	} {
		got := RustLines(in)
		if len(got) != len(want) {
			t.Errorf("RustLines(%q) = %q, want %q", in, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("RustLines(%q) = %q, want %q", in, got, want)
			}
		}
	}
	for in, want := range map[string]string{"": "", "x\r": "x\r", "x\r\ny": "x", "\nx": "", "x\ny": "x"} {
		if got := RustFirstLine(in); got != want {
			t.Errorf("RustFirstLine(%q) = %q, want %q", in, got, want)
		}
	}
}

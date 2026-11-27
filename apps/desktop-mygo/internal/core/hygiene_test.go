package core_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// invisible are the characters that must never appear raw in a Go source file of the core: they are invisible or
// reorder the text in an editor or a diff (Trojan Source), so source and tests spell them as \u escapes.
func invisible(r rune) bool {
	switch {
	case r == 0x00AD, r == 0x061C, r == 0x180E, r == 0xFEFF: // soft hyphen, Arabic letter mark, Mongolian vowel separator, BOM
		return true
	case r >= 0x200B && r <= 0x200F: // zero-width space/joiners, LRM, RLM
		return true
	case r >= 0x2028 && r <= 0x202E: // line and paragraph separator, bidi embeddings and overrides
		return true
	case r >= 0x2060 && r <= 0x206F: // word joiner, invisible operators, bidi isolates, deprecated formatting
		return true
	}
	return false
}

// new: no .go file under internal/core contains a raw bidi, zero-width or line-separator character.
func TestNoRawInvisibleCharactersInSources(t *testing.T) {
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		files++
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		line := 1
		for i := 0; i < len(raw); {
			r, n := utf8.DecodeRune(raw[i:])
			if r == '\n' {
				line++
			}
			if invisible(r) {
				t.Errorf("%s:%d: raw U+%04X: write it as an escape", path, line, r)
			}
			i += n
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 50 {
		t.Fatalf("only %d Go files scanned: the walk is broken", files)
	}
}

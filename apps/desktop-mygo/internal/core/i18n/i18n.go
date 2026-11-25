// Package i18n ports dringg-app-core's i18n module: every user-facing string is a [Msg] looked up in a language
// table (English, French). Messages are whole sentences with named placeholders ({name}); plural messages have a
// one and an other form chosen by the language's rule (English: 1 is singular; French: 0 and 1 are singular).
//
// Differences with the Rust module, forced by "no global mutable state": the process-wide language
// (set_language / language) and the per-thread override (with_language) do not exist. A [Localizer] carries the
// language instead; the free functions TrIn / TnIn take it explicitly. The tables are read-only package data.
package i18n

import (
	"fmt"
	"sort"
	"strings"
)

// Entry is one entry of a language table.
type Entry struct {
	// IsPlural selects One/Other instead of Text.
	IsPlural bool
	Text     string
	// One is the singular and general form, chosen with the language's plural rule; the count is {n}.
	One   string
	Other string
}

func text(s string) Entry            { return Entry{Text: s} }
func plural(one, other string) Entry { return Entry{IsPlural: true, One: one, Other: other} }

// PluralCategory is the plural category of a count (the CLDR categories English and French need).
type PluralCategory int

const (
	PluralOne PluralCategory = iota
	PluralOther
)

// Language: its BCP 47 primary subtag, its own name, its table and its plural rule.
type Language struct {
	Code string
	// NativeName is written in the language itself (for a language picker).
	NativeName string
	table      *[MsgCount]Entry
	plural     func(n uint64) PluralCategory
}

// Lookup returns the table entry of a message.
func (l *Language) Lookup(m Msg) Entry { return l.table[m] }

// PluralOf applies the language's plural rule.
func (l *Language) PluralOf(n uint64) PluralCategory { return l.plural(n) }

// English: only 1 is singular.
func englishPlural(n uint64) PluralCategory {
	if n == 1 {
		return PluralOne
	}
	return PluralOther
}

// French: 0 and 1 are singular.
func frenchPlural(n uint64) PluralCategory {
	if n <= 1 {
		return PluralOne
	}
	return PluralOther
}

var (
	languageEN = Language{Code: "en", NativeName: "English", table: &enTable, plural: englishPlural}
	languageFR = Language{Code: "fr", NativeName: "Français", table: &frTable, plural: frenchPlural}
)

// Languages lists the supported languages. English is first and is the fallback.
func Languages() []*Language { return []*Language{&languageEN, &languageFR} }

// English is the fallback language.
func English() *Language { return &languageEN }

// String is the message's identifier (the Rust variant name), for diagnostics.
func (m Msg) String() string {
	if m < 0 || int(m) >= MsgCount {
		return fmt.Sprintf("Msg(%d)", int(m))
	}
	return msgNames[m]
}

// AllMessages lists every message, for completeness tests.
func AllMessages() []Msg {
	all := make([]Msg, MsgCount)
	for i := range all {
		all[i] = Msg(i)
	}
	return all
}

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

// LanguageFor finds the language for a code ("fr", "fr-CA", "fr_FR.UTF-8", case-insensitive), by primary subtag only.
func LanguageFor(tag string) *Language {
	tag = strings.TrimSpace(tag)
	if i := strings.IndexAny(tag, "-_.@"); i >= 0 {
		tag = tag[:i]
	}
	primary := asciiLower(tag)
	for _, l := range Languages() {
		if l.Code == primary {
			return l
		}
	}
	return nil
}

// Negotiate returns the first supported language of an ordered preference list
// (["de-CH", "fr-CA", "en"] gives French), else English.
func Negotiate(preferred []string) *Language {
	for _, t := range preferred {
		if l := LanguageFor(t); l != nil {
			return l
		}
	}
	return English()
}

// ChooseLanguage is the startup choice: an explicit override (DRINGG_LANG / --lang) when it names a supported
// language, otherwise the OS preference list. Pure: the caller reads the environment and the OS. An empty
// overrideTag means "no override" (the Rust Option<&str> None); Some("") and None give the same result anyway.
func ChooseLanguage(overrideTag string, osPreferred []string) *Language {
	if l := LanguageFor(overrideTag); l != nil {
		return l
	}
	return Negotiate(osPreferred)
}

// Arg is one named argument of a message. Value is formatted like a Rust Display value (fmt.Sprint).
type Arg struct {
	Key   string
	Value any
}

// A builds an Arg.
func A(key string, value any) Arg { return Arg{Key: key, Value: value} }

// substitute replaces {name} placeholders. A placeholder without an argument is kept as written; an unclosed
// "{" is kept with the rest of the template.
func substitute(template string, args []Arg) string {
	var out strings.Builder
	out.Grow(len(template) + 16)
	rest := template
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}
		out.WriteString(rest[:open])
		after := rest[open+1:]
		closeIdx := strings.IndexByte(after, '}')
		if closeIdx < 0 {
			out.WriteString(rest[open:])
			rest = ""
			break
		}
		name := after[:closeIdx]
		found := false
		for _, a := range args {
			if a.Key == name {
				out.WriteString(fmt.Sprint(a.Value))
				found = true
				break
			}
		}
		if !found {
			out.WriteByte('{')
			out.WriteString(name)
			out.WriteByte('}')
		}
		rest = after[closeIdx+1:]
	}
	out.WriteString(rest)
	return out.String()
}

// TrIn formats a message in an explicit language (Rust tr_in). A plural entry uses its singular form without {n}.
func TrIn(lang *Language, msg Msg, args ...Arg) string {
	e := lang.Lookup(msg)
	if e.IsPlural {
		return substitute(e.One, args)
	}
	return substitute(e.Text, args)
}

// TnIn formats a plural message for the count n, also available as {n} (Rust tn). A non-plural entry is
// substituted with args only.
func TnIn(lang *Language, msg Msg, n uint64, args ...Arg) string {
	e := lang.Lookup(msg)
	if !e.IsPlural {
		return substitute(e.Text, args)
	}
	form := e.Other
	if lang.PluralOf(n) == PluralOne {
		form = e.One
	}
	all := make([]Arg, 0, len(args)+1)
	all = append(all, Arg{Key: "n", Value: n})
	all = append(all, args...)
	return substitute(form, all)
}

// Localizer binds a language: the Go replacement of the Rust active-language functions t / tr / tn.
// The zero value uses English.
type Localizer struct{ lang *Language }

// NewLocalizer binds lang (nil means English).
func NewLocalizer(lang *Language) Localizer { return Localizer{lang: lang} }

// Language is the bound language (English for the zero value).
func (l Localizer) Language() *Language {
	if l.lang == nil {
		return English()
	}
	return l.lang
}

// T is a message without placeholders (or with them left as written).
func (l Localizer) T(msg Msg) string { return TrIn(l.Language(), msg) }

// Tr is a message with named arguments.
func (l Localizer) Tr(msg Msg, args ...Arg) string { return TrIn(l.Language(), msg, args...) }

// Tn is a plural message for the count n (also {n}).
func (l Localizer) Tn(msg Msg, n uint64, args ...Arg) string {
	return TnIn(l.Language(), msg, n, args...)
}

// Placeholders returns the sorted, de-duplicated {name} placeholders of a template (completeness tests).
func Placeholders(template string) []string {
	v := []string{}
	rest := template
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			break
		}
		after := rest[open+1:]
		closeIdx := strings.IndexByte(after, '}')
		if closeIdx < 0 {
			break
		}
		name := after[:closeIdx]
		dup := false
		for _, p := range v {
			if p == name {
				dup = true
				break
			}
		}
		if !dup {
			v = append(v, name)
		}
		rest = after[closeIdx+1:]
	}
	sort.Strings(v)
	return v
}

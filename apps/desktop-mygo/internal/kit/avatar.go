package kit

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// AvatarProps describes one Avatar (docs/ui-spec.md 8.2).
type AvatarProps struct {
	// Name is the display name the initials come from. Names that give no
	// initial (empty, a phone number, a SIP address) show the fallback glyph.
	Name string
	// Size is the diameter in DIPs: tokens.AvatarSmall (24), AvatarMedium
	// (32, the default), AvatarLarge (48) or AvatarHuge (72).
	Size float32
	// AccessLabel names the avatar for screen readers. Empty makes it
	// decorative (the name is usually written next to it).
	AccessLabel string
	Key         any
}

// Avatar is a round badge with the initials of a name, or a person glyph when
// the name has none. It is not interactive.
func Avatar(c *ui.Context, p AvatarProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	size := p.Size
	if size <= 0 {
		size = tokens.AvatarMedium
	}
	initials := Initials(p.Name)
	e := ui.Box(cc).Size(size, size).Shrink(0).Center().Radius(size/2).Clip().
		Background(env.P.SurfaceMuted).Border(tokens.BorderWidth, env.P.Border).TextColor(env.P.TextSecondary)
	if p.AccessLabel != "" {
		e = e.Role(ui.RoleImage).Label(p.AccessLabel)
	} else {
		e = e.AccessHidden(true)
	}
	return e.Children(func() {
		if initials == "" {
			ui.Icon(c, IconUserRound).FontSize(size * 0.5).Shrink(0)
			return
		}
		Text(c, initials, tokens.AvatarInitials(size)).SingleLine().Shrink(0)
	})
}

// Initials returns the initials of a display name: the first letter of its
// first word and of its last word, upper-cased ("Alice Martin" is "AM"), or
// the first letter of the only word ("Alice" is "A"). A letter is a whole
// user-perceived character: a base letter with its combining marks (a
// decomposed "E" + acute stays together), joiners and variation selectors,
// and a decomposed Hangul syllable. Words are split on white space; leading
// punctuation of a word is skipped ("(Office)" gives "O"); a word without a
// letter ("+33", "602", an emoji) gives nothing, so a number or an address
// yields "" and the avatar shows its fallback glyph. Scripts without case
// (CJK, Arabic, Hebrew) are kept as they are.
func Initials(name string) string {
	var first, last string
	for _, w := range strings.Fields(name) {
		g := firstLetter(w)
		if g == "" {
			continue
		}
		if first == "" {
			first = g
		}
		last = g
	}
	switch {
	case first == "":
		return ""
	case first == last, first != "" && last == "":
		return upperLetter(first)
	}
	return upperLetter(first) + upperLetter(last)
}

// firstLetter returns the first letter cluster of w, skipping leading
// non-letters, or "" when w has no letter.
func firstLetter(w string) string {
	for i, r := range w {
		if !unicode.IsLetter(r) {
			continue
		}
		return w[i : i+clusterLen(w[i:])]
	}
	return ""
}

// clusterLen is the byte length of the cluster that starts at the beginning
// of s, which starts with a letter: the letter, then combining marks, zero
// width joiners and non-joiners (and the letter they join), variation
// selectors and, for a Hangul syllable written as conjoining jamo, its
// vowel and final consonant.
func clusterLen(s string) int {
	r, n := utf8.DecodeRuneInString(s)
	total := n
	hangulL := r >= 0x1100 && r <= 0x115F
	for total < len(s) {
		r, n = utf8.DecodeRuneInString(s[total:])
		switch {
		case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc):
			total += n
			if isVirama(r) && total < len(s) {
				// A virama binds the next consonant: a conjunct is one cluster.
				if next, m := utf8.DecodeRuneInString(s[total:]); unicode.IsLetter(next) {
					total += m
				}
			}
		case r == 0x200C || r == 0x200D:
			// A joiner binds the next letter to the cluster (Indic conjuncts, Arabic shaping).
			total += n
			if total < len(s) {
				if next, m := utf8.DecodeRuneInString(s[total:]); unicode.IsLetter(next) {
					total += m
				}
			}
		case hangulL && r >= 0x1160 && r <= 0x11FF:
			total += n
		default:
			return total
		}
	}
	return total
}

// upperLetter upper-cases the base letter of a cluster and keeps its marks.
func upperLetter(g string) string {
	r, n := utf8.DecodeRuneInString(g)
	return string(unicode.ToUpper(r)) + g[n:]
}

// isVirama reports the viramas (conjunct-forming signs) of the main Indic scripts.
func isVirama(r rune) bool {
	switch r {
	case 0x094D, 0x09CD, 0x0A4D, 0x0ACD, 0x0B4D, 0x0BCD, 0x0C4D, 0x0CCD, 0x0D4D, 0x0DCA, 0x1039:
		return true
	}
	return false
}

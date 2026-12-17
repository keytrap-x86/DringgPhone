package kit

import (
	"hash/fnv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// AvatarTone is the tint of an avatar's disc.
type AvatarTone uint8

const (
	// ToneNeutral is the muted disc (the zero value: what every avatar looked
	// like before tones, so existing screens do not change).
	ToneNeutral AvatarTone = iota
	// Tone1 to Tone6 are the six tints of the avatar-tone-1..6 tokens.
	Tone1
	Tone2
	Tone3
	Tone4
	Tone5
	Tone6
	// ToneAuto picks one of the six from a stable hash of the name (the same
	// name has the same tint on every run, in every window and every theme); a
	// name that gives no initial, a number or an address, stays neutral.
	ToneAuto
)

// ToneOf returns the tone ToneAuto resolves to for a name: Tone1 to Tone6 from
// the (mixed) FNV-1a hash of the trimmed, lower-cased name, ToneNeutral when the name
// has no initials. Stable across runs and platforms.
func ToneOf(name string) AvatarTone { return lookupName(name).tone }

// computeTone is ToneOf without the cache.
func computeTone(name string) AvatarTone {
	if computeInitials(name) == "" {
		return ToneNeutral
	}
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	// FNV-1a keeps its low bits poorly mixed (short names collide mod 6): fold the high bits in.
	x := h.Sum32()
	x ^= x >> 16
	x *= 0x45d9f3b
	x ^= x >> 16
	return Tone1 + AvatarTone(x%tokens.AvatarToneCount)
}

// AvatarProps describes one Avatar (docs/ui-spec.md 8.2).
type AvatarProps struct {
	// Name is the display name the initials come from. Names that give no
	// initial (empty, a phone number, a SIP address) show the fallback glyph.
	Name string
	// Initials are the initials when the caller has them already (a list row
	// computes them once per contact); empty derives them from Name, through a
	// small cache.
	Initials string
	// Size is the diameter in DIPs: tokens.AvatarSmall (24), AvatarMedium
	// (32, the default), AvatarLarge (48) or AvatarHuge (72).
	Size float32
	// Tone tints the disc (see AvatarTone); the zero value is the neutral disc.
	Tone AvatarTone
	// Presence, when not StatusNone, draws the presence glyph on the avatar's
	// bottom right corner, ringed by PresenceRing (the color of what the avatar
	// sits on; the surface by default). The returned element is then a box of
	// the avatar's size that holds the disc and the glyph.
	Presence     PresenceStatus
	PresenceRing ui.Color
	// AccessLabel names the avatar for screen readers. Empty makes it
	// decorative (the name is usually written next to it). Put the presence in
	// it when there is one.
	AccessLabel string
	Key         any
}

// Avatar is a round badge with the initials of a name, or a person glyph when
// the name has none. It is not interactive. Initials are 11 DIPs at least (an
// avatar of 24 would draw 9.6), on a neutral or tinted disc.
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
	initials := p.Initials
	info := nameInfo{}
	if initials == "" || p.Tone == ToneAuto {
		info = lookupName(p.Name)
	}
	if initials == "" {
		initials = info.initials
	}
	fill := env.P.SurfaceMuted
	ink := env.P.TextSecondary
	tone := p.Tone
	if tone == ToneAuto {
		tone = info.tone
	}
	if tone >= Tone1 && tone <= Tone6 {
		fill, ink = tokens.AvatarToneFill(env.P, int(tone-Tone1)+1), env.P.Text
	}
	var wrap ui.Element
	hasPresence := p.Presence != StatusNone
	if hasPresence {
		wrap = ui.Box(cc).Size(size, size).Shrink(0)
		cc = c.Key("disc")
	}
	disc := func() ui.Element {
		e := ui.Box(cc).Size(size, size).Shrink(0).Center().Radius(size/2).Clip().
			Background(fill).Border(tokens.BorderWidth, env.P.Border).TextColor(ink)
		if p.AccessLabel != "" && !hasPresence {
			e = e.Role(ui.RoleImage).Label(p.AccessLabel)
		} else {
			e = e.AccessHidden(true)
		}
		return e.Children(func() {
			if initials == "" {
				ui.Icon(c, IconUserRound).FontSize(size * tokens.AvatarGlyphRatio).Shrink(0)
				return
			}
			// Initials live inside a fixed-diameter disc; keep them fitted to the
			// circle rather than scaling with OS TextScale and truncating to "A...".
			Style(ui.Text(c, initials), tokens.AvatarInitials(size)).SingleLine().Shrink(0)
		})
	}
	if !hasPresence {
		return disc()
	}
	if p.AccessLabel != "" {
		wrap = wrap.Role(ui.RoleImage).Label(p.AccessLabel)
	} else {
		wrap = wrap.AccessHidden(true)
	}
	ring := p.PresenceRing
	if ring == (ui.Color{}) {
		ring = env.P.Surface
	}
	return wrap.Children(func() {
		disc()
		g := tokens.PresenceGlyph + 2*tokens.PresenceHaloOffset
		ui.Box(c.Key("pos")).Absolute().Right(-tokens.PresenceHaloOffset).Bottom(-tokens.PresenceHaloOffset).Size(g, g).Radius(g / 2).
			Background(ring).Center().IgnoreInput(true).AccessHidden(true).Children(func() {
			PresenceGlyph(c, env, p.Presence, tokens.PresenceGlyph, ring)
		})
	})
}

// nameInfo is what an avatar derives from a name: its initials and its tone.
type nameInfo struct {
	initials string
	tone     AvatarTone
}

// initialsCache keeps the derived info of the last names drawn: Initials splits,
// scans and upper-cases and ToneOf hashes, and an avatar asks for both in every
// frame. It is bounded: when full it starts again, which costs one recomputation
// per visible name. It holds display names in memory only, never on disk or in a log.
var initialsCache = struct {
	sync.Mutex
	m map[string]nameInfo
}{m: map[string]nameInfo{}}

const initialsCacheMax = 512

// lookupName returns the initials and the tone of a name through the cache.
func lookupName(name string) nameInfo {
	initialsCache.Lock()
	if v, ok := initialsCache.m[name]; ok {
		initialsCache.Unlock()
		return v
	}
	initialsCache.Unlock()
	v := nameInfo{initials: computeInitials(name), tone: computeTone(name)}
	initialsCache.Lock()
	if len(initialsCache.m) >= initialsCacheMax {
		clear(initialsCache.m)
	}
	initialsCache.m[name] = v
	initialsCache.Unlock()
	return v
}

// Initials returns the initials of a display name through the cache; see
// computeInitials for the rule.
func Initials(name string) string { return lookupName(name).initials }

// computeInitials returns the initials of a display name: the first letter of its
// first word and of its last word, upper-cased ("Alice Martin" is "AM"), or
// the first letter of the only word ("Alice" is "A"). A letter is a whole
// user-perceived character: a base letter with its combining marks (a
// decomposed "E" + acute stays together), joiners and variation selectors,
// and a decomposed Hangul syllable. Words are split on white space; leading
// punctuation of a word is skipped ("(Office)" gives "O"); a word without a
// letter ("+33", "602", an emoji) gives nothing, so a number or an address
// yields "" and the avatar shows its fallback glyph. Scripts without case
// (CJK, Arabic, Hebrew) are kept as they are.
func computeInitials(name string) string {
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

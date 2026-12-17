package kit

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Shortcut is one line of the shortcut sheet.
type Shortcut struct {
	// Keys are the key caps in order ("Cmd", "Shift", "M"), already in the
	// glyphs or names of the running OS: the caller maps the modifiers (the
	// kit has no OS knowledge here).
	Keys []string
	// Label is what the shortcut does, already translated.
	Label string
	// New marks a shortcut that the GPUI app did not have (docs/ui-spec.md 7.1).
	New bool
}

// ShortcutGroup is a titled group of shortcuts ("Calls", "Navigation").
type ShortcutGroup struct {
	Title string
	Items []Shortcut
}

// ShortcutSheetProps describes the body of the shortcut dialog (docs/ui-spec.md
// 7.1, 8.2). Put it in a Dialog's Body.
type ShortcutSheetProps struct {
	Groups []ShortcutGroup
	// NewLabel is the small tag of a new shortcut ("New"); required when any
	// item is New.
	NewLabel string
	// AccessLabel names the list as a region that takes the keyboard focus (Tab), so that the arrows, Page Up, Page Down, Home and
	// End scroll the dialog body it is in: without it a long sheet could be read to its end by the pointer only.
	AccessLabel string
	Key         any
}

// KeyCapLook is the colours of a key cap: the muted surface with a border and
// secondary text (6.9:1 on it in light, 10.5:1 in dark).
func KeyCapLook(env theme.Env) (bg, fg, border ui.Color) {
	return env.P.SurfaceMuted, env.P.TextSecondary, env.P.Border
}

// KeyCaps draws the caps of a shortcut in a row: Geist Mono, 24 high, rounded,
// a thicker bottom edge. The row is a single accessible text ("Cmd+Shift+M");
// the caps themselves are hidden from assistive technology.
func KeyCaps(c *ui.Context, keys []string, key any) ui.Element {
	env := theme.Of(c)
	bg, fg, border := KeyCapLook(env)
	row := ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(tokens.KeyCapGap).Shrink(0).Role(ui.RoleText).Label(strings.Join(keys, "+"))
	padY := float32(0)
	if textScale(c) > 1 {
		padY = tokens.CallGapTight
	}
	return row.Children(func() {
		for i, k := range keys {
			ui.Row(c.Key(i)).MinHeight(tokens.KeyCapHeight).MinWidth(tokens.KeyCapMinWidth).Padding(padY, tokens.KeyCapPadX).Center().Shrink(0).
				Radius(tokens.KeyCapRadius).Background(bg).BorderWidth(tokens.BorderWidth, tokens.BorderWidth, tokens.KeyCapEdgeWidth, tokens.BorderWidth).BorderColor(border).
				TextColor(fg).AccessHidden(true).Children(func() { Text(c, k, tokens.KeyCap).SingleLine().Shrink(0) })
		}
	})
}

// ShortcutSheet draws the groups of shortcuts: a heading per group, then a
// row per shortcut with its label and its key caps at the end. The caps keep
// the end of the row at every width; a long label wraps onto a second line, so
// nothing is cut at 320.
func ShortcutSheet(c *ui.Context, p ShortcutSheetProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	groupGap, rowH := tokens.ShortcutGroupGap, tokens.ShortcutRowH
	if env.Compact {
		groupGap, rowH = tokens.CompactShortcutGroupGap, tokens.CompactShortcutRowH
	}
	list := ui.Column(cc).AlignSelf(ui.Stretch).Gap(groupGap)
	if p.AccessLabel != "" {
		list = list.Role(ui.RoleGroup).Label(p.AccessLabel).Focusable().Radius(tokens.Radius)
	}
	return list.Children(func() {
		for gi, g := range p.Groups {
			ui.Column(c.Key(gi)).AlignSelf(ui.Stretch).Role(ui.RoleGroup).Label(g.Title).Children(func() {
				Text(c, g.Title, tokens.MenuHeading).TextColor(env.P.TextMuted).Role(ui.RoleHeading).Level(3).Margin(0, 0, tokens.CallGapSmall, 0)
				for i, it := range g.Items {
					row := ui.Row(c.Key(i)).AlignSelf(ui.Stretch).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(tokens.CallGapNormal).MinHeight(rowH).Padding(tokens.CallGapTight, 0)
					if i > 0 {
						row = Rule(row, env, RuleTop, false)
					}
					row.Children(func() {
						ui.Row(c.Key("l")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).Shrink(1).MinWidth(0).Children(func() {
							Text(c, it.Label, tokens.MenuItemText).Shrink(1).MinWidth(0)
							if it.New && p.NewLabel != "" {
								Text(c, p.NewLabel, tokens.NavBadgeText).SingleLine().Shrink(0).TextColor(env.P.Accent).
									Padding(tokens.ShortcutTagPadY, tokens.ShortcutTagPadX).Radius(tokens.Radius).Border(tokens.BorderWidth, env.P.Accent)
							}
						})
						KeyCaps(c, it.Keys, "k")
					})
				}
			})
		}
	})
}

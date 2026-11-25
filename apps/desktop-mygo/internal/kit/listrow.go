package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// Presence is the online state shown under a library row's name.
type Presence uint8

const (
	PresenceNone    Presence = iota // nothing shown
	PresenceOnline                  // "En ligne": success
	PresenceOffline                 // "Hors ligne": muted
	PresenceBlocked                 // "Bloqué": danger
)

// PresenceColor is the color of the dot and text of a presence.
func PresenceColor(env theme.Env, p Presence) ui.Color {
	switch p {
	case PresenceOnline:
		return env.P.Success
	case PresenceBlocked:
		return env.P.Danger
	}
	return env.P.TextMuted
}

// ListRowProps describes a library-style row (ui-spec 5.3.1): leading icon,
// name, mono metadata, optional presence, actions on the right.
type ListRowProps struct {
	// Icon is the 20 DIP muted icon.
	Icon *ui.SVG
	Name string
	// Meta is the mono 11 muted line (ID or address).
	Meta string
	// Meta2 is a second mono 11 muted line under Meta (the recent connections:
	// date and state, then the ID or address).
	Meta2 string
	// Presence and PresenceLabel show the dot and the label under Meta.
	Presence      Presence
	PresenceLabel string
	// Actions builds the buttons, in a row with a 4 DIP gap that never shrinks.
	Actions func()
	// Width is the width of the list container, to switch to the narrow layout
	// at 460 and under (the Svelte container query). Zero uses the window width.
	Width float32
	// Divider draws the 1 DIP rule above the row (the library row does; the
	// first row of a list leaves it off).
	Divider bool
	// PaddingY overrides the 16 DIP vertical padding; Gap the 10 DIP gap.
	PaddingY, Gap float32
	Key           any
}

// ListRowNarrow reports whether a container of width w uses the narrow layout:
// actions drop below the name, full width and right-aligned.
func ListRowNarrow(w float32) bool { return w <= tokens.ListRowNarrowWidth }

// ListRow draws one row of a list of computers. The name wraps anywhere (long
// IDs break); in the narrow layout the actions take their own line. The row is
// a group named by Name for assistive technology.
func ListRow(c *ui.Context, p ListRowProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	w := p.Width
	if w == 0 {
		w, _ = c.Size()
	}
	narrow := ListRowNarrow(w)
	padY, gap := tokens.ListRowPaddingY, tokens.ListRowGap
	if p.PaddingY > 0 {
		padY = p.PaddingY
	}
	if p.Gap > 0 {
		gap = p.Gap
	}
	e := ui.Row(cc).AlignItems(ui.Center).Gap(gap).Padding(padY, 0).TextColor(env.P.TextSecondary).
		Role(ui.RoleGroup).Label(p.Name)
	if narrow {
		e = e.Wrap()
	}
	if p.Divider {
		e = Rule(e, env, RuleTop, false)
	}
	return e.Children(func() {
		if p.Icon != nil {
			ui.Icon(c, p.Icon).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(env.P.TextMuted)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(tokens.ListRowTextGap).Children(func() {
			Text(c, p.Name, tokens.LibraryRow).TextColor(env.P.Text)
			if p.Meta != "" {
				Text(c, p.Meta, tokens.LibraryMeta).TextColor(env.P.TextMuted)
			}
			if p.Meta2 != "" {
				Text(c, p.Meta2, tokens.LibraryMeta).TextColor(env.P.TextMuted)
			}
			if p.Presence != PresenceNone {
				presenceLine(c, env, p)
			}
		})
		if p.Actions != nil {
			a := ui.Row(c).AlignItems(ui.Center).Gap(tokens.ListRowActionsGap)
			if narrow {
				a = a.WidthPercent(100).Justify(ui.End)
			} else {
				a = a.Shrink(0)
			}
			a.Children(p.Actions)
		}
	})
}

func presenceLine(c *ui.Context, env theme.Env, p ListRowProps) {
	col := PresenceColor(env, p.Presence)
	ui.Row(c).AlignItems(ui.Center).Gap(tokens.ListRowPresenceDot).Margin(tokens.ListRowPresenceTop, 0, 0, 0).Children(func() {
		ui.Box(c).Size(tokens.ListRowPresenceDot, tokens.ListRowPresenceDot).Radius(tokens.ListRowPresenceDot).
			Background(col).Shrink(0)
		Text(c, p.PresenceLabel, tokens.ListRowPresenceText).TextColor(col)
	})
}

// SessionRowProps describes an entry of the host session list (HostSessions).
type SessionRowProps struct {
	Name   string
	Status string
	// ID is shown in monospace beside the copy button.
	ID        string
	CopyLabel string
	OnCopy    func()
	// First leaves out the dashed rule and the padding above the entry.
	First bool
	Key   any
}

// SessionRow draws one host session: a heading (name 12/500 and a muted 11.2
// status that wrap onto two lines when narrow), then the ID with a ghost copy
// button. Entries after the first start with a 1 DIP dashed rule and 16 DIPs
// of padding; the caller's list has the 16 DIP gap.
func SessionRow(c *ui.Context, p SessionRowProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.Column(cc).Gap(tokens.ListRowTextGap).Role(ui.RoleGroup).Label(p.Name)
	if !p.First {
		e = Rule(e, env, RuleTop, true).Padding(tokens.HostSessionGap, 0, 0, 0)
	}
	return e.Children(func() {
		ui.Row(c).Wrap().AlignItems(ui.Center).GapX(tokens.HostSessionGap).GapY(tokens.HostSessionHeadGapY).Children(func() {
			Text(c, p.Name, tokens.HostSessionNameText).TextColor(env.P.Text)
			if p.Status != "" {
				Text(c, p.Status, tokens.HostSessionStatusText).TextColor(env.P.TextMuted)
			}
		})
		ui.Row(c).AlignItems(ui.Center).Gap(tokens.ListRowGap).Children(func() {
			Text(c, p.ID, tokens.LibraryMeta).TextColor(env.P.Text).Grow(1).MinWidth(0).Selectable()
			if p.OnCopy != nil {
				if Button(c, ButtonProps{Icon: IconCopy, IconSize: 18, AccessLabel: p.CopyLabel, Variant: VariantGhost, Size: SizeIconSm, Key: "copy"}).Clicked() {
					p.OnCopy()
				}
			}
		})
	})
}

// BlockedRowProps describes a blocked-computer row.
type BlockedRowProps struct {
	Name, Sublabel string
	ActionLabel    string
	OnAction       func()
	// ActionDisabled disables the button (a request is running).
	ActionDisabled bool
	// First drops the top rule, for the first row of a list that has its own heading border.
	First bool
	Key   any
}

// BlockedRow draws a blocked computer: name 500 with a muted sublabel on the
// left, an outline small button on the right, 12 DIPs of padding and a solid
// rule above.
func BlockedRow(c *ui.Context, p BlockedRowProps) ui.Element {
	env := theme.Of(c)
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	e := ui.Row(cc).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(tokens.BlockedRowGap).
		Padding(tokens.BlockedRowPaddingY, 0).Role(ui.RoleGroup).Label(p.Name)
	if !p.First {
		e = Rule(e, env, RuleTop, false)
	}
	return e.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(tokens.BlockedRowTextGap).Children(func() {
			Text(c, p.Name, tokens.BlockedName).TextColor(env.P.Text)
			if p.Sublabel != "" {
				Text(c, p.Sublabel, tokens.BlockedSub).TextColor(env.P.TextMuted)
			}
		})
		if p.ActionLabel != "" {
			if Button(c, ButtonProps{Label: p.ActionLabel, Variant: VariantOutline, Size: SizeSm, Disabled: p.ActionDisabled, Key: "action"}).Clicked() && !p.ActionDisabled && p.OnAction != nil {
				p.OnAction()
			}
		}
	})
}

// LockedProps describes the locked-state block of the settings dialog.
type LockedProps struct {
	// Icon is the 15 DIP lock icon.
	Icon *ui.SVG
	Text string
}

// LockedNotice is the warning block shown when a setting cannot change
// (.settings-locked): warning-soft fill, warning text 12, icon and reason
// centered across in a row, 12 DIPs of padding, 9 DIPs of gap, 20 DIPs under.
func LockedNotice(c *ui.Context, p LockedProps) ui.Element {
	env := theme.Of(c)
	return ui.Row(c).AlignItems(ui.Center).Gap(tokens.LockedGap).Padding(tokens.LockedPadding).
		Radius(tokens.Radius).Background(env.P.WarningSoft).TextColor(env.P.Warning).
		Margin(0, 0, tokens.LockedMarginBottom, 0).Children(func() { // <p class="settings-locked">: no role
		if p.Icon != nil {
			ui.Icon(c, p.Icon).FontSize(tokens.LockedIconSize).Shrink(0).TextColor(env.P.Warning)
		}
		Text(c, p.Text, tokens.LockedText).TextColor(env.P.Warning).Grow(1).MinWidth(0)
	})
}

package settings

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// paneIcon is the Lucide icon of a pane.
func paneIcon(p present.SettingsPane) *ui.SVG {
	switch p {
	case present.SettingsPaneAccounts:
		return kit.IconUser
	case present.SettingsPaneAudio:
		return kit.IconVolume2
	case present.SettingsPaneLogs:
		return kit.IconActivity
	}
	return kit.IconSettings
}

// paneList is the list of panes: ONE tab stop with the arrows (kit.RowList). In the medium and wide layouts the chosen pane is
// the selected row; in the compact one a row opens its pane (and none is chosen, so a second tap on the same row opens it again).
func (d *Dest) paneList(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	panes := present.AllSettingsPanes()
	compact := f.Compact()
	if compact {
		if d.panes.Selected() != -1 {
			d.panes.Choose(-1)
		}
	} else if i := slices.Index(panes, d.pane); d.panes.Selected() != i {
		d.panes.Choose(i)
	}
	sp := vm.Space(env)
	rowH, rowGap, padY, padX := tokens.RowHeight, tokens.RowGap, tokens.RowPadY, tokens.RowPadX
	if env.Compact {
		rowH, rowGap, padY, padX = tokens.CompactPaneRowHeight, tokens.CompactRowGap, tokens.CompactRowPadY, tokens.CompactRowPadX
	}
	ui.Column(c.Key("panes")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		kit.Text(c, loc.T(i18n.Settings), tokens.PageTitle).Margin(sp.Pad, sp.Pad, sp.GapSmall, sp.Pad).SingleLine().Role(ui.RoleHeading).Level(1)
		ui.Column(c.Key("rows")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Padding(0, sp.GapSmall).Children(func() {
			res := kit.RowList(c, kit.RowListProps{
				State: &d.panes, Count: len(panes), ListLabel: tr(loc, kSections),
				Key:   func(i int) any { return panes[i] },
				Label: func(i int) string { return panes[i].Title(loc) },
				Row: func(r kit.RowListRow) {
					p := panes[r.Index]
					row := ui.Row(r.C.Key(p)).AlignSelf(ui.Stretch).MinHeight(rowH).AlignItems(ui.Center).Gap(rowGap).
						Padding(padY, padX).Radius(tokens.Radius)
					if p == present.SettingsPaneAccounts {
						// This is the specific list row's content: native pointer input bubbles to the list's actionable row.
						row = kit.Probe(c, "settings-accounts", row)
					}
					if r.Hovered && !r.Current {
						row = row.Background(env.P.Hover.Alpha(tokens.HoverRowAlpha))
					}
					row.Children(func() {
						if r.Current {
							ui.Box(r.C.Key("bar")).Absolute().Left(0).Top(tokens.SelectionBarInset).Bottom(tokens.SelectionBarInset).
								Width(tokens.NavSelectedBarWidth).Radius(tokens.Radius).Background(env.P.Accent).IgnoreInput(true).AccessHidden(true)
							if r.ListFocused {
								ui.Box(r.C.Key("focus")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(tokens.Radius).
									Border(tokens.RowFocusWidth, env.P.Focus).IgnoreInput(true).AccessHidden(true).ZIndex(2)
							}
						}
						ui.Icon(r.C, paneIcon(p)).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(env.P.TextMuted)
						kit.Text(r.C, p.Title(loc), tokens.Body).Grow(1).MinWidth(0).SingleLine()
						if compact {
							ui.Icon(r.C, kit.IconChevronRight).FontSize(tokens.ListRowIconSize).Shrink(0).TextColor(env.P.TextMuted)
						}
					})
				},
			})
			switch {
			case res.Changed && res.Selected >= 0 && res.Selected < len(panes):
				d.choosePane(panes[res.Selected])
				if compact {
					d.inPane = true
				}
			case res.Activated >= 0 && res.Activated < len(panes):
				d.choosePane(panes[res.Activated])
				d.inPane = true
			}
		})
	})
}

// scroll is the scrolling, padded column of a pane, centred at the card width.
func (d *Dest) scroll(c *ui.Context, f shell.Frame, key string, body func(inner float32)) {
	sp := vm.Space(theme.Of(c))
	width := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
	kit.ScrollArea(c, kit.ScrollProps{}, func() {
		ui.Column(c.Key(key)).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(width).MaxWidth(f.Width).Padding(sp.Pad).Gap(sp.Gap).Children(func() {
			body(width - 2*sp.Pad)
		})
	}).Grow(1).MinHeight(0)
}

// header is the title of a pane; in the compact layout it carries the Back button to the list of panes.
func (d *Dest) header(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, title string) {
	if f.Compact() {
		if kit.Button(c, kit.ButtonProps{Key: "back", Label: loc.T(i18n.Settings), AccessLabel: tr(loc, kBack),
			Icon: kit.IconChevronLeft, Variant: kit.VariantGhost, Size: kit.SizeSm}).AlignSelf(ui.Start).Clicked() {
			d.Back()
		}
	}
	kit.Text(c, title, tokens.PageTitle).SingleLine().Role(ui.RoleHeading).Level(1)
}

// section is a titled card of settings.
func section(c *ui.Context, key, title string, body func()) {
	sp := vm.Space(theme.Of(c))
	kit.Card(c, kit.CardProps{Variant: kit.CardFlush, Label: title, Key: key}, func() {
		ui.Column(c.Key("in")).AlignItems(ui.Stretch).Padding(sp.Pad).Gap(sp.Gap).Children(func() {
			if title != "" {
				kit.Text(c, title, tokens.CardTitle).Role(ui.RoleHeading).Level(2)
			}
			body()
		})
	})
}

// help is a muted explanation line.
func help(c *ui.Context, env theme.Env, s string) ui.Element {
	return kit.Text(c, s, tokens.FieldHelp).TextColor(env.P.TextSecondary)
}

// status is a help line that assistive technology reads as a status.
func status(c *ui.Context, env theme.Env, s string) ui.Element {
	return help(c, env, s).Role(ui.RoleStatus)
}

// failure is an error line.
func failure(c *ui.Context, env theme.Env, s string) ui.Element {
	return kit.Text(c, s, tokens.FieldError).TextColor(env.P.Danger).Role(ui.RoleAlert)
}

// toggleRow is a label with a switch; it reports a change. The switch is named by the label.
func toggleRow(c *ui.Context, key, label string, on *bool, disabled bool) (changed bool) {
	sp := vm.Space(theme.Of(c))
	ui.Row(c.Key(key)).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
		kit.Text(c, label, tokens.Body).Grow(1).MinWidth(0)
		changed = kit.Toggle(c, kit.ToggleProps{Key: "t", On: on, AccessLabel: label, Disabled: disabled}).Changed()
	})
	return changed
}

// flag is a switch whose value the user just chose: it shows the choice until the core has answered, then the state again.
type flag struct {
	pending bool
	v       bool
}

// value is what the switch shows given the state.
func (f *flag) value(state bool) bool {
	if f.pending {
		return f.v
	}
	return state
}

// set records a choice; done ends it.
func (f *flag) set(v bool) { f.pending, f.v = true, v }
func (f *flag) done()      { f.pending = false }

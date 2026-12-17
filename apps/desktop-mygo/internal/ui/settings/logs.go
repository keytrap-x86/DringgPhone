package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// logsShown is how many lines the pane draws (the newest); Copy takes every line the journal holds.
const logsShown = 200

// logs is the view state of the Logs pane: the lines last read from the core (read again only when the journal's revision moved)
// and whether they were just copied.
type logs struct {
	lines  []app.LogLine
	rev    uint64
	loaded bool
	copied bool
}

// logText is the journal as text, oldest first, one line each: what Copy puts on the clipboard.
func logText(lines []app.LogLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.At.Format("2006-01-02 15:04:05.000"))
		b.WriteByte(' ')
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// logsPane is Settings > Logs: what the app did since it started, newest first, with Copy. The core wakes the window for a new
// line only while this pane is shown (Core.SettingsPaneShown), so the pane never polls.
func (d *Dest) logsPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if rev := d.core.LogRevision(); !d.logs.loaded || rev != d.logs.rev {
		d.logs.lines, d.logs.rev = d.core.LogLines()
		d.logs.loaded, d.logs.copied = true, false
	}
	lines := d.logs.lines
	sp := vm.Space(env)
	ui.Column(c.Key("logs")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		d.scroll(c, f, "logs-scroll", func(inner float32) {
			d.header(c, env, loc, f, present.SettingsPaneLogs.Title(loc))
			section(c, "logs-about", "", func() {
				help(c, env, tr(loc, kLogsHelp))
				if path := d.core.LogFile(); path != "" {
					help(c, env, tr(loc, kLogsFile, i18n.A("path", present.Sanitize(path, 300))))
				} else {
					help(c, env, tr(loc, kLogsMemory))
				}
				ui.Row(c.Key("logs-actions")).Wrap().AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
					if kit.Button(c, kit.ButtonProps{Key: "logs-copy", Label: tr(loc, kLogsCopy), Icon: kit.IconCopy, Variant: kit.VariantOutline,
						Size: kit.SizeSm, Disabled: len(lines) == 0}).Clicked() {
						c.WriteClipboard(logText(lines))
						d.logs.copied = true
					}
					if d.logs.copied {
						status(c, env, tr(loc, kLogsCopied))
					}
				})
			})
			section(c, "logs-lines", "", func() {
				if len(lines) == 0 {
					status(c, env, tr(loc, kLogsEmpty))
					return
				}
				first := max(len(lines)-logsShown, 0)
				ui.Column(c.Key("logs-list")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Role(ui.RoleList).Label(tr(loc, kLogsList)).Children(func() {
					for i := len(lines) - 1; i >= first; i-- {
						l := lines[i]
						ui.Row(c.Key(d.logs.rev - uint64(len(lines)-1-i))).AlignItems(ui.Start).Gap(sp.GapSmall).Role(ui.RoleListItem).Children(func() {
							kit.Text(c, l.At.Format("15:04:05"), tokens.ListRowMeta).Shrink(0).TextColor(env.P.TextMuted)
							kit.Text(c, l.Text, tokens.ListRowMeta).Grow(1).MinWidth(0)
						})
					}
				})
				if first > 0 {
					help(c, env, tr(loc, kLogsOlder, i18n.A("count", first)))
				}
			})
		})
	})
}

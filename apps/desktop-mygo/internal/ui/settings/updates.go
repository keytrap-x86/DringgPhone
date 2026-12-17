package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/platform/selfupdate"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// Updates is what the General pane uses of the application's update flow (internal/platform/selfupdate behind main.go's
// adapter). Every call returns at once; the window is redrawn by whoever owns the flow when its status changes.
type Updates interface {
	// Status is the current status. Cheap, never blocks.
	Status() selfupdate.Status
	// Check asks the feed now; Install downloads and installs the update found; SetAutomatic keeps the automatic-update choice
	// (check at start and daily, install what is found).
	Check()
	Install()
	SetAutomatic(on bool)
	// Restart quits the app through its normal shutdown and starts the installed version. The owner refuses it while a call is
	// live; the pane disables the button then.
	Restart()
}

// Bounds of what the updater's own texts may take of the pane.
const (
	updateNotesLines = 8
	updateNotesLine  = 200
	updateErrorMax   = 300
)

// updatesSection is General > Updates: the running version, the automatic-update switch, and where the update flow stands with
// the one action that fits (check, install, restart). Absent without an update flow.
func (d *Dest) updatesSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if d.updates == nil {
		return
	}
	st := d.updates.Status()
	section(c, "updates", tr(loc, kUpdates), func() {
		if st.Current != "" {
			help(c, env, tr(loc, kUpdVersion, i18n.A("version", present.Sanitize(st.Current, 40))))
		}
		if !st.Known {
			return
		}
		if !st.Supported {
			status(c, env, tr(loc, kUpdUnsupported))
			return
		}
		auto := st.Automatic
		if toggleRow(c, "updates-auto", tr(loc, kUpdAutomatic), &auto, false) {
			d.updates.SetAutomatic(auto)
		}
		version := i18n.A("version", present.Sanitize(st.Version, 40))
		switch st.Phase {
		case selfupdate.Checking:
			status(c, env, tr(loc, kUpdChecking))
		case selfupdate.UpToDate:
			status(c, env, tr(loc, kUpdUpToDate))
		case selfupdate.Available:
			status(c, env, tr(loc, kUpdAvailable, version))
			d.updateNotes(c, env, loc, st)
		case selfupdate.Downloading:
			if st.Total > 0 {
				status(c, env, tr(loc, kUpdDownloadingPct, version, i18n.A("percent", min(st.Downloaded*100/st.Total, 100))))
			} else {
				status(c, env, tr(loc, kUpdDownloading, version))
			}
		case selfupdate.Ready:
			status(c, env, tr(loc, kUpdReady, version))
		case selfupdate.Failed:
			// A background check that failed stays quiet: the next one, or the user's own, tells.
			if st.Manual {
				title := tr(loc, kUpdCheckFailed)
				if st.Version != "" {
					title = tr(loc, kUpdInstallFailed)
				}
				failure(c, env, title)
				if detail := present.Sanitize(st.Err, updateErrorMax); detail != "" {
					help(c, env, detail)
				}
			}
		}
		d.updateAction(c, env, loc, f, st)
	})
}

// updateNotes shows the release notes of the update as plain lines (the feed's Markdown is not rendered: headings lose their
// marks, list items get a bullet), each sanitised, the whole bounded.
func (d *Dest) updateNotes(c *ui.Context, env theme.Env, loc i18n.Localizer, st selfupdate.Status) {
	lines := noteLines(st.Notes)
	if len(lines) == 0 {
		return
	}
	sp := vm.Space(env)
	ui.Column(c.Key("updates-notes")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		kit.Text(c, tr(loc, kUpdNotes), tokens.FieldHelp)
		for i, line := range lines {
			help(c.Key(i), env, line)
		}
	})
}

// noteLines turns release notes (Markdown from the update feed, untrusted) into at most updateNotesLines plain lines.
func noteLines(notes string) []string {
	var out []string
	for _, raw := range strings.Split(notes, "\n") {
		line := strings.TrimSpace(raw)
		bullet := false
		switch {
		case strings.HasPrefix(line, "#"):
			line = strings.TrimSpace(strings.TrimLeft(line, "#"))
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			line, bullet = strings.TrimSpace(line[2:]), true
		}
		line = present.Sanitize(line, updateNotesLine)
		if line == "" {
			continue
		}
		if bullet {
			line = "•\u00a0" + line
		}
		if len(out) == updateNotesLines {
			out = append(out, "…")
			break
		}
		out = append(out, line)
	}
	return out
}

// updateAction is the one button of the section.
func (d *Dest) updateAction(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, st selfupdate.Status) {
	button := func(key, label string, variant kit.ButtonVariant, busy, disabled bool) bool {
		return kit.Button(c, kit.ButtonProps{Key: key, Label: label, Variant: variant, Wrap: true, Busy: busy,
			Disabled: disabled}).AlignSelf(ui.Start).Clicked() && !disabled
	}
	switch {
	case st.Phase == selfupdate.Ready:
		// Never over a live call: the restart ends the engine.
		// a live source handoff counts as a live call (its call is parked; only this device would retrieve it)
		src, moving := f.Snap.Handoff.Source.Get()
		live := present.QuitNeedsConfirmation(f.Snap.State) || moving && !src.Phase.IsFinal()
		if button("updates-restart", tr(loc, kUpdRestart), kit.VariantDefault, false, live) {
			d.updates.Restart()
		}
		if live {
			status(c, env, tr(loc, kUpdRestartCalls))
		}
	case st.Phase == selfupdate.Downloading:
		button("updates-install", tr(loc, kUpdInstall), kit.VariantDefault, true, true)
	case st.Phase == selfupdate.Available:
		if button("updates-install", tr(loc, kUpdInstall), kit.VariantDefault, false, false) {
			d.updates.Install()
		}
	case st.Phase == selfupdate.Failed && st.Version != "":
		if button("updates-install", tr(loc, kUpdRetry), kit.VariantOutline, false, false) {
			d.updates.Install()
		}
	default:
		checking := st.Phase == selfupdate.Checking
		if button("updates-check", tr(loc, kUpdCheck), kit.VariantOutline, checking, checking) {
			d.updates.Check()
		}
	}
}

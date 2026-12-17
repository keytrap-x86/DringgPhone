package settings

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/platform/autostart"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
)

// general is the view state of the General pane.
type general struct {
	// appearance is the saved appearance mode as the core's preferences hold it (the single source: read with the keep-running
	// preference when Settings is first entered, then what the user chose); appKnown tells it was read or chosen. Until then the
	// theme manager's own value is shown. sel is the index the segmented control edits.
	appearance present.AppearanceMode
	appKnown   bool
	sel        int
	// err is the failure of the live appearance switch, until dismissed.
	err domain.Option[domain.PresentableError]

	// voice is the index the voice visualizer's segmented control edits.
	voice int

	tray, keep, auto, compact flag
	// asking marks the call-link registration in flight.
	asking bool
}

// appearanceMode is the mode to show: the saved preference of the core once it is known (it is the single source: the theme manager is
// only the live switch and holds no copy that outlives the run), the manager's own value before that.
func (d *Dest) appearanceMode() present.AppearanceMode {
	if d.gen.appKnown {
		return d.gen.appearance
	}
	return present.AppearanceModeFromStored(domain.Some(string(d.themes.Preference())))
}

// generalPane is Settings > General: the appearance, then the rows of the system integration this run and this OS offer.
func (d *Dest) generalPane(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	ui.Column(c.Key("general")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		d.scroll(c, f, "general-scroll", func(inner float32) {
			d.header(c, env, loc, f, present.SettingsPaneGeneral.Title(loc))
			d.appearanceSection(c, env, loc)
			d.compactSection(c, env, loc, f)
			d.voiceSection(c, env, loc, f)
			d.updatesSection(c, env, loc, f)
			d.osSections(c, env, loc, f)
		})
	})
}

// appearanceSection is System / Light / Dark: it applies at once through the theme manager and is saved through the core.
func (d *Dest) appearanceSection(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	modes := present.AllAppearanceModes()
	d.gen.sel = int(d.appearanceMode())
	opts := make([]kit.SegmentedOption, len(modes))
	for i, m := range modes {
		opts[i] = kit.SegmentedOption{Label: m.Title(loc)}
	}
	section(c, "appearance", loc.T(i18n.Appearance), func() {
		if kit.Segmented(c, kit.SegmentedProps{Key: "appearance", Options: opts, Selected: &d.gen.sel, AccessLabel: loc.T(i18n.Appearance), Fill: true, Wrap: true}).Changed {
			m := modes[d.gen.sel]
			d.gen.appearance, d.gen.appKnown = m, true
			d.core.SetAppearance(m, nil) // the saved choice: the core's preference
			// the live switch. The manager may also try to write its own copy; that is not the saved choice, and a failure is shown.
			if err := d.themes.Set(theme.Parse(m.ID())); err != nil {
				d.gen.err = domain.Some(domain.NewPresentableError(tr(loc, kAppearanceFailed), present.Sanitize(err.Error(), 300)))
			} else {
				d.gen.err = domain.None[domain.PresentableError]()
			}
		}
		if e, ok := d.gen.err.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "appearance-error", Severity: kit.NoticeWarning, Title: e.Title, Message: e.Detail,
				OnDismiss: func() { d.gen.err = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		help(c, env, loc.T(i18n.AppearanceSystemNote))
	})
}

// compactSection is the compact-mode switch: it tightens padding, gaps, and row heights across screens at once
// (Snapshot.CompactMode) and is saved through the core.
func (d *Dest) compactSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	section(c, "compact-mode", tr(loc, kCompactMode), func() {
		on := d.gen.compact.value(f.Snap.CompactMode)
		if toggleRow(c, "compact-mode-on", tr(loc, kCompactModeToggle), &on, false) {
			d.gen.compact.set(on)
			d.core.SetCompactMode(on, func() { d.gen.compact.done() })
		}
		help(c, env, tr(loc, kCompactModeNote))
	})
}

// voiceSection is the voice visualizer behind the avatar of a live call: Living blob (the default), Voice ripples, Soft halo, Off. The
// choice applies at once (Snapshot.VoiceViz) and is saved through the core.
func (d *Dest) voiceSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	modes := present.AllVoiceVisualizers()
	labels := [...]string{present.VoiceVisualizerBlob: tr(loc, kVoiceBlob), present.VoiceVisualizerRipples: tr(loc, kVoiceRipples),
		present.VoiceVisualizerHalo: tr(loc, kVoiceHalo), present.VoiceVisualizerOff: tr(loc, kVoiceOff)}
	opts := make([]kit.SegmentedOption, len(modes))
	for i, m := range modes {
		opts[i] = kit.SegmentedOption{Label: labels[m]}
	}
	d.gen.voice = int(f.Snap.VoiceViz)
	section(c, "voice-visualizer", tr(loc, kVoiceViz), func() {
		if f.Width > 0 && f.Width < tokens.ListNarrowContacts {
			// Below 340 DIP, a 4-option segmented bar gives each French label ~60 DIP;
			// a 2x2 grid keeps every choice visible and spacious with no cramped wrapping.
			ui.Column(c.Key("voice-grid")).AlignItems(ui.Stretch).Gap(tokens.CallGapSmall).Role(ui.RoleGroup).Label(tr(loc, kVoiceViz)).Children(func() {
				for row := 0; row < len(modes); row += 2 {
					end := min(row+2, len(modes))
					ui.Row(c.Key(row)).AlignItems(ui.Stretch).Gap(tokens.CallGapSmall).Children(func() {
						for i := row; i < end; i++ {
							m := modes[i]
							on := f.Snap.VoiceViz == m
							b := kit.Button(c, kit.ButtonProps{Key: m.ID(), Label: labels[m], Variant: kit.VariantOutline, Size: kit.SizeSm, Pressed: &on, Wrap: true}).Grow(1).Shrink(1).MinWidth(0)
							if b.Clicked() {
								d.core.SetVoiceVisualizer(m, nil)
							}
						}
					})
				}
			})
		} else if kit.Segmented(c, kit.SegmentedProps{Key: "voice-visualizer", Options: opts, Selected: &d.gen.voice, AccessLabel: tr(loc, kVoiceViz), Fill: true, Wrap: true}).Changed {
			d.core.SetVoiceVisualizer(modes[d.gen.voice], nil)
		}
		help(c, env, tr(loc, kVoiceNote))
	})
}

// osSections are the tray, start-at-login, call-link and notification rows, each only where the OS and this run offer it
// (Snapshot.OS and Snapshot.Tray; a run without system integration says so instead).
func (d *Dest) osSections(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	os := f.Snap.OS
	if !os.Enabled {
		section(c, "integration", loc.T(i18n.SystemIntegration), func() { status(c, env, d.tr(loc, i18n.OsIntegrationOff)) })
		return
	}
	d.traySection(c, env, loc, f)
	d.autostartSection(c, env, loc, os)
	d.linksSection(c, env, loc, f, os)
	d.notificationsSection(c, env, loc, os)
}

func (d *Dest) traySection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	t := f.Snap.Tray
	if t.Availability == app.TrayNotOffered {
		return
	}
	shown := t.Availability == app.TrayShown || t.Availability == app.TrayPending
	unavailable := t.Availability == app.TrayNoHost || t.Availability == app.TrayFailed
	section(c, "tray", d.tr(loc, i18n.Tray), func() {
		show := d.gen.tray.value(shown)
		if toggleRow(c, "tray-show", d.tr(loc, i18n.ShowTrayIcon), &show, unavailable || t.Availability == app.TrayPending) {
			d.gen.tray.set(show)
			d.core.SetShowTrayItem(show, func(app.TrayStatus) { d.gen.tray.done() })
		}
		keep := d.gen.keep.value(f.Snap.KeepRunning) && (show && !unavailable)
		if toggleRow(c, "tray-keep", d.tr(loc, i18n.KeepRunningInTray), &keep, !show || unavailable) {
			d.gen.keep.set(keep)
			d.core.SetKeepRunningInTray(keep, func() { d.gen.keep.done() })
		}
		switch {
		case unavailable:
			why := d.tr(loc, i18n.TrayNoHost)
			if t.Availability == app.TrayFailed && t.Detail != "" {
				why = t.Detail
			}
			msg := d.tr(loc, i18n.TrayUnavailable, i18n.A("why", why))
			if d.svc.OS() == kit.Linux {
				msg = d.tr(loc, i18n.TrayUnavailableGnome, i18n.A("why", why))
			}
			status(c, env, msg)
		case !show:
			status(c, env, d.tr(loc, i18n.NoTrayIconQuits))
		}
	})
}

func (d *Dest) autostartSection(c *ui.Context, env theme.Env, loc i18n.Localizer, os app.OSStatus) {
	if os.Autostart == autostart.Unsupported || os.Autostart == 0 {
		return
	}
	section(c, "autostart", loc.T(i18n.StartAtLogin), func() {
		on := d.gen.auto.value(os.Autostart.IsOn())
		if toggleRow(c, "autostart", loc.T(i18n.StartWhenSignIn), &on, false) {
			d.gen.auto.set(on)
			d.core.SetAutostart(on, func(app.OSStatus) { d.gen.auto.done() })
		}
		if cap, ok := os.Autostart.Caption(loc); ok {
			if cap == loc.T(i18n.AutostartCaption) {
				cap = d.tr(loc, i18n.AutostartCaption) // the platform's wording of the same sentence (menu bar on macOS)
			}
			status(c, env, cap)
		}
		if os.LastErrorKind == "autostart" && os.LastError != "" {
			failure(c, env, present.Sanitize(os.LastError, 300))
		}
	})
}

func (d *Dest) linksSection(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, os app.OSStatus) {
	if !os.HasHandler || os.Handler.Kind == urlhandler.Unsupported || os.Handler.Kind == 0 {
		return
	}
	section(c, "links", loc.T(i18n.CallLinks), func() {
		if text, ok := os.Handler.Text(loc); ok {
			status(c, env, text)
		}
		registered := os.Handler.Kind == urlhandler.Registered
		if kit.Button(c, kit.ButtonProps{Key: "register", Label: loc.T(i18n.MakeHandlerForCallLinks), Variant: kit.VariantOutline, Wrap: true,
			Disabled: registered || d.gen.asking}).AlignSelf(ui.Start).Clicked() && !d.gen.asking {
			d.gen.asking = true
			d.core.RegisterCallLinkHandler(func(app.OSStatus) { d.gen.asking = false })
		}
		if uri := d.core.CallLinkSettingsURI(); !registered && uri != "" {
			status(c, env, loc.T(i18n.WindowsKeepsChosenApp))
			if kit.Button(c, kit.ButtonProps{Key: "system", Label: loc.T(i18n.OpenDefaultApps), Variant: kit.VariantLink, Icon: kit.IconArrowUpRight}).AlignSelf(ui.Start).Clicked() {
				c.OpenURL(uri) // the core's own settings page, not a link from the network (shell.ExternalURL is for those)
			}
		}
		help(c, env, loc.T(i18n.LinkOnlyFillsNumber))
		if os.LastErrorKind == "handler" && os.LastError != "" {
			failure(c, env, present.Sanitize(os.LastError, 300))
		}
	})
}

func (d *Dest) notificationsSection(c *ui.Context, env theme.Env, loc i18n.Localizer, os app.OSStatus) {
	var text string
	switch os.Notifications {
	case platform.AuthAuthorized:
		text = loc.T(i18n.NotificationsOn)
	case platform.AuthDenied:
		text = loc.T(i18n.NotificationsOff)
	case platform.AuthNotDetermined:
		text = loc.T(i18n.Checking)
	default:
		return // unavailable: no row, as the old app
	}
	section(c, "notifications", loc.T(i18n.Notifications), func() { status(c, env, text) })
}

// tr is the text of a message in the wording of the platform the window runs on: the tray of Windows and Linux is the menu bar on macOS.
// This is the one place the Settings pane picks it (the OS its services report, never runtime.GOOS).
func (d *Dest) tr(loc i18n.Localizer, msg i18n.Msg, args ...i18n.Arg) string {
	return loc.TrOn(i18n.Platform(d.svc.OS()), msg, args...)
}

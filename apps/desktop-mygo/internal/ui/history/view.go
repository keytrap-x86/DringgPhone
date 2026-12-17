package history

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// frame does what a frame owes to the keyboard and to the clock: it puts a number on the clipboard when a shortcut asked for it
// and lets a confirmation go after its time.
func (d *Dest) frame(c *ui.Context, loc i18n.Localizer) {
	d.ctx = c
	d.textFocus = c.FocusTakesText()
	now := c.Now()
	if d.pendingCopy != "" {
		c.WriteClipboard(d.pendingCopy)
		c.Announce(loc.T(i18n.NumberCopied))
		d.pendingCopy = ""
		d.notice, d.noticeUntil = loc.T(i18n.NumberCopied), now.Add(noticeLife)
	}
	if d.notice != "" {
		if !now.Before(d.noticeUntil) {
			d.notice = ""
		} else {
			c.After(d.noticeUntil.Sub(now))
		}
	}
}

func kindOf(k present.HistoryKind) kit.HistoryDirection {
	switch k {
	case present.HistoryIncoming:
		return kit.DirIncoming
	case present.HistoryMissed:
		return kit.DirMissed
	case present.HistoryNotAnswered:
		return kit.DirNotAnswered
	}
	return kit.DirOutgoing
}

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// engineRunning: the engine is up (the history is only said to be unavailable, or loading, once it is).
func engineRunning(f shell.Frame) bool { return f.Snap.State.Engine.Kind == state.EngineRunning }

// detailVisible: the call-back's feedback is drawn where the user is looking: in the detail when there is one.
func (d *Dest) detailVisible(f shell.Frame) bool {
	if f.Compact() {
		return d.ShowsDetail()
	}
	return d.hasSel
}

// unavailableText is why the calls are not recorded, as the user reads it. When the database could not be opened the core's own
// sentence carries the file's path; the path is for the logs, not for the screen: the sentence is written here without it and the
// reason has it taken out.
func (d *Dest) unavailableText(loc i18n.Localizer, f shell.Frame, core string) string {
	p := f.Snap.Meta.Persistence
	if !p.IsUnavailable() {
		return present.Sanitize(core, 300)
	}
	reason := p.Reason()
	if path := p.Path(); path != "" {
		reason = strings.ReplaceAll(reason, path, "…")
	}
	return tr(loc, strDatabaseOff, i18n.A("reason", present.Sanitize(reason, 200)))
}

// ---- the list pane ----

// List builds the list pane: the header, then what the data is (a list, an empty state, the reason calls are not recorded).
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.frame(c, loc)
	d.listFocus = false
	unavailable, isUnavailable := d.data.unavailable.Get()
	isUnavailable = isUnavailable && engineRunning(f)
	ui.Column(c.Key("history")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		showControls := d.data.loaded && !isUnavailable && len(d.data.entries) > 0
		// the title, the controls and the lines of feedback: above the rows, inside the list when there is one (kit.RowListProps.Header:
		// first in the Tab order, not scrolled), at the pane's own padding otherwise
		head := func(padX float32) {
			d.header(c, env, loc, f, showControls, padX)
			d.listFeedback(c, env, loc, f, padX)
		}
		sp := vm.Space(env)
		if !(d.data.loaded && !isUnavailable && len(d.data.entries) > 0) {
			head(sp.Pad)
		}
		switch {
		case isUnavailable:
			kit.EmptyState(c, kit.EmptyStateProps{Key: "unavailable", Icon: kit.IconTriangleAlert, Title: loc.T(i18n.CallsNotRecorded), Body: d.unavailableText(loc, f, unavailable), Fill: true})
		case !d.data.loaded:
			msg := loc.T(i18n.HistoryAvailableOnceEngineStarted)
			if engineRunning(f) {
				msg = loc.T(i18n.Loading)
			}
			ui.Column(c.Key("loading")).Padding(sp.Pad).Children(func() {
				kit.Text(c, msg, tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
			})
		case len(d.data.entries) == 0:
			kit.EmptyState(c, kit.EmptyStateProps{Key: "empty", Icon: kit.IconPhone, Title: loc.T(i18n.NoCallsYet), Body: loc.T(i18n.NoCallsYetDetail), Fill: true,
				Action: func() {
					if kit.Button(c, kit.ButtonProps{Key: "open-dial", Label: tr(loc, strOpenKeypad), Icon: kit.IconGrid3x3, Variant: kit.VariantOutline,
						Disabled: d.placing}).Clicked() {
						d.svc.Go(shell.DestDial)
					}
				}})
		default:
			d.rows(c, env, loc, f, head)
		}
	})
	d.focusSearch = false // asked while there was no field to take it: not for a later frame
	d.clearDialog(c, loc)
}

// header is the title with the Clear button, the search field and the All / Missed filter.
func (d *Dest) header(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, controls bool, padX float32) {
	sp := vm.Space(env)
	ui.Column(c.Key("header")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Padding(sp.Pad, padX, sp.GapSmall, padX).Children(func() {
		ui.Row(c.Key("title")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
			kit.Text(c, loc.T(i18n.TabHistory), tokens.PageTitle).Grow(1).MinWidth(0).SingleLine()
			// Clear history is always on screen and disabled while there is nothing to clear (UI-162): a control that comes and
			// goes with the data moves the title and tells the user nothing.
			// A narrow list keeps the title whole: the button is its icon then, with the same name and a tip.
			bp := kit.ButtonProps{Key: "clear", Label: loc.T(i18n.ClearHistoryEllipsis), Icon: kit.IconTrash2, Variant: kit.VariantOutline, Size: kit.SizeSm, Disabled: !controls}
			if f.Width < tokens.ListNarrowHistory {
				bp.Label, bp.AccessLabel, bp.Size = "", loc.T(i18n.ClearHistoryEllipsis), kit.SizeIconSm
			}
			b := kit.Button(c, bp).Bind(&d.clearOpener)
			if bp.Label == "" {
				kit.Tooltip(c, b, kit.TooltipProps{Text: bp.AccessLabel})
			}
			if b.Clicked() && controls && !vm.Ringing(f.Snap.State, f.Snap.Handoff) { // a ringing call's card is never covered by the question
				d.confirm = true
			}
		})
		if !controls {
			return
		}
		auto := d.focusSearch
		d.focusSearch = false
		shortcut := "Ctrl+F"
		if d.svc.OS() == kit.Darwin {
			shortcut = "Cmd+F"
		}
		resultsLabel := ""
		if strings.TrimSpace(d.query) != "" {
			resultsLabel = strconv.Itoa(len(d.items(loc, f)))
		}
		sr := kit.SearchField(c, kit.SearchFieldProps{Key: d.searchGen, Value: &d.query, Placeholder: tr(loc, strSearchPlaceholder), AccessLabel: tr(loc, strSearchLabel),
			ClearLabel: uistr.T(loc, uistr.TransferClearSearch), Shortcut: shortcut, ResultsLabel: resultsLabel, AutoFocus: auto})
		size := kit.SegmentedDefault
		if f.Compact() {
			size = kit.SegmentedTouch
		}
		seg := kit.Segmented(c, kit.SegmentedProps{Key: "filter", Selected: &d.filter, AccessLabel: tr(loc, strFilterLabel), Size: size,
			Options: []kit.SegmentedOption{{Label: tr(loc, strFilterAll)}, {Label: tr(loc, strFilterMissed)}}})
		if sr.Changed || seg.Changed {
			d.list = kit.RowListState{}
			d.hasSel, d.showDetail = false, false
		}
	})
}

// listFeedback: the model's own error with its dismissal, and the confirmations and call-back lines when no detail shows them.
func (d *Dest) listFeedback(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, padX float32) {
	e, hasErr := d.data.err.Get()
	showHere := !d.detailVisible(f)
	if !hasErr && !(showHere && d.hasFeedback()) {
		return
	}
	sp := vm.Space(env)
	ui.Column(c.Key("feedback")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Padding(0, padX, sp.GapSmall, padX).Children(func() {
		if hasErr {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "history-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300),
				OnDismiss: d.dismissError, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if showHere {
			d.feedback(c, env, loc)
		}
	})
}

func (d *Dest) hasFeedback() bool {
	return d.callErr.IsSome() || d.callRefusal != "" || d.notice != ""
}

// feedback is the line of the last call back (its failure, the reason it was refused) and the confirmation of a copy.
func (d *Dest) feedback(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	if e, ok := d.callErr.Get(); ok {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "callback-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300),
			OnDismiss: func() { d.callErr = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
	}
	if d.callRefusal != "" {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "callback-refused", Severity: kit.NoticeWarning, Title: present.Sanitize(d.callRefusal, 300),
			OnDismiss: func() { d.callRefusal = "" }, DismissLabel: loc.T(i18n.Dismiss)})
	}
	if d.notice != "" {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "history-notice", Severity: kit.NoticeInfo, Title: d.notice})
	}
}

// rows is the list of calls and, under it, the button that reads the older ones.
func (d *Dest) rows(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, head func(padX float32)) {
	items := d.items(loc, f)
	noMatch := tr(loc, strNoMatches)
	if strings.TrimSpace(d.query) == "" {
		noMatch = tr(loc, strNoMissed)
	}
	if d.wantListFocus && len(items) > 0 { // only in a frame where the list is built: a request made while it is not would leak
		d.wantListFocus = false
		d.list.Focus(-1)
	}
	var cb struct {
		pressed bool
		entry   domain.HistoryEntry
	}
	hoverCurrent := false
	sp := vm.Space(env)
	ui.Column(c.Key("rows")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Padding(0, sp.Pad).
		ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
				d.pointer = true
			}
		}).Children(func() {
		res := kit.RowList(c, kit.RowListProps{
			State: &d.list, Count: len(items), ListLabel: loc.T(i18n.CallHistory),
			// a search with no match keeps the list (and so the search field above it) where it is
			Empty: func() {
				kit.EmptyState(c, kit.EmptyStateProps{Key: "no-match", Icon: kit.IconSearch, Title: noMatch, Fill: true})
			},
			Header: func() { // the rows' column pads the sides
				// ONE keyed block, so that lines that come and go (a notice) do not shift the list that follows it in the tree
				ui.Column(c.Key("list-head")).AlignItems(ui.Stretch).Children(func() { head(0) })
			},
			Key:   func(i int) any { return items[i].e.ID },
			Label: func(i int) string { return items[i].p.AccessibilityLabel },
			Row: func(r kit.RowListRow) {
				d.built++
				if d.rowSeen != nil {
					d.rowSeen(r.Index)
				}
				it := items[r.Index]
				if r.Current {
					d.listFocus = r.ListFocused
					hoverCurrent = hoverCurrent || r.Hovered
				}
				if d.rowRow(r, env, loc, f, it) {
					cb.pressed, cb.entry = true, it.e
				}
			},
		})
		if res.Selected >= 0 && res.Selected < len(items) {
			d.sel, d.hasSel = items[res.Selected].e.ID, true
		}
		switch {
		case cb.pressed:
			d.callBack(f, cb.entry)
		case res.Activated >= 0 && res.Activated < len(items):
			d.callBack(f, items[res.Activated].e)
		case d.pointer && f.Compact() && d.hasSel && (res.Changed || hoverCurrent):
			d.showDetail = true // a tap on a call opens it, also the one already chosen (the keys only move)
		}
		d.pointer = false
	})
	d.more(c, env, loc, f, items)
	// the next page loads when the rows in view come within 5 of the end (UI-153); a search keeps to the loaded calls, and the
	// button reads more
	if _, last := d.list.Visible(); d.data.canMore && strings.TrimSpace(d.query) == "" && d.filter == filterAll && last >= len(items)-5 {
		d.loadMore()
	}
}

// rowRow draws one call; it reports a press on the row's call-back button.
func (d *Dest) rowRow(r kit.RowListRow, env theme.Env, loc i18n.Localizer, f shell.Frame, it item) (callBack bool) {
	p := it.p
	clock := it.clock
	if clock == "" {
		clock = p.TimeText
	}
	address := ""
	if s, ok := p.Subtitle.Get(); ok {
		address = s
	}
	// the duration comes first: the line is cut at its end when the row is narrow, and the account address is what gives way
	detail := join(p.DurationText.UnwrapOr(""), p.Note.UnwrapOr(""), p.AccountLabel.UnwrapOr(""))
	sp := vm.Space(env)
	rowPadX := tokens.RowPadX
	if env.Compact {
		rowPadX = tokens.CompactRowPadX
	}
	// the list draws its scroll bar over the right edge of the rows: the row keeps out of that gutter, so its call button is not under it
	ui.Column(r.C.Key("group")).AlignItems(ui.Stretch).Padding(0, tokens.ScrollbarGutter, 0, 0).Children(func() {
		if it.heading != "" {
			kit.Text(r.C, it.heading, tokens.FieldLabel).TextColor(env.P.TextSecondary).SingleLine().Padding(sp.GapSmall, rowPadX, 0, rowPadX)
		}
		hr := kit.HistoryRow(r.C, kit.HistoryRowProps{
			Direction: kindOf(p.Kind), DirectionLabel: p.Label, Name: p.Title, Address: address, Detail: detail, Time: clock,
			Secure: p.Srtp, SecureLabel: loc.T(i18n.EncryptedSrtp), AccessLabel: p.AccessibilityLabel,
			CanCallBack: p.CanCallBack, CallBackLabel: loc.Tr(i18n.CallBackNamed, i18n.A("name", p.Title)), Reveal: f.Compact(),
			List: &r, Key: "row",
		})
		callBack = hr.CallBack
	})
	return callBack
}

// more is the button that reads the next page, with how many calls are shown.
func (d *Dest) more(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, items []item) {
	if !d.data.canMore {
		return
	}
	sp := vm.Space(env)
	shown := tr(loc, strShownOf, i18n.A("shown", len(d.data.entries)), i18n.A("total", d.data.total))
	ui.Column(c.Key("more")).AlignItems(ui.Center).Gap(tokens.CallGapTight).Padding(sp.GapSmall, sp.Pad, sp.Pad, sp.Pad).Children(func() {
		if d.loadingMore {
			kit.Text(c, tr(loc, strLoadingMore), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
			return
		}
		b := kit.Button(c, kit.ButtonProps{Key: "older", Label: loc.T(i18n.ShowOlderCalls), AccessLabel: loc.Tr(i18n.ShowOlderCallsCount, i18n.A("shown", len(d.data.entries)), i18n.A("total", d.data.total)),
			Variant: kit.VariantGhost, Size: kit.SizeSm})
		if b.Clicked() {
			d.loadMore()
		}
		kit.Text(c, shown, tokens.FieldHelp).TextColor(env.P.TextSecondary).SingleLine()
	})
}

// clearDialog is the confirmation of "Clear history…": Cancel (the default) and Escape keep the calls.
func (d *Dest) clearDialog(c *ui.Context, loc i18n.Localizer) {
	kit.Dialog(c, kit.DialogProps{
		Open: &d.confirm, Key: "history-clear", Variant: kit.DialogSmall, Title: loc.T(i18n.ClearCallHistoryQuestion), Description: loc.T(i18n.ClearHistoryConfirmText),
		// the Clear button gets the keyboard back when the question closes (Cancel, Escape); after a confirmed clear it is disabled
		Opener: &d.clearOpener,
		Actions: func() {
			if kit.Button(c, kit.ButtonProps{Key: "clear-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
				d.confirm = false
			}
			if kit.Button(c, kit.ButtonProps{Key: "clear-confirm", Label: loc.T(i18n.ClearHistory), Variant: kit.VariantDanger}).Clicked() {
				d.clearAll()
			}
		},
	})
}

// ---- the detail pane ----

// Detail builds the detail pane: the selected call with its three actions (in the compact layout it is the whole screen of
// the call).
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.frame(c, loc)
	if f.Compact() {
		// the list is not built beside the detail: what it last saw of the keyboard and of the pointer is gone
		d.listFocus, d.pointer = false, false
	}
	var it item
	ok := false
	if d.hasSel {
		items := d.items(loc, f)
		if i := find(items, d.sel); i >= 0 {
			it, ok = items[i], true
		}
	}
	if !ok {
		if f.Compact() {
			d.showDetail = false // the call is gone (deleted, or the list changed): back to the list
			return
		}
		if len(d.data.entries) > 0 {
			kit.EmptyState(c, kit.EmptyStateProps{Key: "select", Icon: kit.IconHistory, Title: tr(loc, strSelectCall), Fill: true})
		}
		return
	}
	sp := vm.Space(env)
	kit.ScrollArea(c, kit.ScrollProps{}, func() {
		w := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
		ui.Column(c.Key("detail")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(w).MaxWidth(f.Width).Padding(sp.Pad).Gap(sp.Gap).Children(func() {
			if f.Compact() {
				if kit.Button(c, kit.ButtonProps{Key: "back", Label: loc.T(i18n.TabHistory), AccessLabel: tr(loc, strBack), Icon: kit.IconChevronLeft,
					Variant: kit.VariantGhost, Size: kit.SizeSm}).AlignSelf(ui.Start).Clicked() {
					d.showDetail = false
				}
			}
			d.feedback(c, env, loc)
			d.detailHead(c, env, loc, it)
			d.facts(c, env, loc, f, it)
			d.actions(c, env, loc, f, it)
		})
	}).Grow(1).MinHeight(0)
}

func (d *Dest) detailHead(c *ui.Context, env theme.Env, loc i18n.Localizer, it item) {
	p := it.p
	dir := kindOf(p.Kind)
	iconCol := kit.DirectionColor(env, dir)
	wordCol := env.P.TextSecondary
	if p.IsMissed {
		wordCol = env.P.Danger
	}
	sp := vm.Space(env)
	ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(sp.Gap).Children(func() {
		kit.Avatar(c, kit.AvatarProps{Key: "avatar", Name: p.Title, Size: tokens.AvatarLarge, Tone: kit.ToneAuto})
		ui.Column(c.Key("who")).Grow(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
			kit.Text(c, p.Title, tokens.CallerName).SingleLine().TextColor(env.P.Text)
			ui.Row(c.Key("kind")).AlignItems(ui.Center).Gap(tokens.CallGapMid).Children(func() {
				ui.Icon(c, kit.DirectionIcon(dir)).FontSize(tokens.RowDirIcon).Shrink(0).TextColor(iconCol).AccessHidden(true)
				kit.Text(c, p.Label, tokens.CallState).TextColor(wordCol).SingleLine()
			})
		})
	})
}

// fact is one labelled line of the detail.
func fact(c *ui.Context, env theme.Env, key, label string, value func()) {
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(tokens.CallGapTight).Children(func() {
		kit.Text(c, label, tokens.FieldHelp).TextColor(env.P.TextSecondary)
		value()
	})
}

func (d *Dest) facts(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, it item) {
	p := it.p
	sp := vm.Space(env)
	ui.Column(c.Key("facts")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		if addr, ok := p.CopyText.Get(); ok {
			fact(c, env, "address", tr(loc, strDetailAddress), func() {
				ui.Row(c.Key("address-row")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
					kit.Text(c, addr, tokens.CallerNumber).TruncateMiddle().SingleLine().Grow(1).MinWidth(0).Selectable()
					if kit.CopyButton(c, kit.CopyButtonProps{Key: "copy-address", Label: loc.Tr(i18n.CopyNumberOf, i18n.A("name", p.Title)), CopiedLabel: loc.T(i18n.NumberCopied)}) {
						c.WriteClipboard(addr)
					}
				})
			})
		}
		if acct := d.accountOf(f, it); acct != "" {
			fact(c, env, "account", tr(loc, strDetailAccount), func() { kit.Text(c, acct, tokens.Body).TextColor(env.P.Text) })
		}
		fact(c, env, "when", tr(loc, strDetailWhen), func() { kit.Text(c, it.when, tokens.Body).TextColor(env.P.Text) })
		fact(c, env, "duration", tr(loc, strDetailDuration), func() {
			switch {
			case p.DurationText.IsSome():
				kit.Text(c, p.DurationText.UnwrapOr(""), tokens.Body).TextColor(env.P.Text)
			case p.Note.IsSome():
				kit.Text(c, p.Note.UnwrapOr(""), tokens.Body).TextColor(env.P.Text)
			default:
				kit.Text(c, tr(loc, strNoDuration), tokens.Body).TextColor(env.P.TextSecondary)
			}
		})
		if it.e.Answered {
			fact(c, env, "media", tr(loc, strDetailSecurity), func() {
				ui.Row(c.Key("media-row")).AlignItems(ui.Center).Gap(tokens.CallGapMid).Children(func() {
					msg := loc.T(i18n.NotEncrypted)
					if p.Srtp {
						ui.Icon(c, kit.IconLock).FontSize(tokens.SecurityIconSize).Shrink(0).TextColor(env.P.TextSecondary).AccessHidden(true)
						msg = loc.T(i18n.EncryptedSrtp)
					}
					kit.Text(c, msg, tokens.Body).TextColor(env.P.Text)
				})
			})
		}
		if it.e.RecordingStatus != domain.RecordingNone || it.e.RecordingPath != "" {
			fact(c, env, "recording", tr(loc, strDetailRecording), func() {
				if it.e.RecordingStatus == domain.RecordingFailed {
					kit.Text(c, tr(loc, strRecordingFailed), tokens.Body).TextColor(env.P.Danger)
					return
				}
				recPath := it.e.RecordingPath
				exists, known := d.recordingExists(recPath)
				if !known {
					kit.Text(c, loc.T(i18n.Loading), tokens.Body).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
					return
				}
				if !exists {
					kit.Text(c, tr(loc, strRecordingMissing), tokens.Body).TextColor(env.P.TextSecondary)
					return
				}
				ui.Column(c.Key("recording-body")).AlignItems(ui.Stretch).Gap(tokens.DialFieldGap).Children(func() {
					if it.e.RecordingDurationMs > 0 {
						kit.Text(c, present.FormatDuration(float64(it.e.RecordingDurationMs)/1000.0), tokens.Body).TextColor(env.P.Text)
					}
					ui.Row(c.Key("recording-actions")).Wrap().Gap(sp.GapSmall).Children(func() {
						if kit.Button(c, kit.ButtonProps{
							Key:     "recording-play",
							Label:   tr(loc, strRecordingPlay),
							Icon:    kit.IconPlay,
							Variant: kit.VariantOutline,
							Size:    kit.SizeSm,
						}).Clicked() {
							go func(path string) { _ = app.PlayRecording(path) }(recPath)
						}
						if kit.Button(c, kit.ButtonProps{
							Key:     "recording-reveal",
							Label:   tr(loc, strRecordingReveal),
							Icon:    kit.IconArrowUpRight,
							Variant: kit.VariantOutline,
							Size:    kit.SizeSm,
						}).Clicked() {
							go func(path string) { _ = app.RevealRecording(path) }(recPath)
						}
					})
				})
			})
		}
	})
}

// accountOf is the title of the account the call was made on: the saved account's own title while it exists, else the label the
// core recorded.
func (d *Dest) accountOf(f shell.Frame, it item) string {
	if id, ok := it.e.AccountUUID.Get(); ok {
		for _, pr := range f.Snap.State.Profiles {
			if pr.ID() == id {
				return present.Sanitize(pr.Settings.Title(), present.RemoteNameLimit)
			}
		}
	}
	return it.p.AccountLabel.UnwrapOr("")
}

func (d *Dest) actions(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, it item) {
	p := it.p
	reason := d.reason(f, loc, it.e)
	canCall := p.CanCallBack && reason.IsNone()
	// A held Enter or Space presses the focused button again at every repeat. After a delete the detail shows the next call with
	// the same button under the same focus, so a held key would delete call after call with no confirmation: a press counts once.
	repeat := d.held
	d.held = false
	sp := vm.Space(env)
	ui.Column(c.Key("actions")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		ui.Row(c.Key("buttons")).Wrap().Gap(sp.GapSmall).ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown && ev.Repeat && (ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace) {
				d.held = true
			}
		}).Children(func() {
			b := kit.Button(c, kit.ButtonProps{Key: "callback", Label: loc.T(i18n.CallBack), AccessLabel: loc.Tr(i18n.CallBackNamed, i18n.A("name", p.Title)), Icon: kit.IconPhone,
				Variant: kit.VariantSuccess, Disabled: !canCall})
			if b.Clicked() && !repeat {
				d.callBack(f, it.e)
			}
			if t, ok := p.CopyText.Get(); ok {
				if kit.Button(c, kit.ButtonProps{Key: "copy", Label: loc.T(i18n.CopyNumber), AccessLabel: loc.Tr(i18n.CopyNumberOf, i18n.A("name", p.Title)), Icon: kit.IconCopy,
					Variant: kit.VariantOutline}).Clicked() {
					d.pendingCopy = t
				}
			}
			if kit.Button(c, kit.ButtonProps{Key: "delete", Label: loc.T(i18n.Delete), AccessLabel: loc.Tr(i18n.DeleteCallFromHistory, i18n.A("name", p.Title)), Icon: kit.IconTrash2,
				Variant: kit.VariantDestructive, Disabled: d.deleting, Busy: d.deleting}).Clicked() && !repeat && !d.deleting {
				d.deleteOne(it.e.ID, f.Compact())
			}
		})
		switch {
		case !p.CanCallBack:
			kit.Text(c, tr(loc, strCallBackDisabled), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		case reason.IsSome():
			kit.Text(c, reason.UnwrapOr(""), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		}
	})
}

package contacts

import (
	"time"

	"github.com/egoist/mygo/ui"

	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// frame does what a frame owes to the keyboard and to the clock: it puts a number on the clipboard when a shortcut asked for it,
// lets a confirmation go after its time and keeps the availability up to date.
func (d *Dest) frame(c *ui.Context, loc i18n.Localizer) {
	d.ctx = c
	d.textFocus = c.FocusTakesText()
	now := c.Now()
	if d.pendingCopy != "" {
		c.WriteClipboard(d.pendingCopy)
		c.Announce(tr(loc, strCopyNotice))
		d.pendingCopy = ""
		d.notice, d.noticeUntil = loc.T(i18n.NumberCopied), time.Time{}
	}
	if d.notice != "" {
		if d.noticeUntil.IsZero() {
			d.noticeUntil = now.Add(noticeLife)
		}
		if !now.Before(d.noticeUntil) {
			d.notice, d.noticeUntil = "", time.Time{}
		} else {
			c.After(d.noticeUntil.Sub(now))
		}
	}
}

// detailVisible: the lines of a call are drawn where the user is looking: in the detail when there is one.
func (d *Dest) detailVisible(f shell.Frame) bool {
	if f.Compact() {
		return d.ShowsDetail()
	}
	return d.form != nil || d.selectedKnown()
}

func (d *Dest) selectedKnown() bool {
	_, ok := d.selectedContact()
	return ok
}

// ---- the list pane ----

// List builds the list pane: the header, the search, the notices and what the book is (a list, an empty state, a failure).
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.frame(c, loc)
	d.listFocus = false
	ui.Column(c.Key("contacts")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		// the title, the controls and the lines of feedback are above the rows, inside the list when there is one
		// (kit.RowListProps.Header: first in the Tab order, not scrolled), at the pane's own padding otherwise
		head := func(padX float32) {
			d.header(c, env, loc, f, padX)
			d.listFeedback(c, env, loc, f, padX)
		}
		d.body(c, env, loc, f, head)
	})
	d.focusSearch = false // asked while there was no field to take it: not for a later frame
	if !f.Compact() || !d.ShowsDetail() {
		d.dialogs(c, loc)
	}
}

// header is the title with the Add button, the import and export buttons and the search field.
func (d *Dest) header(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, padX float32) {
	idle := d.loaded && !d.busy && !d.picking
	sp := vm.Space(env)
	ui.Column(c.Key("header")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Padding(sp.Pad, padX, sp.GapSmall, padX).Children(func() {
		ui.Row(c.Key("title")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
			kit.Text(c, loc.T(i18n.TabContacts), tokens.PageTitle).Grow(1).MinWidth(0).SingleLine()
			if kit.Button(c, kit.ButtonProps{Key: "add", Label: loc.T(i18n.ContactAdd), AccessLabel: loc.T(i18n.ContactAdd), Icon: kit.IconPlus, Size: kit.SizeSm,
				Disabled: !idle || d.placing}).Clicked() {
				d.AddContact()
			}
		})
		narrow := f.Width < tokens.ListNarrowContacts
		files := func() {
			// a narrow list keeps the two file buttons to their icons (same names, with a tip) and puts them by the search field
			for _, b := range []struct {
				key, label string
				icon       *ui.SVG
				run        func()
			}{
				{"import", loc.T(i18n.ContactsImport), kit.IconUpload, func() { d.startImport(loc) }},
				{"export", loc.T(i18n.ContactsExport), kit.IconDownload, func() { d.startExport(loc) }},
			} {
				bp := kit.ButtonProps{Key: b.key, Label: b.label, Icon: b.icon, Variant: kit.VariantGhost, Size: kit.SizeSm, Disabled: !idle}
				if narrow {
					bp.Label, bp.AccessLabel, bp.Size, bp.Variant = "", b.label, kit.SizeIconSm, kit.VariantOutline
				}
				btn := kit.Button(c, bp)
				if narrow {
					kit.Tooltip(c, btn, kit.TooltipProps{Text: b.label})
				}
				if btn.Clicked() {
					b.run()
				}
			}
		}
		if !narrow {
			ui.Row(c.Key("files")).Wrap().AlignItems(ui.Center).Gap(sp.GapSmall).Children(files)
		}
		auto := d.focusSearch
		d.focusSearch = false
		shortcut := "Ctrl+F"
		if d.svc.OS() == kit.Darwin {
			shortcut = "Cmd+F"
		}
		resultsLabel := ""
		if d.query != "" && d.loaded {
			resultsLabel = loc.Tn(i18n.ContactsCount, uint64(len(d.rows)))
		}
		var sr kit.SearchFieldResult
		ui.Row(c.Key("search-row")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
			sr = kit.SearchField(c, kit.SearchFieldProps{Key: d.searchGen, Value: &d.query, Placeholder: loc.T(i18n.ContactsSearch), AccessLabel: loc.T(i18n.ContactsSearch),
				ClearLabel: uistr.T(loc, uistr.TransferClearSearch), Shortcut: shortcut, ResultsLabel: resultsLabel, AutoFocus: auto, Disabled: !d.loaded})
			if narrow {
				files()
			}
		})
		if sr.Changed {
			d.list = kit.RowListState{}
			d.sel, d.detailOpen = domain.None[ccontacts.Uuid](), false
			d.visible = pageSize
			d.search()
		}
	})
}

// listFeedback: the failure of the book, the confirmation of the last operation and, when no detail shows them, the lines of a call.
func (d *Dest) listFeedback(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, padX float32) {
	here := !d.detailVisible(f)
	if d.err == nil && d.notice == "" && !(here && d.hasCallLine()) {
		return
	}
	sp := vm.Space(env)
	ui.Column(c.Key("feedback")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Padding(0, padX, sp.GapSmall, padX).Children(func() {
		if d.err != nil {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "contacts-error", Severity: kit.NoticeError, Title: errText(loc, d.err),
				OnDismiss: func() { d.err = nil }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if d.notice != "" {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "contacts-notice", Severity: kit.NoticeInfo, Title: d.notice,
				OnDismiss: func() { d.notice, d.noticeUntil = "", time.Time{} }, DismissLabel: loc.T(i18n.Dismiss)})
		}
		if here {
			d.callLines(c, env, loc)
		}
	})
}

func (d *Dest) hasCallLine() bool { return d.callErr.IsSome() || d.callRefusal != "" }

// callLines are the refusal and the failure of the last call, each with its dismissal.
func (d *Dest) callLines(c *ui.Context, env theme.Env, loc i18n.Localizer) {
	if e, ok := d.callErr.Get(); ok {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "contacts-call-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300),
			OnDismiss: func() { d.callErr = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
	}
	if d.callRefusal != "" {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "contacts-call-refused", Severity: kit.NoticeWarning, Title: present.Sanitize(d.callRefusal, 300),
			OnDismiss: func() { d.callRefusal = "" }, DismissLabel: loc.T(i18n.Dismiss)})
	}
}

// body is the list, or why there is none.
func (d *Dest) body(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, head func(padX float32)) {
	sp := vm.Space(env)
	if !(d.loaded && d.total > 0) {
		head(sp.Pad)
	}
	switch {
	case !d.loaded && d.busy:
		ui.Column(c.Key("loading")).Padding(sp.Pad).Children(func() {
			kit.Text(c, loc.T(i18n.ContactsLoading), tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		})
	case !d.loaded:
		kit.EmptyState(c, kit.EmptyStateProps{Key: "failed", Icon: kit.IconTriangleAlert, Title: tr(loc, strRetryTitle), Body: loc.T(i18n.ContactsNotLoaded), Fill: true,
			Action: func() {
				if kit.Button(c, kit.ButtonProps{Key: "retry", Label: loc.T(i18n.TryAgain), Icon: kit.IconRefreshCw, Variant: kit.VariantOutline}).Clicked() {
					d.load(true)
				}
			}})
	case d.total == 0:
		idle := d.loaded && !d.busy && !d.picking
		kit.EmptyState(c, kit.EmptyStateProps{Key: "empty", Icon: kit.IconUsers, Title: loc.T(i18n.ContactsEmpty), Body: loc.T(i18n.ContactsCsvHint), Fill: true,
			Action: func() {
				ui.Row(c.Key("empty-actions")).Wrap().Justify(ui.Center).Gap(sp.GapSmall).Children(func() {
					if kit.Button(c, kit.ButtonProps{Key: "empty-add", Label: loc.T(i18n.ContactAdd), AccessLabel: loc.T(i18n.ContactAdd), Icon: kit.IconPlus,
						Disabled: !idle || d.placing}).Clicked() {
						d.AddContact()
					}
					if kit.Button(c, kit.ButtonProps{Key: "empty-import", Label: loc.T(i18n.ContactsImport), AccessLabel: loc.T(i18n.ContactsImport), Icon: kit.IconUpload,
						Variant: kit.VariantOutline, Disabled: !idle || d.placing}).Clicked() {
						d.startImport(loc)
					}
				})
			}})
	default:
		d.rowList(c, env, loc, f, head)
	}
}

func (d *Dest) rowList(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, head func(padX float32)) {
	sp := vm.Space(env)
	count := func() {
		ui.Column(c.Key("count")).AlignItems(ui.Stretch).Gap(tokens.CallGapTight).Padding(0, 0, sp.GapSmall, 0).Children(func() {
			kit.Text(c, loc.Tn(i18n.ContactsCount, uint64(len(d.rows))), tokens.FieldHelp).TextColor(env.P.TextSecondary).SingleLine().Role(ui.RoleStatus)
			if len(d.rows) > intents.MaxContactPresence && d.watching {
				kit.Text(c, loc.T(i18n.ContactsPresenceLimit), tokens.FieldHelp).TextColor(env.P.TextSecondary)
			}
		})
	}
	heads := d.headings()
	if id, ok := d.wantSel.Get(); ok {
		d.wantSel = domain.None[ccontacts.Uuid]()
		for i, ct := range d.rows {
			if ct.ID == id {
				d.visible = max(d.visible, (i/pageSize+1)*pageSize) // a saved contact is shown, whichever page it is on
				d.list.Choose(i)
				d.list.ScrollIntoView(i)
			}
		}
	}
	rows := d.rows[:min(len(d.rows), d.visible)]
	if d.wantListFocus { // only in a frame where the list is built: a request made while it is not would leak
		d.wantListFocus = false
		d.list.Focus(-1)
	}
	var pressed struct {
		ok bool
		c  ccontacts.Contact
	}
	var pickPressed struct {
		ok bool
		c  ccontacts.Contact
		a  vm.PickupAction
	}
	hoverCurrent := false
	ui.Column(c.Key("rows")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Padding(0, sp.Pad).
		ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerUp && ev.Button == 0 && !ev.Canceled {
				d.pointer = true
			}
		}).Children(func() {
		res := kit.RowList(c, kit.RowListProps{
			State: &d.list, Count: len(rows), ListLabel: loc.T(i18n.TabContacts), Empty: func() { // a search with no match keeps the list (and so the search field above it) where it is
				kit.EmptyState(c, kit.EmptyStateProps{Key: "no-match", Icon: kit.IconSearch, Title: loc.T(i18n.ContactsNoMatches), Fill: true})
			},
			Header: func() { // the rows' column pads the sides
				// ONE keyed block, so that lines that come and go (a notice) do not shift the list that follows it in the tree
				ui.Column(c.Key("list-head")).AlignItems(ui.Stretch).Children(func() {
					head(0)
					if len(rows) > 0 {
						count()
					}
				})
			},
			Key:   func(i int) any { return rows[i].ID },
			Label: func(i int) string { return rowName(loc, rows[i], d.statusText(loc, rows[i].ID)) },
			Row: func(r kit.RowListRow) {
				d.built++
				if d.rowSeen != nil {
					d.rowSeen(r.Index)
				}
				ct := rows[r.Index]
				if r.Current {
					d.listFocus = r.ListFocused
					hoverCurrent = hoverCurrent || r.Hovered
				}
				call, pick := d.contactRow(r, env, loc, f, ct, heads[r.Index])
				if call {
					pressed.ok, pressed.c = true, ct
				}
				if pick.Shown {
					pickPressed.ok, pickPressed.c, pickPressed.a = true, ct, pick
				}
			},
		})
		if res.Selected >= 0 && res.Selected < len(rows) {
			d.sel = domain.Some(rows[res.Selected].ID)
		}
		switch {
		case pickPressed.ok:
			d.pickup(f, pickPressed.c, pickPressed.a)
		case pressed.ok:
			d.call(f, pressed.c)
		case res.Activated >= 0 && res.Activated < len(rows):
			d.call(f, rows[res.Activated])
		case d.pointer && f.Compact() && d.sel.IsSome() && (res.Changed || hoverCurrent):
			d.detailOpen = true // a tap on a contact opens it, also the one already chosen (the keys only move)
		}
		// the keys that reach the last row shown (End, or the arrows down to it) show the next page (UI-186)
		if res.Changed && !d.pointer && res.Selected == len(rows)-1 && len(rows) < len(d.rows) {
			d.visible = min(d.visible+pageSize, len(d.rows))
		}
		d.pointer = false
	})
	d.showMore(c, env, loc, len(rows))
}

// showMore is the button that adds a page of contacts to the list while the search has more matches than the list shows.
func (d *Dest) showMore(c *ui.Context, env theme.Env, loc i18n.Localizer, shown int) {
	if shown >= len(d.rows) {
		return
	}
	sp := vm.Space(env)
	ui.Column(c.Key("more")).AlignItems(ui.Center).Padding(sp.GapSmall, sp.Pad, sp.Pad, sp.Pad).Children(func() {
		if kit.Button(c, kit.ButtonProps{Key: "show-more", Label: loc.T(i18n.ContactsShowMore), Variant: kit.VariantGhost, Size: kit.SizeSm}).Clicked() {
			d.visible = min(d.visible+pageSize, len(d.rows))
		}
	})
}

func (d *Dest) statusText(loc i18n.Localizer, id ccontacts.Uuid) string {
	_, label := d.status(loc, id)
	return label
}

// rowName is the accessible name of a row: "name, address, status".
func rowName(loc i18n.Localizer, c ccontacts.Contact, status string) string {
	name := present.Sanitize(c.Name, present.RemoteNameLimit)
	out := name + ", " + present.Sanitize(c.Address, 160)
	if status != "" {
		out += ", " + status
	}
	return out
}

// contactRow draws one contact, under the heading of its letter when it opens the group; it reports a press on the call button, and
// the pickup action when the user pressed it (a zero action otherwise). A ringing contact whose pickup conditions hold has the
// "Pick up" button under the row, always visible: it is what the user came for.
func (d *Dest) contactRow(r kit.RowListRow, env theme.Env, loc i18n.Localizer, f shell.Frame, ct ccontacts.Contact, heading string) (call bool, pick vm.PickupAction) {
	st, label := d.status(loc, ct.ID)
	name := present.Sanitize(ct.Name, present.RemoteNameLimit)
	addr := present.Sanitize(ct.Address, 160)
	act := d.pickupOf(f, ct)
	sp := vm.Space(env)
	rowPadX, rowGap := tokens.RowPadX, tokens.RowGap
	if env.Compact {
		rowPadX, rowGap = tokens.CompactRowPadX, tokens.CompactRowGap
	}
	// the list draws its scroll bar over the right edge of the rows: the row keeps out of that gutter, so its call button is not under it
	ui.Column(r.C.Key("group")).AlignItems(ui.Stretch).Padding(0, tokens.ScrollbarGutter, 0, 0).Children(func() {
		if heading != "" {
			kit.Text(r.C, heading, tokens.FieldLabel).TextColor(env.P.TextSecondary).SingleLine().Padding(sp.GapSmall, rowPadX, 0, rowPadX)
		}
		cr := kit.ContactRow(r.C, kit.ContactRowProps{
			Name: name, Address: addr, Status: st, StatusLabel: label, AccessLabel: rowName(loc, ct, label),
			CanCall: true, CallLabel: loc.Tr(i18n.ContactDialNamed, i18n.A("name", name)), Reveal: f.Compact(), List: &r, Key: "row",
		})
		call = cr.Call
		if act.Shown {
			// under the name, in line with it (the avatar and the gaps of the row are to its left)
			ui.Row(r.C.Key("pickup-row")).AlignItems(ui.Center).Padding(0, rowPadX, sp.GapSmall, rowPadX+tokens.AvatarMedium+rowGap).Children(func() {
				b := kit.Button(r.C, kit.ButtonProps{Key: "pickup", Label: loc.P(i18n.PickupAction), AccessLabel: loc.P(i18n.PickupActionNamed, i18n.A("name", name)),
					Icon: kit.IconPhoneIncoming, Variant: kit.VariantSuccess, Size: kit.SizeSm, Disabled: d.placing || d.busy}).TabStop(r.Current)
				if b.Clicked() {
					pick = act
				}
			})
		}
	})
	return call, pick
}

// ---- dialogs ----

// dialogs: the confirmation of a deletion and the question asked before changes of the form are thrown away.
func (d *Dest) dialogs(c *ui.Context, loc i18n.Localizer) {
	name := present.Sanitize(d.delTarget.Name, present.RemoteNameLimit)
	delWas := d.delWasOpen
	kit.Dialog(c, kit.DialogProps{
		Open: &d.delOpen, Key: "contact-delete", Variant: kit.DialogSmall, Title: loc.Tr(i18n.ContactDeleteConfirm, i18n.A("name", name)),
		Description: present.Sanitize(d.delTarget.Address, 160),
		Actions: func() {
			if kit.Button(c, kit.ButtonProps{Key: "delete-cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
				d.delOpen = false
			}
			if kit.Button(c, kit.ButtonProps{Key: "delete-confirm", Label: loc.T(i18n.Delete), Variant: kit.VariantDanger, Disabled: d.busy}).Clicked() {
				d.confirmDelete(loc)
			}
		},
	})
	if delWas && !d.delOpen {
		// the question closed: with the Delete key the keyboard goes back to the list it came from, on the row that is chosen; with
		// the Delete button it goes back to that button when the contact is still there (otherwise confirmDelete asked for the list)
		if !d.delByButton {
			d.wantListFocus = true
		} else if d.selectedKnown() {
			d.refocusDelete = true
		}
	}
	d.delWasOpen = d.delOpen
	if d.form != nil {
		// while a call rings the question is held back (its card is never covered); it shows when the call is answered or over
		f := d.svc.Frame()
		ringing := vm.Ringing(f.Snap.State, f.Snap.Handoff)
		open := d.form.discard && !ringing
		r := kit.Dialog(c, kit.DialogProps{
			Open: &open, Key: "contact-discard", Variant: kit.DialogSmall, Title: tr(loc, strDiscardTitle), Description: tr(loc, strDiscardBody),
			Actions: func() {
				if kit.Button(c, kit.ButtonProps{Key: "discard-keep", Label: tr(loc, strKeepEditing), Variant: kit.VariantOutline, StrongFocus: true}).AutoFocus().Clicked() {
					d.keepEditing()
				}
				if kit.Button(c, kit.ButtonProps{Key: "discard-confirm", Label: tr(loc, strDiscard), Variant: kit.VariantDanger}).Clicked() {
					d.discardForm()
				}
			},
		})
		if r.Closed != kit.CloseNone && d.form != nil && d.form.discard && !ringing {
			d.keepEditing() // Escape or a press outside: the form stays
		}
	}
}

// ---- the detail pane ----

// Detail builds the detail pane: the form when one is open, else the selected contact (in the compact layout it is the whole
// screen of the contact or of the form).
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.frame(c, loc)
	if f.Compact() {
		// the list is not built beside the detail: what it last saw of the keyboard and of the pointer is gone
		d.listFocus, d.pointer = false, false
	}
	switch {
	case d.form != nil:
		d.formView(c, env, loc, f)
	case d.selectedKnown():
		d.detailView(c, env, loc, f)
	default:
		if f.Compact() {
			d.detailOpen = false // the contact is gone (deleted, or the search changed): back to the list
			return
		}
		if d.total > 0 {
			kit.EmptyState(c, kit.EmptyStateProps{Key: "select", Icon: kit.IconUsers, Title: tr(loc, strSelectContact), Fill: true})
		}
	}
	if f.Compact() && d.ShowsDetail() {
		d.dialogs(c, loc)
	}
}

func (d *Dest) detailView(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	ct, _ := d.selectedContact()
	name := present.Sanitize(ct.Name, present.RemoteNameLimit)
	addr := present.Sanitize(ct.Address, 160)
	st, label := d.status(loc, ct.ID)
	sp := vm.Space(env)
	kit.ScrollArea(c, kit.ScrollProps{}, func() {
		w := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
		ui.Column(c.Key("detail")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(w).MaxWidth(f.Width).Padding(sp.Pad).Gap(sp.Gap).Children(func() {
			if f.Compact() {
				if kit.Button(c, kit.ButtonProps{Key: "back", Label: loc.T(i18n.TabContacts), AccessLabel: tr(loc, strBack), Icon: kit.IconChevronLeft,
					Variant: kit.VariantGhost, Size: kit.SizeSm}).AlignSelf(ui.Start).Clicked() {
					d.detailOpen = false
				}
			}
			if d.notice != "" {
				kit.ErrorNotice(c, kit.NoticeProps{Key: "contacts-notice", Severity: kit.NoticeInfo, Title: d.notice})
			}
			d.callLines(c, env, loc)
			ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(sp.Gap).Children(func() {
				kit.Avatar(c, kit.AvatarProps{Key: "avatar", Name: name, Size: tokens.AvatarLarge, Tone: kit.ToneAuto, Presence: st})
				ui.Column(c.Key("who")).Grow(1).MinWidth(0).Gap(tokens.CallGapTight).Children(func() {
					kit.Text(c, name, tokens.CallerName).SingleLine().TextColor(env.P.Text)
					if label != "" {
						// The avatar already carries the status dot; the text alone names it here.
						ui.Row(c.Key("presence")).AlignItems(ui.Center).Children(func() {
							kit.Text(c, label, tokens.CallState).TextColor(kit.PresenceStatusColor(env, st)).SingleLine()
						})
					}
				})
			})
			ui.Column(c.Key("facts")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				fact(c, env, "address", loc.T(i18n.ContactAddress), func() {
					ui.Row(c.Key("address-row")).AlignItems(ui.Center).Gap(sp.GapSmall).Children(func() {
						kit.Text(c, addr, tokens.CallerNumber).TruncateMiddle().SingleLine().Grow(1).MinWidth(0).Selectable()
						if kit.CopyButton(c, kit.CopyButtonProps{Key: "copy-address", Label: loc.Tr(i18n.ContactCopyNamed, i18n.A("name", name)), CopiedLabel: loc.T(i18n.NumberCopied)}) {
							c.WriteClipboard(ct.Address)
						}
					})
				})
				if ct.Email != "" {
					fact(c, env, "email", tr(loc, strEmail), func() { kit.Text(c, present.Sanitize(ct.Email, 320), tokens.Body).TextColor(env.P.Text).Selectable() })
				}
				if ct.Notes != "" {
					fact(c, env, "notes", tr(loc, strNotes), func() { kit.Text(c, present.Sanitize(ct.Notes, 4096), tokens.Body).TextColor(env.P.Text).Selectable() })
				}
			})
			reason := d.reason(f, loc, ct.Address)
			ui.Column(c.Key("actions")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				ui.Row(c.Key("buttons")).Wrap().Gap(sp.GapSmall).Children(func() {
					if kit.Button(c, kit.ButtonProps{Key: "call", Label: loc.T(i18n.ContactDial), AccessLabel: loc.Tr(i18n.ContactDialNamed, i18n.A("name", name)), Icon: kit.IconPhone,
						Variant: kit.VariantSuccess, Disabled: reason.IsSome() || d.busy}).Clicked() {
						d.call(f, ct)
					}
					if kit.Button(c, kit.ButtonProps{Key: "edit", Label: loc.T(i18n.ContactEditAction), AccessLabel: loc.Tr(i18n.ContactEditNamed, i18n.A("name", name)), Icon: kit.IconPencil,
						Variant: kit.VariantOutline, Disabled: d.busy}).Clicked() {
						d.openForm(domain.Some(ct))
					}
					del := kit.Button(c, kit.ButtonProps{Key: "delete", Label: loc.T(i18n.Delete), AccessLabel: loc.Tr(i18n.ContactDeleteNamed, i18n.A("name", name)), Icon: kit.IconTrash2,
						Variant: kit.VariantDestructive, Disabled: d.busy})
					if d.refocusDelete { // built in this frame: the button certainly exists
						d.refocusDelete = false
						del.Focus()
					}
					if del.Clicked() {
						d.askDelete(ct, true)
					}
				})
				if r, ok := reason.Get(); ok {
					kit.Text(c, r, tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
				}
			})
		})
	}).Grow(1).MinHeight(0)
}

// fact is one labelled line of the detail.
func fact(c *ui.Context, env theme.Env, key, label string, value func()) {
	ui.Column(c.Key(key)).AlignItems(ui.Stretch).Gap(tokens.CallGapTight).Children(func() {
		kit.Text(c, label, tokens.FieldHelp).TextColor(env.P.TextSecondary)
		value()
	})
}

// ---- the form ----

func (d *Dest) formView(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	fm := d.form
	fm.check()
	title := tr(loc, strFormAddTitle)
	if fm.id.IsSome() {
		title = tr(loc, strFormEditTitle)
	}
	auto := fm.focus == 1
	sp := vm.Space(env)
	kit.ScrollArea(c, kit.ScrollProps{}, func() {
		w := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
		ui.Column(c.Key("form")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(w).MaxWidth(f.Width).Padding(sp.Pad).Gap(sp.Gap).Role(ui.RoleGroup).Label(title).Children(func() {
			kit.Text(c, title, tokens.PageTitle).SingleLine()
			kit.Text(c, loc.T(i18n.ContactRequiredHint), tokens.FieldHelp).TextColor(env.P.TextSecondary)
			if e := fm.generalErr(); e != nil {
				kit.ErrorNotice(c, kit.NoticeProps{Key: "form-error", Severity: kit.NoticeError, Title: errText(loc, e), OnDismiss: func() { fm.saveErr = nil }, DismissLabel: loc.T(i18n.Dismiss)})
			}
			submit := false
			submit = d.field(c, env, loc, fm, fName, loc.T(i18n.ContactName), true, &fm.cur.Name, false, auto) || submit
			submit = d.field(c, env, loc, fm, fAddress, loc.T(i18n.ContactAddress), true, &fm.cur.Address, false, false) || submit
			submit = d.field(c, env, loc, fm, fEmail, loc.T(i18n.ContactEmail), false, &fm.cur.Email, false, false) || submit
			d.field(c, env, loc, fm, fNotes, loc.T(i18n.ContactNotes), false, &fm.cur.Notes, true, false)
			can := fm.canSave()
			ui.Column(c.Key("form-actions")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				ui.Row(c.Key("buttons")).Wrap().Gap(sp.GapSmall).Justify(ui.End).Children(func() {
					if kit.Button(c, kit.ButtonProps{Key: "cancel", Label: loc.T(i18n.Cancel), Variant: kit.VariantOutline, Disabled: d.busy}).Clicked() {
						d.closeForm()
					}
					label := loc.T(i18n.Save)
					if d.busy {
						label = loc.T(i18n.Saving)
					}
					if kit.Button(c, kit.ButtonProps{Key: "save", Label: label, Disabled: !can || d.busy, Busy: d.busy}).Clicked() {
						d.save(loc)
					}
				})
				if !can {
					msg := tr(loc, strFixFields)
					if fm.cur.Name == "" || fm.cur.Address == "" {
						msg = tr(loc, strSaveDisabledName)
					}
					kit.Text(c, msg, tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
				}
			})
			if submit && can {
				d.save(loc)
			}
		})
	}).Grow(1).MinHeight(0)
	fm.focus = 2
}

// field is one labelled input of the form with the line that says what is wrong with it. It reports Enter in a one-line field.
func (d *Dest) field(c *ui.Context, env theme.Env, loc i18n.Localizer, fm *form, i int, label string, required bool, val *string, multi, auto bool) (submitted bool) {
	err := fm.shown(i)
	shown := label
	if required {
		shown = tr(loc, strRequiredMark, i18n.A("label", label))
	}
	errMsg := ""
	if err != nil {
		errMsg = errText(loc, err)
	}
	keys := [numFields]string{"name", "address", "email", "notes"}
	el := kit.FormField(c, kit.FormFieldProps{
		Key:          "f-" + keys[i],
		Label:        label,
		LabelText:    shown,
		Required:     required,
		RequiredText: tr(loc, strRequired),
		Error:        errMsg,
		Gap:          tokens.CallGapSmall,
		Control: func(accessLabel string, invalid bool) ui.Element {
			if multi {
				return kit.TextArea(c, kit.TextAreaProps{Key: "input", Value: val, AccessLabel: accessLabel, Invalid: invalid, MinHeight: tokens.NotesFieldMinHeight})
			}
			in := kit.Input(c, kit.InputProps{Key: "input", Value: val, AccessLabel: accessLabel, Invalid: invalid, AutoFocus: auto, NoSuggestions: true})
			submitted = in.Submitted()
			return in
		},
	})
	if el.Changed() {
		fm.touched[i] = true
		fm.saveErr = nil
	}
	return submitted
}

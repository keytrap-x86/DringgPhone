// Package dial is the Dial destination of the main window: the dial field with its suggestions, the account the call leaves
// from, the keypad (tones while a call is on the speaker, digits otherwise), the Call button with the reason it is disabled,
// and the inline error of a call that was refused.
//
// The draft belongs to this package (view state, UI goroutine): the core's DialPadModel is owned by the CALL lane and cannot be
// touched from the UI, so the draft is edited here with the same rules the model uses (present.SanitiseChange for a paste,
// present.CallDisabledReason, the DTMF target of the focused call) and the call is placed with the core's named intent
// PlaceCall, which also refuses while an account change is in flight. Nothing here blocks: a call, a tone and the suggestions go
// through the core's lanes and come back through callbacks.
package dial

import (
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/vm"
)

// maxSuggestions is how many suggestions are asked for (the Call row is one more of the field's rows).
const maxSuggestions = tokens.SuggestionMaxRows - 1

// suggestDelay is the debounce of the suggestion query: a text typed faster than this is asked for once.
const suggestDelay = tokens.MotionDuration

// Dest is the Dial destination.
type Dest struct {
	svc shell.Services
	src shell.SuggestionSource

	// the draft
	text    string
	account domain.Option[domain.UUID]
	placing bool
	err     domain.Option[domain.PresentableError]
	sent    string
	// view state of the controls
	acctSel   int
	acctValue string
	modeSel   int
	hi        int
	flash     kit.KeyFlash
	flashKey  string
	// the field takes the focus when it is built again (a new generation remounts it, AutoFocus then focuses it)
	focusGen int
	// the suggestions: the answer for itemsFor, the text asked, when the next query may start
	items    []shell.Suggestion
	itemsFor string
	asked    string
	due      time.Time
	typedAt  string
}

// New builds the destination over the window's services and a suggestion source.
func New(svc shell.Services, src shell.SuggestionSource) *Dest {
	return &Dest{svc: svc, src: src, hi: -1}
}

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestDial }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.TabDial) }

// Entered asks the field for the focus (docs/ui-spec.md 7.2: the field is the focus stop of the destination).
func (d *Dest) Entered(shell.Frame) { d.focusGen++ }

// Left implements shell.Destination.
func (d *Dest) Left() {}

// Observe forgets the tones sent when no call is on the speaker any more.
func (d *Dest) Observe(f shell.Frame) {
	if !d.svc.PadSendsTones() {
		d.sent = ""
	}
}

// ShowsDetail: the compact layout has one pane, which holds everything.
func (d *Dest) ShowsDetail() bool { return false }

// Back implements shell.Destination.
func (d *Dest) Back() bool { return false }

// Escape: the field closes its suggestions and clears itself on its own.
func (d *Dest) Escape() bool { return false }

// Shortcuts: Mod+L and the typed keys are the window's.
func (d *Dest) Shortcuts(kit.OS, i18n.Localizer) []shell.Shortcut { return nil }

// Prefill puts a destination into the field (a call link). It never dials: the user always presses Call. The text is
// untrusted, so it is sanitised like a paste.
func (d *Dest) Prefill(text string) {
	d.text = present.SanitisePaste(text)
	d.err = domain.None[domain.PresentableError]()
	d.items, d.itemsFor, d.asked = nil, "", ""
}

// FocusField makes the field take the focus (Mod+L).
func (d *Dest) FocusField() { d.focusGen++ }

// Text is the draft in the field.
func (d *Dest) Text() string { return d.text }

// Typed receives a digit, "*", "#", "+" or a letter typed with no text control focused: a digit, "*" or "#" goes as a tone to the call on the speaker when
// the pad is in tones mode, anything else is inserted in the field, which takes the focus (UI-079).
func (d *Dest) Typed(f shell.Frame, r rune) bool {
	if (r >= '0' && r <= '9' || r == '*' || r == '#') && d.svc.PadSendsTones() {
		d.pressKey(f, r)
		return true
	}
	d.text += string(r)
	d.err = domain.None[domain.PresentableError]()
	d.focusGen++
	d.flashKey = string(r)
	return true
}

// pressKey is a pad key: a tone to the call on the speaker while the pad sends tones, a digit appended to the draft otherwise.
func (d *Dest) pressKey(f shell.Frame, r rune) {
	if d.svc.PadSendsTones() {
		if t, ok := present.DTMFTarget(f.Snap.State.AudioFocusCall()).Get(); ok && present.IsDTMFCharacter(r) {
			d.sent += string(r)
			d.svc.SendTones(t, string(r))
		}
		return
	}
	d.sent = ""
	d.text += string(r)
	d.err = domain.None[domain.PresentableError]()
}

// reason is why Call is disabled for a destination text, absent when it can be placed.
func (d *Dest) reason(f shell.Frame, loc i18n.Localizer, text string) domain.Option[string] {
	s := f.Snap.State
	return present.CallDisabledReason(loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, text, d.placing, len(s.LiveCalls()))
}

// place places a call to dest, once (a second press while one is being placed does nothing), through the CALL lane.
func (d *Dest) place(f shell.Frame, loc i18n.Localizer, dest string) {
	if d.placing || d.reason(f, loc, dest).IsSome() {
		return
	}
	d.placing = true
	d.err = domain.None[domain.PresentableError]()
	d.svc.PlaceCall(present.Destination(dest), d.account, func(_ domain.CallID, err error) {
		d.placing = false
		if err != nil {
			p, ok := intents.Presentable(err)
			if !ok {
				p = domain.NewPresentableError(loc.T(i18n.ActionPlaceCall), err.Error())
			}
			d.err = domain.Some(p)
			return
		}
		d.text, d.items, d.itemsFor, d.asked, d.sent = "", nil, "", "", ""
		d.svc.Go(shell.DestCalls)
	})
}

// noAccount: no saved account and the engine is up or on its way, so the dial pad would only say "add an account first".
func noAccount(f shell.Frame) bool {
	s := f.Snap.State
	return len(s.Profiles) == 0 && (s.Engine.Kind == state.EngineStarting || s.Engine.Kind == state.EngineRunning)
}

// List builds the list pane: in the compact layout the whole destination, otherwise the field and its suggestions.
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if noAccount(f) {
		d.emptyState(c, loc)
		return
	}
	if f.Compact() {
		d.compact(c, env, loc, f)
		return
	}
	d.scroll(c, f, func(w float32) {
		d.field(c, env, loc, f, w)
	})
}

// Detail builds the detail pane of the medium and wide layouts: the account, the keypad and the Call button.
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if f.Compact() || noAccount(f) {
		return
	}
	d.scroll(c, f, func(w float32) {
		// the column is as wide as the keypad: the Call button lines up with it
		kw, _ := kit.KeySizeFor(f.Layout.Width).Dimensions()
		gap := tokens.KeyGap
		if kit.KeySizeFor(f.Layout.Width) == kit.KeyWide {
			gap = tokens.KeyGapWide
		}
		pad := 3*kw + 2*gap
		ui.Column(c.Key("pad-column")).AlignSelf(ui.Center).Width(min(w, pad)).AlignItems(ui.Stretch).Gap(vm.Gap).Children(func() {
			d.selector(c, env, loc, f)
			d.pad(c, env, loc, f, w)
			d.callArea(c, env, loc, f)
		})
	})
}

// scroll is the scrolling column of a pane, padded and centred at the card width.
func (d *Dest) scroll(c *ui.Context, f shell.Frame, body func(width float32)) {
	inner := min(f.Width, vm.CardMaxWidth+2*vm.Pad) - 2*vm.Pad
	kit.ScrollArea(c, kit.ScrollProps{}, func() {
		ui.Column(c.Key("dial")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(inner + 2*vm.Pad).MaxWidth(f.Width).Padding(vm.Pad).Gap(vm.Gap).Children(func() {
			body(inner)
		})
	}).Grow(1).MinHeight(0)
}

func (d *Dest) compact(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.scroll(c, f, func(w float32) {
		d.selector(c, env, loc, f)
		open := d.field(c, env, loc, f, w)
		if !open {
			d.pad(c, env, loc, f, w)
		}
		d.callArea(c, env, loc, f)
	})
}

func (d *Dest) emptyState(c *ui.Context, loc i18n.Localizer) {
	kit.EmptyState(c, kit.EmptyStateProps{
		Key: "dial-empty", Icon: kit.IconUserRoundX, Title: uistr.T(loc, uistr.ChipNoAccount), Body: loc.T(i18n.AddSipAccountHint), Fill: true,
		Action: func() {
			if kit.Button(c, kit.ButtonProps{Key: "add-account", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus}).Clicked() {
				var n present.Navigation
				d.svc.OpenSettings(n.RequestAddAccount())
			}
		},
	})
}

// field draws the dial field with its suggestions and reports whether the suggestions are open.
func (d *Dest) field(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) (open bool) {
	d.query(c, f)
	var sug []kit.Suggestion
	if d.text != "" && d.itemsFor == d.text {
		for _, it := range d.items {
			group := loc.T(i18n.TabContacts)
			if it.Kind == shell.SuggestRecent {
				group = uistr.T(loc, uistr.DialSuggestRecent)
			}
			sug = append(sug, kit.Suggestion{Group: group, Name: it.Name, Address: it.Address, Status: it.Presence, Hint: it.Hint, Fill: it.Address})
		}
	}
	p := kit.DialFieldProps{
		Key: d.focusGen, Value: &d.text, Placeholder: uistr.T(loc, uistr.DialPlaceholder), AccessLabel: uistr.T(loc, uistr.DialPlaceholder),
		BackspaceLabel: loc.T(i18n.DeleteLastCharacter), Sanitise: present.SanitiseChange, Suggestions: sug, ListLabel: uistr.T(loc, uistr.DialSuggestionsLabel),
		Inline: true, Highlight: &d.hi, Width: width, AutoFocus: true, Invalid: d.err.IsSome(),
	}
	if d.text != "" {
		p.CallLabel = uistr.T(loc, uistr.DialSuggestCall, i18n.A("text", d.text))
		p.CallHint = uistr.T(loc, uistr.KeyCapEnter)
	}
	r := kit.DialField(c, p)
	if r.Changed {
		d.err = domain.None[domain.PresentableError]()
		d.due = c.Now().Add(suggestDelay)
		d.sent = ""
	}
	switch {
	case r.Accept >= 0 && r.Accept < len(d.items):
		d.place(f, loc, d.items[r.Accept].Address)
	case r.Submit:
		d.place(f, loc, d.text)
	}
	return r.Open
}

// query asks for the suggestions of the typed text once the typing paused (the debounce), and keeps only the answer that is
// still about the text in the field.
func (d *Dest) query(c *ui.Context, f shell.Frame) {
	if d.text == "" {
		d.items, d.itemsFor, d.asked = nil, "", ""
		return
	}
	if d.text == d.itemsFor || d.text == d.asked {
		return
	}
	if now := c.Now(); now.Before(d.due) {
		c.After(d.due.Sub(now))
		return
	}
	d.asked = d.text
	d.src.Query(d.text, maxSuggestions, func(text string, items []shell.Suggestion) {
		if text == d.text {
			d.items, d.itemsFor = items, text
		}
	})
}

// selector is the account the call leaves from: a caption with one account, a choice with several.
func (d *Dest) selector(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	dialable := f.Snap.State.DialableProfiles()
	switch {
	case len(dialable) == 1:
		kit.Text(c, loc.Tr(i18n.CallingFrom, i18n.A("account", present.Sanitize(dialable[0].Settings.Title(), present.RemoteNameLimit))), tokens.FieldHelp).
			TextColor(env.P.TextSecondary).SingleLine()
	case len(dialable) > 1:
		d.acctSel = 0
		for i, p := range dialable {
			if d.account == domain.Some(p.ID()) {
				d.acctSel = i
			}
		}
		ui.Column(c.Key("account")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
			kit.Text(c, loc.T(i18n.CallFrom), tokens.FieldLabel)
			if len(dialable) <= 3 {
				var opts []kit.SegmentedOption
				for _, p := range dialable {
					opts = append(opts, kit.SegmentedOption{Label: present.Sanitize(p.Settings.Title(), 24)})
				}
				if kit.Segmented(c, kit.SegmentedProps{Key: "from", Options: opts, Selected: &d.acctSel, AccessLabel: loc.T(i18n.CallFromAccount), Fill: true}).Changed {
					d.account = domain.Some(dialable[d.acctSel].ID())
				}
				return
			}
			var opts []kit.SelectOption
			for _, p := range dialable {
				opts = append(opts, kit.SelectOption{Value: p.ID().String(), Label: present.Sanitize(p.Settings.Title(), present.RemoteNameLimit)})
			}
			d.acctValue = dialable[d.acctSel].ID().String()
			if kit.Select(c, kit.SelectProps{Key: "from", Value: &d.acctValue, Options: opts, AccessLabel: loc.T(i18n.CallFromAccount)}).Changed() {
				for _, p := range dialable {
					if p.ID().String() == d.acctValue {
						d.account = domain.Some(p.ID())
					}
				}
			}
		})
	}
}

// pad is the keypad, with the choice of what its keys do while a call is on the speaker (UI-076..078).
func (d *Dest) pad(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) {
	onSpeaker := present.DTMFTarget(f.Snap.State.AudioFocusCall()).IsSome()
	if d.flashKey != "" {
		d.flash.Trigger(c.Now(), d.flashKey)
		d.flashKey = ""
	}
	ui.Column(c.Key("pad")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		if onSpeaker {
			d.modeSel = int(d.svc.PadMode())
			ui.Column(c.Key("mode")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
				kit.Text(c, loc.T(i18n.PadKeysDo), tokens.FieldLabel)
				if kit.Segmented(c, kit.SegmentedProps{Key: "padmode", Selected: &d.modeSel, AccessLabel: loc.T(i18n.PadKeysDo), Fill: true,
					Options: []kit.SegmentedOption{{Label: loc.T(i18n.SendTones)}, {Label: loc.T(i18n.DialNewCall)}}}).Changed {
					d.svc.SetPadMode(intents.PadMode(d.modeSel))
				}
				if d.svc.PadSendsTones() {
					text := loc.T(i18n.KeysSentAsTones)
					if d.sent != "" {
						text = loc.Tr(i18n.KeysSentAsTonesList, i18n.A("tones", d.sent))
					}
					kit.Text(c, text, tokens.FieldHelp).TextColor(env.P.TextSecondary)
				}
			})
		}
		keys := make([]kit.KeyDef, 0, len(present.Keys))
		for _, k := range present.Keys {
			def := kit.KeyDef{Value: string(k.Digit), Digit: string(k.Digit), Letters: k.Letters, AccessLabel: present.AccessibilityLabel(loc, k.Digit, k.Letters)}
			if k.Digit == '0' {
				def.LongValue = "+" // the standard phone gesture: hold 0 for + (the keyboard types + in the field)
			}
			keys = append(keys, def)
		}
		ui.Row(c.Key("keys")).AlignSelf(ui.Center).Children(func() {
			r := kit.Keypad(c, kit.KeypadProps{Key: "keypad", Keys: keys, Size: kit.KeySizeFor(f.Layout.Width), Flash: &d.flash, AccessLabel: loc.T(i18n.DialPad)})
			if r.Pressed {
				for _, ch := range r.Value {
					d.pressKey(f, ch)
				}
			}
		})
	})
}

// callArea is the Call button, the reason it is disabled and the inline error of a refused call.
func (d *Dest) callArea(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	reason := d.reason(f, loc, d.text)
	ui.Column(c.Key("call-area")).AlignItems(ui.Stretch).Gap(vm.GapSmall).Children(func() {
		b := kit.Button(c, kit.ButtonProps{Key: "call", Label: loc.T(i18n.Call), Icon: kit.IconPhone, Variant: kit.VariantSuccess, Size: kit.SizeCall,
			Disabled: reason.IsSome()}).AlignSelf(ui.Stretch)
		if b.Clicked() {
			d.place(f, loc, d.text)
		}
		if r, ok := reason.Get(); ok {
			kit.Text(c, r, tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		}
		if e, ok := d.err.Get(); ok {
			kit.ErrorNotice(c, kit.NoticeProps{Key: "dial-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300),
				OnDismiss: func() { d.err = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
		}
	})
}

var _ shell.Destination = (*Dest)(nil)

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
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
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

// placeholderMin is the field width from which the full placeholder fits.
const placeholderMin = 340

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
	err     domain.Option[domain.PresentableError]
	sent    string
	// view state of the controls
	acctSel   int
	acctValue string
	// acctOpen is the open flag of the account list (a ringing call shuts it: see the select below).
	acctOpen bool
	modeSel  int
	hi       int
	flash    kit.KeyFlash
	flashKey string
	// wantFocus asks the dial input to take focus once (launch, Entered, Mod+L, Typed)
	// without remounting the DialField subtree or stealing focus on breakpoint resizes.
	wantFocus   bool
	inputHandle ui.Handle
	// the suggestions: the answer for itemsFor, the text asked, when the next query may start
	items    []shell.Suggestion
	itemsFor string
	asked    string
	due      time.Time
	typedAt  string
	// heard is the draft as of the last key tone decision: the field compares the draft with it to tell one typed key from a paste
	heard string
	// the recent calls of the list pane (medium and wide layouts): the answer of the source, whether one came yet
	recents      []shell.Recent
	recentsReady bool
	// recentsAsked: the first request was made (Observe does it for the destination that is current at launch, which is never
	// Entered); endedSeen is how many ended calls the last snapshot had and historySeen its history revision: a new ended call
	// or a change of the history (the core wrote the call that ended) refreshes the recents
	recentsAsked bool
	endedSeen    int
	historySeen  uint64
	// told is the account the core was last told the view selected (SetDialAccount), edge-triggered; toldSet is false before the first.
	told domain.Option[domain.UUID]
	// padShown: the user asked for the keypad in a pane too short for it (see keysHidden)
	padShown bool
	toldSet  bool

	// what the last frames measured (the compact pane decides whether the keys fit from these): the height of the scrolling body's
	// viewport, the top of its content, how far below that top the keys (or the button that stands for them) begin, and the height of
	// the keys by size class, kept while they are hidden. The distance is the same whichever of the two is drawn: it is read from the
	// element that is there, in one layout, so it needs no care about which frame laid out what.
	viewH, colY, above float32
	keysH              map[kit.KeySize]float32
	keysScale          float32
	keysCompact        bool
	lastKeySize        kit.KeySize
	hasLastKeySize     bool
	// noFit: the keys do not fit the body, so the footer carries the toggle.
	noFit bool
}

// maxDraft is the longest draft, in characters: the field, the pad and the typed keys all pass through accept.
const maxDraft = 256

// accept is what every way of changing the draft goes through: a change that inserts several characters is a paste and is
// sanitised, then the draft is capped at maxDraft characters.
func accept(old, new string) string {
	out := present.SanitiseChange(old, new)
	out = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, out)
	if r := []rune(out); len(r) > maxDraft {
		out = string(r[:maxDraft])
	}
	return out
}

// New builds the destination over the window's services and a suggestion source.
func New(svc shell.Services, src shell.SuggestionSource) *Dest {
	return &Dest{svc: svc, src: src, hi: -1, wantFocus: true}
}

// ID implements shell.Destination.
func (d *Dest) ID() shell.DestID { return shell.DestDial }

// Title implements shell.Destination.
func (d *Dest) Title(loc i18n.Localizer) string { return loc.T(i18n.TabDial) }

// Entered asks the field for the focus (docs/ui-spec.md 7.2: the field is the focus stop of the destination) and refreshes the recent
// calls of the list pane.
func (d *Dest) Entered(f shell.Frame) {
	d.wantFocus = true
	d.historySeen = f.Snap.State.HistoryRevision
	d.loadRecents()
}

// loadRecents asks the source for the last calls, when it has them (shell.RecentSource); the answer arrives on the UI goroutine.
func (d *Dest) loadRecents() {
	d.recentsAsked = true
	rs, ok := d.src.(shell.RecentSource)
	if !ok {
		d.recentsReady = true // nothing will come: the pane says so
		return
	}
	rs.Recents(recentRows, func(items []shell.Recent) {
		d.recents, d.recentsReady = items, true
	})
}

// recentRows is how many recent calls the list pane shows.
const recentRows = 12

// Left implements shell.Destination.
func (d *Dest) Left() {}

// Observe forgets the tones sent when no call is on the speaker any more, asks for the recent calls the first time (Dial is the
// destination of the launch: Entered is never called for it) and again when a call has ended or the history has changed (the
// call is written to the history a moment after it ends).
func (d *Dest) Observe(f shell.Frame) {
	d.tellAccount(f)
	if !d.svc.PadSendsTones() {
		d.sent = ""
	}
	ended := 0
	for _, c := range f.Snap.State.CallList() {
		if c.IsEnded() {
			ended++
		}
	}
	rev := f.Snap.State.HistoryRevision
	if !d.recentsAsked || ended > d.endedSeen || rev != d.historySeen {
		d.loadRecents()
	}
	d.endedSeen, d.historySeen = ended, rev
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
func (d *Dest) FocusField() { d.wantFocus = true }

// Text is the draft in the field.
func (d *Dest) Text() string { return d.text }

// Typed receives a digit, "*", "#", "+" or a letter typed with no text control focused: a digit, "*" or "#" goes as a tone to the call on the speaker when
// the pad is in tones mode, anything else is inserted in the field, which takes the focus (UI-079).
func (d *Dest) Typed(f shell.Frame, r rune) bool {
	if (r >= '0' && r <= '9' || r == '*' || r == '#') && d.svc.PadSendsTones() {
		d.pressKey(f, r)
		return true
	}
	d.text = accept(d.text, d.text+string(r))
	d.err = domain.None[domain.PresentableError]()
	d.wantFocus = true
	d.flashKey = string(r)
	d.keyTone(f)
	return true
}

// keyTone plays the tone of the key the draft just gained, when it gained exactly one character since the last decision and that
// character is a pad key (0-9, "*", "#"): a pad press, a key typed anywhere on Dial or into the field. A paste, a filled suggestion,
// a deletion, "+" and letters are silent. So is everything while an incoming call rings (the ringtone is not covered).
func (d *Dest) keyTone(f shell.Frame) {
	old, cur := []rune(d.heard), []rune(d.text)
	d.heard = d.text
	if len(cur) != len(old)+1 || vm.Ringing(f.Snap.State, f.Snap.Handoff) {
		return
	}
	i := 0
	for i < len(old) && old[i] == cur[i] {
		i++
	}
	if string(cur[i+1:]) != string(old[i:]) {
		return
	}
	if r := cur[i]; r >= '0' && r <= '9' || r == '*' || r == '#' {
		d.svc.KeyTone(r)
	}
}

// pressKey is a pad key: a tone to the call on the speaker while the pad sends tones, a digit appended to the draft otherwise.
func (d *Dest) pressKey(f shell.Frame, r rune) {
	if d.svc.PadSendsTones() {
		if t, ok := present.DTMFTarget(f.Snap.State.AudioFocusCall()).Get(); ok && present.IsDTMFCharacter(r) {
			d.sent += string(r)
			d.flashKey = string(r)
			d.svc.KeyTone(r)
			d.svc.SendTones(t, string(r))
		}
		return
	}
	d.sent = ""
	d.text = accept(d.text, d.text+string(r))
	d.err = domain.None[domain.PresentableError]()
	d.keyTone(f)
}

// reason is why Call is disabled for a destination text, absent when it can be placed.
func (d *Dest) reason(f shell.Frame, loc i18n.Localizer, text string) domain.Option[string] {
	s := f.Snap.State
	return present.CallDisabledReason(loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, text, d.svc.DialCallPlacing(), len(s.LiveCalls()))
}

// place places a call to dest, once (a second press while one is being placed does nothing), through the CALL lane. When the core
// accepted: the draft is cleared only if it is still what was submitted (what the user typed after pressing Call is theirs), and Calls
// comes forward only if Dial is still the screen (a user who moved on is not pulled back).
func (d *Dest) place(f shell.Frame, loc i18n.Localizer, dest string) {
	if d.reason(f, loc, dest).IsSome() {
		return
	}
	d.err = domain.None[domain.PresentableError]()
	submitted := d.text
	d.svc.PlaceDialCall(present.Destination(dest), d.account, func(_ domain.CallID, err error) {
		if err != nil {
			p, ok := intents.Presentable(err)
			if !ok {
				p = domain.NewPresentableError(loc.T(i18n.ActionPlaceCall), err.Error())
			}
			d.err = domain.Some(p)
			return
		}
		if d.text == submitted {
			d.text, d.items, d.itemsFor, d.asked, d.sent = "", nil, "", "", ""
		}
		d.loadRecents()
		if d.svc.Current() == shell.DestDial {
			d.svc.Go(shell.DestCalls)
		}
	})
}

// noAccount: no saved account and the engine is up or on its way, so the dial pad would only say "add an account first".
func noAccount(f shell.Frame) bool {
	s := f.Snap.State
	return len(s.Profiles) == 0 && (s.Engine.Kind == state.EngineStarting || s.Engine.Kind == state.EngineRunning)
}

// FullWidth: with no account the first-launch screen takes the whole content area (shell.FullWidther).
func (d *Dest) FullWidth(f shell.Frame) bool { return noAccount(f) }

// List builds the list pane: in the compact layout the whole destination; in the medium and wide layouts the recent calls (the
// dial column is the detail pane).
func (d *Dest) List(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if f.Compact() {
		if noAccount(f) {
			d.emptyState(c, loc)
			return
		}
		d.compact(c, env, loc, f)
		return
	}
	d.recentList(c, env, loc, f)
}

// Detail builds the detail pane of the medium and wide layouts: ONE centred column with the account, the dial field and its
// suggestions, the keypad, the Call button and its reason, as wide as the card.
func (d *Dest) Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	if f.Compact() {
		return
	}
	if noAccount(f) {
		d.emptyState(c, loc)
		return
	}
	d.column(c, env, loc, f)
}

// scroll is the scrolling column of a pane, padded and centred at the card width.
func (d *Dest) scroll(c *ui.Context, env theme.Env, f shell.Frame, body func(width float32)) {
	sp := vm.Space(env)
	inner := min(f.Width, vm.CardMaxWidth+2*sp.Pad) - 2*sp.Pad
	sa := kit.ScrollArea(c, kit.ScrollProps{}, func() {
		col := ui.Column(c.Key("dial")).AlignItems(ui.Stretch).AlignSelf(ui.Center).Width(inner + 2*sp.Pad).MaxWidth(f.Width).
			Padding(sp.Pad, sp.Pad, sp.GapSmall, sp.Pad).Gap(sp.Gap)
		d.colY = col.Bounds().Y // the top of the whole body, as the last layout has it (scrolled or not)
		col.Children(func() {
			body(inner)
		})
	}).Grow(1).MinHeight(0)
	if h := sa.Bounds().H; h > 0 {
		d.viewH = h // what of it can be seen: the pane less what is pinned under it
	}
}

// compact is the whole destination in the compact layout.
func (d *Dest) compact(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	d.column(c, env, loc, f)
}

// column is the dial column of every layout: the account, the field and the keypad in a body that scrolls, and the Call button with its
// reason pinned under it, outside the scroll area, so it is fully visible at every window size and layout, a docked call bar included
// (the pane ends where the bar begins). Where the keys do not fit the body they give way to a toggle pinned with Call (keysHidden).
// In the compact layout the suggestions are inline and push the keys away; in the medium and wide ones they float over the keypad
// (kit.DialField, not Inline): nothing moves when the list closes under a press.
func (d *Dest) column(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	sp := vm.Space(env)
	ui.Column(c.Key("dial-compact")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		d.scroll(c, env, f, func(w float32) {
			d.selector(c, env, loc, f)
			// the refusal of a call sits above the field: the suggestions closing under a press on its Dismiss must not move it
			d.callError(c, loc)
			if open := d.field(c, env, loc, f, w); !open || !f.Compact() {
				d.pad(c, env, loc, f, w)
			}
		})
		inner := min(f.Width, vm.CardMaxWidth+2*sp.Pad)
		ui.Column(c.Key("call-footer")).AlignSelf(ui.Center).Width(inner).MaxWidth(f.Width).AlignItems(ui.Stretch).Shrink(0).
			Padding(sp.GapSmall, sp.Pad, sp.Pad, sp.Pad).Children(func() {
			ui.Row(c.Key("call-row")).AlignItems(ui.Start).Gap(sp.GapSmall).Children(func() {
				if d.noFit {
					// the keys do not fit the room: this shows them (the body scrolls) and hides them again; it is pinned with Call, so it is
					// never cut by it and always within reach
					on := d.padShown
					if kit.Button(c, kit.ButtonProps{Key: "pad-toggle", AccessLabel: loc.T(i18n.DialPad), Icon: kit.IconGrid3x3, Variant: kit.VariantOutline,
						Size: kit.SizeCall, Pressed: &on}).Shrink(0).Clicked() {
						d.padShown = !d.padShown
					}
				}
				ui.Column(c.Key("call-col")).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
					d.callButton(c, env, loc, f)
				})
			})
		})
	})
}

// recentList is the list pane of the medium and wide layouts: the last calls, each one gesture from a call back (the history
// rows with their call-back button always visible). Without a source or without calls it says so.
func (d *Dest) recentList(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	sp := vm.Space(env)
	ui.Column(c.Key("recents")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c.Key("recents-head")).AlignItems(ui.Center).Padding(sp.Pad, sp.Pad, sp.GapSmall, sp.Pad).Children(func() {
			kit.Text(c, uistr.T(loc, uistr.RecentsTitle), tokens.PageTitle).Grow(1).MinWidth(0).SingleLine().Role(ui.RoleHeading).Level(1)
		})
		if len(d.recents) == 0 {
			if !d.recentsReady {
				return // the answer has not come yet: no "no recent calls" before it does
			}
			kit.EmptyState(c, kit.EmptyStateProps{Key: "recents-empty", Icon: kit.IconHistory, Title: uistr.T(loc, uistr.RecentsEmpty), Fill: true})
			return
		}
		kit.ScrollArea(c, kit.ScrollProps{Label: uistr.T(loc, uistr.RecentsTitle)}, func() {
			ui.Column(c.Key("recents-rows")).AlignItems(ui.Stretch).Children(func() {
				for i, r := range d.recents {
					res := kit.HistoryRow(c, kit.HistoryRowProps{Key: i, Direction: r.Direction, DirectionLabel: r.Label, Name: r.Name, Address: r.Address, Time: r.Time,
						AccessLabel: r.Name + ", " + r.Label + ", " + recentTimeName(r), CanCallBack: r.Address != "", CallBackLabel: uistr.T(loc, uistr.RecentsCall, i18n.A("name", r.Name)),
						Reveal: true, Divider: i > 0})
					if res.CallBack || res.Activate {
						dest := r.Destination
						if dest == "" {
							dest = r.Address
						}
						d.place(f, loc, dest)
					}
				}
			})
		}).Grow(1).MinHeight(0)
	})
}

func (d *Dest) emptyState(c *ui.Context, loc i18n.Localizer) {
	kit.EmptyState(c, kit.EmptyStateProps{
		Key: "dial-empty", Icon: kit.IconUserRoundX, Title: uistr.T(loc, uistr.ChipNoAccount), Body: loc.T(i18n.AddSipAccountHint), Fill: true,
		Action: func() {
			if kit.Probe(c, "add-account", kit.Button(c, kit.ButtonProps{Key: "add-account", Label: loc.T(i18n.AddAccountEllipsis), Icon: kit.IconPlus})).Clicked() {
				d.svc.OpenSettingsRequest(app.NavigationRequest{Kind: app.NavAddAccount})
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
			sug = append(sug, kit.Suggestion{Group: group, Name: it.Name, Address: it.Address, Status: it.Presence, StatusLabel: it.PresenceLabel, Hint: it.Hint, Fill: it.Address})
		}
	}
	// the long placeholder needs about 300 DIPs with the field's icons; a narrower field says "Number or name" rather than cut the hint
	ph := uistr.T(loc, uistr.DialPlaceholder)
	if width < placeholderMin {
		ph = uistr.T(loc, uistr.DialPlaceholderShort)
	}
	auto := d.wantFocus
	p := kit.DialFieldProps{
		Probe: "dial-field",
		Key:   "dial-field", Value: &d.text, Placeholder: ph, AccessLabel: uistr.T(loc, uistr.DialPlaceholder),
		BackspaceLabel: loc.T(i18n.DeleteLastCharacter), Sanitise: accept, Suggestions: sug, ListLabel: uistr.T(loc, uistr.DialSuggestionsLabel),
		Inline: f.Compact(), Highlight: &d.hi, Width: width, AutoFocus: auto, Invalid: d.err.IsSome(),
	}
	if d.text != "" {
		p.CallLabel = uistr.T(loc, uistr.DialSuggestCall, i18n.A("text", d.text))
		p.CallHint = uistr.T(loc, uistr.KeyCapEnter)
	}
	r := kit.DialField(c, p)
	r.Input.Bind(&d.inputHandle)
	if d.wantFocus {
		d.wantFocus = false
		r.Input.Focus()
	}
	if r.Changed {
		d.err = domain.None[domain.PresentableError]()
		d.due = c.Now().Add(suggestDelay)
		d.sent = ""
		d.keyTone(f) // a key typed into the field
	}
	d.heard = d.text // whatever else changed the draft (a call link, a call placed) is not a key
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
// Hidden implements shell.Hider: clears in-flight suggestion query markers when the window closes to the tray
// so reopening re-queries if a SlowJob callback was dropped.
func (d *Dest) Hidden() {
	d.asked = ""
	d.inputHandle.CancelFocus()
	d.inputHandle = ui.Handle{}
}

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

// effectiveAccount is the account the view shows as selected: its own choice while that account can still dial, else the first
// dialable one (none when no account can dial): the rule of the core's Snapshot.DialEffective.
func (d *Dest) effectiveAccount(f shell.Frame) domain.Option[domain.UUID] {
	dialable := f.Snap.State.DialableProfiles()
	for _, p := range dialable {
		if d.account == domain.Some(p.ID()) {
			return d.account
		}
	}
	if len(dialable) > 0 {
		return domain.Some(dialable[0].ID())
	}
	return domain.None[domain.UUID]()
}

// tellAccount tells the core which account the view selects, the first time and whenever it changes (cheap: the core publishes it).
func (d *Dest) tellAccount(f shell.Frame) {
	now := d.effectiveAccount(f)
	if d.toldSet && d.told == now {
		return
	}
	d.told, d.toldSet = now, true
	d.svc.SetDialAccount(now)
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
		sp := vm.Space(env)
		ui.Column(c.Key("account")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
			kit.Text(c, loc.T(i18n.CallFrom), tokens.FieldLabel)
			if len(dialable) <= 3 {
				var opts []kit.SegmentedOption
				for _, p := range dialable {
					opts = append(opts, kit.SegmentedOption{Label: present.Sanitize(p.Settings.Title(), 24), Probe: "dial-account-" + p.ID().String()})
				}
				if kit.Segmented(c, kit.SegmentedProps{Key: "from", Options: opts, Selected: &d.acctSel, AccessLabel: loc.T(i18n.CallFromAccount), Fill: true, Probe: "dial-account"}).Changed {
					d.account = domain.Some(dialable[d.acctSel].ID())
					d.tellAccount(f)
				}
				return
			}
			var opts []kit.SelectOption
			for _, p := range dialable {
				opts = append(opts, kit.SelectOption{Value: p.ID().String(), Label: present.Sanitize(p.Settings.Title(), present.RemoteNameLimit), Probe: "dial-account-" + p.ID().String()})
			}
			d.acctValue = dialable[d.acctSel].ID().String()
			if vm.Ringing(f.Snap.State, f.Snap.Handoff) {
				d.acctOpen = false // a popup takes the first press outside it: never one over the card of a ringing call
			}
			if kit.Probe(c, "dial-account", kit.Select(c, kit.SelectProps{Key: "from", Value: &d.acctValue, Options: opts, AccessLabel: loc.T(i18n.CallFromAccount), Open: &d.acctOpen})).Changed() {
				for _, p := range dialable {
					if p.ID().String() == d.acctValue {
						d.account = domain.Some(p.ID())
					}
				}
				d.tellAccount(f)
			}
		})
	}
}

// pickKeySize selects the largest key size up to KeySizeForRoom(windowWidth, width)
// that fits vertically inside the scrolling dial body, stepping down from KeyWide
// through KeyRoomy and KeyCompact to KeyShort before collapsing the keypad behind
// the footer toggle.
func (d *Dest) pickKeySize(env theme.Env, f shell.Frame, width float32) (size kit.KeySize, fits bool) {
	maxSize := kit.KeySizeForRoom(f.Layout.Width, width)
	if env.Compact && maxSize == kit.KeyWide {
		maxSize = kit.KeyRoomy
	}
	if d.viewH <= 0 || d.above <= 0 {
		return maxSize, true
	}
	sp := vm.Space(env)
	availH := d.viewH - d.above - sp.GapSmall
	order := []kit.KeySize{kit.KeyWide, kit.KeyRoomy, kit.KeyCompact, kit.KeyShort}
	start := 0
	for i, s := range order {
		if s == maxSize {
			start = i
			break
		}
	}
	for _, cand := range order[start:] {
		need := cand.GridHeightFor(env.Compact)
		if measured, ok := d.keysH[cand]; ok {
			need = measured
		}
		if need <= availH+1 {
			return cand, true
		}
	}
	return kit.KeyShort, false
}

// keysHidden decides, from what the last frames measured, whether the keys of the keypad give way: they do when even the shortest
// key size cannot fit between what sits above them and the Call footer under them, and only then. The Call footer then carries a
// toggle that shows them anyway (scrolling) and hides them again; it is there while they do not fit (d.noFit), never in the
// scrolling body, where it could end up half under the footer.
func (d *Dest) keysHidden(env theme.Env, f shell.Frame, width float32) (kit.KeySize, bool) {
	sz, fits := d.pickKeySize(env, f, width)
	d.noFit = !fits
	if !d.noFit {
		d.padShown = false
	}
	return sz, d.noFit && !d.padShown
}

// slotAt records how far below the top of the body the keys (or their button) begin.
func (d *Dest) slotAt(e ui.Element) {
	if y := e.Bounds().Y; y > 0 && d.colY > 0 && y > d.colY {
		d.above = y - d.colY
	}
}

// pad is the keypad, with the choice of what its keys do while a call is on the speaker (UI-076..078). Where even the compact
// short keys do not fit, the keys give way to a toggle pinned with Call (keysHidden); the choice of what they do never does.
func (d *Dest) pad(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame, width float32) {
	if sc := c.Preferences().TextScale; sc != d.keysScale || env.Compact != d.keysCompact {
		d.keysScale = sc
		d.keysCompact = env.Compact
		d.keysH = nil
		d.hasLastKeySize = false
	}
	sp := vm.Space(env)
	onSpeaker := present.DTMFTarget(f.Snap.State.AudioFocusCall()).IsSome()
	if d.flashKey != "" {
		d.flash.Trigger(c.Now(), d.flashKey)
		d.flashKey = ""
	}
	ui.Column(c.Key("pad")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		if onSpeaker {
			d.modeSel = int(d.svc.PadMode())
			ui.Column(c.Key("mode")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
				kit.Text(c, loc.T(i18n.PadKeysDo), tokens.FieldLabel)
				if kit.Segmented(c, kit.SegmentedProps{Key: "padmode", Selected: &d.modeSel, AccessLabel: loc.T(i18n.PadKeysDo), Fill: true, Wrap: true,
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
		keySize, hidden := d.keysHidden(env, f, width)
		if hidden {
			d.hasLastKeySize = false
			// nothing is drawn where the keys go but a marker that tells where they would begin (slotAt)
			d.slotAt(ui.Box(c.Key("keys-slot")).Height(0))
			return
		}
		keys := make([]kit.KeyDef, 0, len(present.Keys))
		for _, k := range present.Keys {
			def := kit.KeyDef{Value: string(k.Digit), Digit: string(k.Digit), Letters: k.Letters, AccessLabel: present.AccessibilityLabel(loc, k.Digit, k.Letters)}
			if k.Digit == '0' {
				def.LongValue = "+" // the standard phone gesture: hold 0 for + (the keyboard types + in the field)
			}
			keys = append(keys, def)
		}
		kr := ui.Row(c.Key("keys")).AlignSelf(ui.Center)
		if h := kr.Bounds().H; h > 0 && d.hasLastKeySize {
			if d.keysH == nil {
				d.keysH = map[kit.KeySize]float32{}
			}
			d.keysH[d.lastKeySize] = h
		}
		d.lastKeySize, d.hasLastKeySize = keySize, true
		d.slotAt(kr)
		kr.Children(func() {
			r := kit.Keypad(c, kit.KeypadProps{Key: "keypad", Keys: keys, Size: keySize, Flash: &d.flash, AccessLabel: loc.T(i18n.DialPad)})
			if r.Pressed {
				for _, ch := range r.Value {
					d.pressKey(f, ch)
				}
			}
		})
	})
}

// callButton is the Call button and the reason it is disabled.
func (d *Dest) callButton(c *ui.Context, env theme.Env, loc i18n.Localizer, f shell.Frame) {
	reason := d.reason(f, loc, d.text)
	sp := vm.Space(env)
	ui.Column(c.Key("call-area")).AlignItems(ui.Stretch).Gap(sp.GapSmall).Children(func() {
		b := kit.Button(c, kit.ButtonProps{Key: "call", Label: loc.T(i18n.Call), Icon: kit.IconPhone, Variant: kit.VariantSuccess, Size: kit.SizeCall,
			Disabled: reason.IsSome()}).AlignSelf(ui.Stretch)
		probe := "call"
		if account, known := d.effectiveAccount(f).Get(); known {
			probe = "call-" + account.String()
		}
		b = kit.Probe(c, probe, b)
		if probe != "call" {
			kit.AliasProbe(c, "call", probe)
		}
		if b.Clicked() {
			d.place(f, loc, d.text)
		}
		if r, ok := reason.Get(); ok {
			kit.Text(c, r, tokens.FieldHelp).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		}
	})
}

// callError is the inline error of a refused call.
func (d *Dest) callError(c *ui.Context, loc i18n.Localizer) {
	if e, ok := d.err.Get(); ok {
		kit.ErrorNotice(c, kit.NoticeProps{Key: "dial-error", Severity: kit.NoticeError, Title: present.Sanitize(e.Title, 120), Message: present.Sanitize(e.Detail, 300),
			OnDismiss: func() { d.err = domain.None[domain.PresentableError]() }, DismissLabel: loc.T(i18n.Dismiss)})
	}
}

var _ shell.Destination = (*Dest)(nil)
var _ shell.FullWidther = (*Dest)(nil)

// recentTimeName is the time in a recent call's accessible name: the whole one, the short one when a source gave no other.
func recentTimeName(r shell.Recent) string {
	if r.TimeFull != "" {
		return r.TimeFull
	}
	return r.Time
}

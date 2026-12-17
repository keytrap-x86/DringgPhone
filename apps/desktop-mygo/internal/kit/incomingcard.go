package kit

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// IncomingVariant is the form of an IncomingCallCard (docs/ui-spec.md 4.2, 6).
type IncomingVariant uint8

const (
	// IncomingSurface is the full card of the call surface: large avatar with
	// the ring pulse, label, name, address, account line and two 56 high
	// buttons with their shortcut hints under them.
	IncomingSurface IncomingVariant = iota
	// IncomingBanner is the 80 high bar pinned above an active call: small
	// avatar, name and address, compact buttons.
	IncomingBanner
	// IncomingPopup is the content of the small always-on-top window
	// (tokens.IncomingPopupWidth x IncomingPopupHeight).
	IncomingPopup
)

// IncomingCallProps describes the card of a ringing call. Strings are already
// translated; the name and address are sanitised by the core (UI-234).
type IncomingCallProps struct {
	Variant IncomingVariant
	// CallID identifies the ringing call (the application supplies the core's
	// call id). It must be comparable (a string, an integer, a comparable
	// struct): the card keeps the guard and the one-report latch per CallID,
	// and starts both over whenever it changes, so a card that is reused by
	// a second call (the same Key) never carries the first one's focus time
	// or answer over. A card that is built without it (nil) is one call.
	CallID any
	// Rearm re-arms the card after an Answer or Decline that failed: the
	// application raises the counter (monotonically) and the latch is cleared,
	// so the buttons report once more. It clears the latch ONLY: the guard
	// clock (the 600 ms after a button gains the focus) and TakeFocus are the
	// call's, not the attempt's, so a failed attempt neither restarts the
	// guard nor moves the focus again.
	Rearm uint64

	// Latch is the screen's shared report latch (see CallLatch): set it when this control can be swapped for, or shown beside,
	// another one of the same call. Nil keeps the control's own.
	Latch *CallLatch // TakeFocus moves the keyboard focus to the card itself (an invisible,
	// named focus stop that does nothing) in the frame its CallID first
	// appears, so that a key typed or held in that moment lands on nothing:
	// not on the Hang up of the active call that had the focus, not on a
	// button. The application sets it when the focus is on a control that does
	// not take text. It never steals the focus of a text input (the user is
	// typing): the card then takes none and typing goes on.
	TakeFocus bool
	// Label is "Incoming call"; Name the caller; Address the address in Geist
	// Mono; Account the "to Office" line; AppName the application's name
	// (popup only, optional).
	Label, Name, Address, Account, AppName string
	// AccessLabel is the announcement of the alert ("Incoming call from Bob
	// Durand, to Home"); empty uses Label and Name.
	AccessLabel string
	// AnswerLabel and DeclineLabel are the visible texts; AnswerAccess and
	// DeclineAccess the accessible names ("Answer call from Bob Durand"), which
	// default to the labels. AnswerHint and DeclineHint are the shortcut texts
	// ("Cmd+Enter"): shown under the buttons of the surface, in the tooltip of
	// the others.
	AnswerLabel, DeclineLabel   string
	AnswerAccess, DeclineAccess string
	AnswerHint, DeclineHint     string
	// NoText leaves the name, the label and the address out of the banner form (the avatar and the two buttons remain): a host that
	// is too narrow for the text, and writes the caller whole beside the card, uses it instead of letting the card cut it to "Bob…".
	// The accessible name still carries all of it. Banner form only.
	NoText bool
	// NoOpen disables opening the main window when the banner or popup body is
	// pressed (for hosted cards, such as inside a confirmation dialog). When set,
	// the card's focus stop stays RoleGroup and never reports Open.
	NoOpen bool
	// Width is the width the card gets: pass the width of the pane or window
	// region the card sits in. Zero uses the card's own width of the previous
	// frame, and the window's in the first frame. Below tokens.IncomingStackWidth
	// the surface stacks its buttons; the banner shows icon-only buttons when
	// its text would not fit beside the labelled ones (never before measured).
	Width float32
	Key   any
}

// IncomingCallResult is what the card reports for one frame.
type IncomingCallResult struct {
	// Answer and Decline: the button was pressed and the guard allowed it. At
	// most one of the two is ever reported for one CallID, once (a latch): a
	// double click, a held key or Answer followed by Decline report nothing
	// more.
	Answer, Decline bool
	// Guarded: a keyboard press on Answer or Decline was ignored by the guard
	// in this frame (the application may flash a hint).
	Guarded bool
	// Open: the body of the banner or popup, outside the buttons, was pressed
	// (the application raises the main window).
	Open bool
	Rect ui.Rect
}

// IncomingGuardActive reports whether a keyboard activation of a button that
// has had the focus since `since` is still ignored at now: the anti-misfire
// guard of docs/ui-spec.md 4.2 (tokens.IncomingGuard, 600 ms). A zero since
// (the control does not have the focus) never guards: only a key can activate
// it, and a pointer press is never guarded.
func IncomingGuardActive(now, since time.Time) bool {
	return !since.IsZero() && now.Sub(since) < tokens.IncomingGuard
}

// incomingState is kept on the card, not on its buttons, so that it is the
// call's: the shared guard (callguard.go: the guard clock of each button and
// the one-report latch, both keyed by CallID) and whether the card has tried to
// take the focus.
type incomingState struct {
	g         *callGuard
	tried     bool
	sinkFocus bool
	sinkAt    time.Time
}

const (
	buttonDecline = 0
	buttonAnswer  = 1
)

// incomingFrame is what the buttons saw in one build.
type incomingFrame struct {
	fire    [2]bool
	raw     [2]bool
	guarded bool
}

// IncomingCallCard draws the incoming call card in one of its three forms.
//
// Keyboard model (docs/ui-spec.md 4.2; tests in incomingcard_test.go):
//   - Each of Decline and Answer claims Enter and Space with an element
//     shortcut, so MyGo never turns them into a click: a click that Clicked
//     reports is a pointer or an assistive press, never a key, whatever the
//     frame timing. A key activates only if the shortcut fired, is not an
//     auto-repeat (ShortcutRepeated), and the guard has elapsed.
//   - The guard (tokens.IncomingGuard, 600 ms) starts when the button gains
//     the keyboard focus and starts over for a focused button whenever the
//     CallID changes. A pointer press is never guarded.
//   - Decline or Answer report at most once per CallID, together (latch).
//   - Tab order is the card itself, then Decline, then Answer (the visual
//     left to right order, and the one that makes a single accidental
//     Tab then Enter at worst decline, after the guard, never answer).
//   - TakeFocus: see IncomingCallProps.
func IncomingCallCard(c *ui.Context, p IncomingCallProps) IncomingCallResult {
	var res IncomingCallResult
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	name := p.AccessLabel
	if name == "" {
		name = p.Label
	}
	root := ui.Column(cc).AlignSelf(ui.Stretch).MinWidth(0).Shrink(0).Radius(tokens.Radius).Role(ui.RoleAlert).Label(name).
		Background(env.P.Surface).TextColor(env.P.Text).Border(tokens.IncomingBorderWidth, env.P.CallRingingBorder)
	w := paneWidth(cc, root, p.Width)
	st := ui.Local(root, "incoming", func() incomingState { return incomingState{} })
	g, restarted := guardOfL(root, p.CallID, p.Rearm, p.Latch)
	st.g = g
	if restarted {
		st.tried = false
		st.sinkFocus = false
		st.sinkAt = time.Time{}
	}
	now := c.Now()
	canOpen := p.Variant != IncomingSurface && !p.NoOpen
	openViaSink := false
	var fr incomingFrame
	switch p.Variant {
	case IncomingBanner:
		bannerH := tokens.IncomingBannerHeight
		if env.Compact {
			bannerH = tokens.CompactIncomingBannerHeight
		}
		root = root.Row().AlignItems(ui.Center).Padding(0).
			Background(env.P.CallRingingSoft)
		if textScale(c) > 1 {
			root = root.MinHeight(bannerH)
		} else {
			root = root.Height(bannerH)
		}
	case IncomingPopup:
		root = root.Height(tokens.IncomingPopupHeight).MaxWidth(tokens.IncomingPopupWidth).Padding(0)
	default:
		root = root.AlignItems(ui.Stretch).Padding(0).MaxWidth(tokens.CallCardMaxWidth)
	}
	res.Rect = root.Bounds()
	root.Children(func() {
		// The card's own focus stop: a one DIP box first in the tree (so first in
		// Tab order), named like the alert. When opening is active (banner or
		// popup without NoOpen), it is a button that triggers Open on non-repeat
		// Enter or Space after tokens.IncomingGuard elapses; otherwise it is a
		// group that drops keys. Its outline is drawn by the overlay below.
		sinkRole := ui.RoleGroup
		if canOpen {
			sinkRole = ui.RoleButton
		}
		sink := ui.Box(c.Key("focus")).Size(1, 1).Shrink(0).Role(sinkRole).Label(name).Focusable().FocusRing(false)
		if p.TakeFocus && !st.tried {
			st.tried = true
			if !c.FocusTakesText() {
				sink.Focus()
			}
		}
		if canOpen {
			foc := sink.Focused()
			if foc && !st.sinkFocus {
				st.sinkAt = now
			}
			if !foc {
				st.sinkAt = time.Time{}
			}
			st.sinkFocus = foc
			if keyActivation(c, sink) {
				if IncomingGuardActive(now, st.sinkAt) {
					fr.guarded = true
				} else {
					openViaSink = true
				}
			}
			if sink.Clicked() {
				openViaSink = true
			}
		}
		if sink.FocusVisible() {
			ui.Box(c.Key("focus-ring")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(tokens.Radius).
				Border(tokens.IncomingFocusWidth, env.P.Focus).IgnoreInput(true).AccessHidden(true).ZIndex(2)
		}
		switch p.Variant {
		case IncomingBanner:
			incomingBanner(c, env, &p, st, &fr, w, now)
		case IncomingPopup:
			incomingPopup(c, env, &p, st, &fr, now)
		default:
			incomingSurface(c, env, &p, st, &fr, w, now)
		}
	})
	res.Guarded = fr.guarded
	res.Decline, res.Answer = fr.fire[buttonDecline], fr.fire[buttonAnswer]
	if canOpen {
		res.Open = openViaSink || (root.Clicked() && !fr.raw[0] && !fr.raw[1] && !fr.guarded)
	}
	return res
}

// keyActivation reads the Enter and Space claims of button b in this build and
// reports whether one was a fresh press (not an auto-repeat).
func keyActivation(c *ui.Context, b ui.Element) (pressed bool) {
	en := b.Shortcut(0, ui.KeyEnter)
	enRepeat := en && c.ShortcutRepeated()
	sp := b.Shortcut(0, ui.KeySpace)
	spRepeat := sp && c.ShortcutRepeated()
	return (en && !enRepeat) || (sp && !spRepeat)
}

// answerDecline draws one of the two buttons and reads its activation.
func answerDecline(c *ui.Context, p *IncomingCallProps, st *incomingState, fr *incomingFrame, now time.Time, size ButtonSize, iconOnly, grow bool, key string, isAnswer bool) {
	label, access, hint := p.DeclineLabel, p.DeclineAccess, p.DeclineHint
	variant, icon, idx := VariantDanger, IconPhoneOff, buttonDecline
	if isAnswer {
		label, access, hint = p.AnswerLabel, p.AnswerAccess, p.AnswerHint
		variant, icon, idx = VariantSuccess, IconPhone, buttonAnswer
	}
	if access == "" {
		access = label
	}
	bp := ButtonProps{Key: key, AccessLabel: access, Variant: variant, Size: size, Icon: icon, MinWidth: tokens.IncomingButtonMin}
	if iconOnly {
		bp.Size = SizeIconLg
		bp.MinWidth = 0
	} else {
		bp.Label = label
	}
	b := Button(c, bp)
	if grow {
		b = b.Grow(1)
	}
	if size != SizeCall || iconOnly {
		tip := label
		if hint != "" {
			tip = hint
		}
		Tooltip(c, b, TooltipProps{Text: tip})
	}
	kind := ControlDecline
	if isAnswer {
		kind = ControlAnswer
	}
	if st.g.press(c, b, kind, false, &fr.guarded, &fr.raw[idx]) {
		fr.fire[idx] = true
	}
}

// bandLabel is the ringing-tint header: the phone-incoming glyph and the label.
func bandLabel(c *ui.Context, env theme.Env, p *IncomingCallProps, style tokens.TextStyle, icon float32) {
	ui.Icon(c, IconPhoneIncoming).FontSize(icon).Shrink(0)
	Text(c, p.Label, style).SingleLine().Shrink(1).MinWidth(0)
}

func incomingSurface(c *ui.Context, env theme.Env, p *IncomingCallProps, st *incomingState, fr *incomingFrame, w float32, now time.Time) {
	pad, gap, bandPadY, extraY := tokens.IncomingPad, tokens.IncomingGap, tokens.IncomingBandPadY, tokens.IncomingSurfaceExtraY
	if env.Compact {
		pad, gap, bandPadY, extraY = tokens.CompactIncomingPad, tokens.CompactIncomingGap, tokens.CompactIncomingBandPadY, tokens.CompactIncomingSurfaceExtraY
	}
	ui.Row(c.Key("band")).Justify(ui.Center).AlignItems(ui.Center).Gap(tokens.CallGapMid).Padding(bandPadY, pad).
		Background(env.P.CallRingingSoft).TextColor(env.P.CallRinging).Children(func() {
		bandLabel(c, env, p, tokens.IncomingSurfaceLabel, tokens.IncomingBandIconSurface)
	})
	ui.Column(c.Key("body")).AlignItems(ui.Center).Padding(pad+extraY, pad).Gap(gap).Children(func() {
		ringingAvatar(c, env, p.Name, tokens.IncomingSurfaceAvatar)
		Text(c, p.Name, tokens.CallerNameRoomy).TextAlign(ui.Center).MaxLines(2).AlignSelf(ui.Stretch).MinWidth(0).Margin(tokens.CallGapNormal, 0, 0, 0).Role(ui.RoleHeading).Level(1)
		if p.Address != "" {
			// A phone number is never cut in the middle: it wraps, at most two lines.
			Text(c, p.Address, tokens.CallerNumber).TextColor(env.P.TextSecondary).MaxLines(2).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		if p.Account != "" {
			Text(c, p.Account, tokens.CallCaption).TextColor(env.P.TextSecondary).MaxLines(2).TextAlign(ui.Center).AlignSelf(ui.Stretch).MinWidth(0)
		}
		stacked := w < tokens.IncomingStackWidth
		btns := ui.Row(c.Key("buttons")).AlignSelf(ui.Stretch).Gap(tokens.CallActionGap).Margin(gap, 0, 0, 0)
		if stacked {
			btns = btns.Column()
		}
		// Decline first (Tab order, and the left or top button), Answer second.
		btns.Children(func() {
			for _, isAnswer := range [2]bool{false, true} {
				hint, key := p.DeclineHint, "decline"
				if isAnswer {
					hint, key = p.AnswerHint, "answer"
				}
				col := ui.Column(c.Key(key)).Gap(tokens.CallActionHintGap).AlignItems(ui.Stretch).MinWidth(0)
				if stacked {
					col = col.AlignSelf(ui.Stretch)
				} else {
					col = col.Grow(1).Shrink(1)
				}
				col.Children(func() {
					answerDecline(c, p, st, fr, now, SizeCall, false, false, key+"-btn", isAnswer)
					if hint != "" {
						Text(c, hint, tokens.ShortcutHint).TextColor(env.P.TextSecondary).TextAlign(ui.Center).SingleLine()
					}
				})
			}
		})
	})
}

// bannerPlan decides, from the width the banner actually has, how it lays out:
// whether the buttons carry their labels, how large the avatar is and how many
// lines the address may take. The text column must hold the whole address (a
// number is never cut in the middle or at its end while there is a way not to):
// first the labelled buttons, then icon-only ones, then a smaller avatar, last
// the address wraps onto a second line.
//
// The rule for the address, the same as everywhere in the kit: a phone number is never cut (it wraps, two lines at most, after
// the layout gave it every chance to fit); a SIP address (one with a host, "sip:bob@example.org") may be cut in its MIDDLE, on one
// line, with an ellipsis IN THE MIDDLE (the start of the user part and the end of the domain stay visible, which is what tells two
// addresses apart) and the whole address in a tooltip, so it never takes more than IncomingBannerMinText from the layout.
func bannerPlan(c *ui.Context, p *IncomingCallProps, w float32) (labelled bool, avatar float32, addrLines int) {
	btn := func(label string) float32 {
		return 2*tokens.IncomingButtonPadX + tokens.ActionIconSize + tokens.CallGapNormal + measureLine(c, label, tokens.ButtonText)
	}
	labelledW := btn(p.AnswerLabel) + btn(p.DeclineLabel) + tokens.CallActionGap
	iconW := 2*tokens.IconButtonLg + tokens.CallActionGap
	pad, gap := tokens.IncomingPad, tokens.IncomingGap
	if theme.Of(c).Compact {
		pad, gap = tokens.CompactIncomingPad, tokens.CompactIncomingGap
	}
	fixed := func(av float32) float32 {
		return 2*tokens.IncomingBorderWidth + 2*pad + av + 2*gap
	}
	addr := measureLine(c, p.Address, tokens.CallerNumber)
	switch kind, keep, _ := splitAddress(p.Address); kind {
	case addrSIP:
		addr = min(addr, tokens.IncomingBannerMinText) // it may be cut in the middle: it asks no more than the minimum
	case addrNumberAtHost:
		addr = min(addr, max(tokens.IncomingBannerMinText, measureLine(c, keep, tokens.CallerNumber)+tokens.IncomingBannerHostMin)) // the number whole, the host as it fits
	}
	need := max(min(measureLine(c, p.Name, tokens.IncomingBannerName), tokens.IncomingBannerMinText), addr)
	switch {
	case w-fixed(tokens.IncomingBannerAvatar)-labelledW >= need:
		return true, tokens.IncomingBannerAvatar, 1
	case w-fixed(tokens.IncomingBannerAvatar)-iconW >= need:
		return false, tokens.IncomingBannerAvatar, 1
	case w-fixed(tokens.AvatarMedium)-iconW >= need:
		return false, tokens.AvatarMedium, 1
	}
	return false, tokens.AvatarMedium, 2
}

// addressKind classifies an address for display.
type addressKind uint8

const (
	// addrSIP: a SIP or other address with a name: it may be cut in its middle.
	addrSIP addressKind = iota
	// addrNumber: a phone number, bare ("+33 6 12 34 56 78") or "tel:": never cut.
	addrNumber
	// addrNumberAtHost: "sip:0612345678@host": a number with a host. The number is never cut; the host may be.
	addrNumberAtHost
)

// isDialChars reports whether s is digits and the usual separators and dial characters, with at least one digit.
func isDialChars(s string) bool {
	digits := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits = true
		case strings.ContainsRune("+*#()-. \u00a0\u202f", r):
		default:
			return false
		}
	}
	return digits
}

// splitAddress classifies an address and returns the part that must never be cut (the number, with its scheme: "sip:0612345678")
// and the rest ("@host;transport=tls"), empty for a number. Schemes tel:, sip: and sips: are read in any case; URI parameters
// (";transport=tls", ";phone-context=...") after the user part or the number are not part of it.
func splitAddress(addr string) (kind addressKind, keep, rest string) {
	t := strings.TrimSpace(addr)
	lower := strings.ToLower(t)
	scheme := ""
	for _, sc := range []string{"tel:", "sips:", "sip:"} {
		if strings.HasPrefix(lower, sc) {
			scheme = t[:len(sc)]
			t = t[len(sc):]
			break
		}
	}
	user, host := t, ""
	if i := strings.IndexByte(t, '@'); i >= 0 {
		user, host = t[:i], t[i:]
	}
	if i := strings.IndexByte(user, ';'); i >= 0 { // ";phone-context=..." of a tel: URI or user parameters
		user, host = user[:i], user[i:]+host
	}
	switch {
	case !isDialChars(user):
		return addrSIP, addr, ""
	case host == "" || strings.HasPrefix(lower, "tel:"):
		return addrNumber, addr, ""
	}
	return addrNumberAtHost, scheme + user, host
}

// addressIsNumber reports whether an address is a phone number (bare, or a tel: URI, digits and the usual separators and dial
// characters, at least one digit) rather than a SIP address: a number is never cut, a SIP address may be cut in its middle.
func addressIsNumber(s string) bool {
	k, _, _ := splitAddress(s)
	return k == addrNumber
}

// addressText draws an address in the style of the incoming cards, on the lines it is allowed. A number is never cut (it wraps
// up to lines lines); "sip:<number>@host" keeps its whole number and cuts the host; any other address is cut in its middle on one
// line, with the whole of it in a tooltip.
func addressText(c *ui.Context, env theme.Env, addr string, lines int) {
	kind, keep, rest := splitAddress(addr)
	col := env.P.TextSecondary
	switch kind {
	case addrNumber:
		Text(c, addr, tokens.CallerNumber).TextColor(col).MaxLines(lines)
	case addrNumberAtHost:
		row := ui.Row(c.Key("addr-nh")).AlignItems(ui.Center).MinWidth(0).Shrink(1)
		row.Children(func() {
			Text(c, keep, tokens.CallerNumber).TextColor(col).SingleLine().Shrink(0)
			t := Text(c, rest, tokens.CallerNumber).TextColor(col).TruncateMiddle().SingleLine().Shrink(1).MinWidth(0)
			Tooltip(c, t, TooltipProps{Text: addr})
		})
	default:
		t := Text(c, addr, tokens.CallerNumber).TextColor(col).TruncateMiddle().SingleLine()
		Tooltip(c, t, TooltipProps{Text: addr})
	}
}

func incomingBanner(c *ui.Context, env theme.Env, p *IncomingCallProps, st *incomingState, fr *incomingFrame, w float32, now time.Time) {
	padY := float32(0)
	if textScale(c) > 1 {
		padY = tokens.CallGapSmall
	}
	pad, gap := tokens.IncomingPad, tokens.IncomingGap
	if env.Compact {
		pad, gap = tokens.CompactIncomingPad, tokens.CompactIncomingGap
	}
	ui.Row(c.Key("inner")).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).Padding(padY, pad).Gap(gap).Children(func() {
		incomingBannerBody(c, env, p, st, fr, w, now)
	})
}

func incomingBannerBody(c *ui.Context, env theme.Env, p *IncomingCallProps, st *incomingState, fr *incomingFrame, w float32, now time.Time) {
	labelled, avatar, addrLines := bannerPlan(c, p, w)
	ringingAvatar(c, env, p.Name, avatar)
	if p.NoText {
		ui.Box(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).AccessHidden(true)
	} else {
		ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Gap(tokens.CallBarTextGap).Children(func() {
			Text(c, p.Name, tokens.IncomingBannerName).SingleLine()
			Text(c, p.Label, tokens.CallState).TextColor(env.P.CallRinging).SingleLine()
			if p.Address != "" {
				addressText(c, env, p.Address, addrLines)
			}
		})
	}
	iconOnly := !labelled
	ui.Row(c.Key("buttons")).Shrink(0).Gap(tokens.CallActionGap).Children(func() {
		answerDecline(c, p, st, fr, now, SizeLg, iconOnly, false, "decline", false)
		answerDecline(c, p, st, fr, now, SizeLg, iconOnly, false, "answer", true)
	})
}

func incomingPopup(c *ui.Context, env theme.Env, p *IncomingCallProps, st *incomingState, fr *incomingFrame, now time.Time) {
	sc := textScale(c)
	bandPadY, padY, padBot, gap := tokens.IncomingPopupBandPadY, tokens.IncomingPopupPadY, tokens.IncomingPopupPadY+2, tokens.IncomingPopupGap
	nameLines := 2
	if sc > 1.15 {
		nameLines = 1
	}
	if sc > 1.25 {
		bandPadY, padY, padBot, gap = tokens.IncomingPopupCompactBandPadY, tokens.IncomingPopupCompactPadY, tokens.IncomingPopupCompactPadY, tokens.IncomingPopupCompactGap
	}
	ui.Row(c.Key("band")).AlignItems(ui.Center).Gap(tokens.CallGapMid).Padding(bandPadY, tokens.IncomingPad).
		Background(env.P.CallRingingSoft).TextColor(env.P.CallRinging).Children(func() {
		bandLabel(c, env, p, tokens.IncomingPopupLabel, tokens.IncomingBandIconPopup)
		// The application and the account, at the end of the band ("DringgPhone . sur Bureau").
		if right := bandTrailing(p.AppName, p.Account); right != "" {
			Text(c, right, tokens.CallCaption).TextColor(env.P.TextSecondary).SingleLine().Shrink(1).MinWidth(0).Grow(1).TextAlign(ui.End)
		}
	})
	ui.Column(c.Key("body")).Grow(1).Padding(padY, tokens.IncomingPad, padBot, tokens.IncomingPad).Gap(gap).Children(func() {
		ui.Row(c.Key("who")).AlignItems(ui.Center).Gap(tokens.IncomingGap).Grow(1).MinHeight(0).Children(func() {
			ringingAvatar(c, env, p.Name, tokens.IncomingPopupAvatar)
			ui.Column(c.Key("text")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				Text(c, p.Name, tokens.IncomingPopupName).MaxLines(nameLines)
				if p.Address != "" {
					addressText(c, env, p.Address, 1)
				}
			})
		})
		ui.Row(c.Key("buttons")).Gap(tokens.CallActionGap).Children(func() {
			for _, isAnswer := range [2]bool{false, true} {
				key := "decline"
				if isAnswer {
					key = "answer"
				}
				ui.Row(c.Key(key)).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					answerDecline(c, p, st, fr, now, SizeLg, false, true, key+"-btn", isAnswer)
				})
			}
		})
	})
}

// bandTrailing joins the application's name and the account line of the popup's band.
func bandTrailing(app, account string) string {
	switch {
	case app != "" && account != "":
		return app + " \u00b7 " + account
	case app != "":
		return app
	}
	return account
}

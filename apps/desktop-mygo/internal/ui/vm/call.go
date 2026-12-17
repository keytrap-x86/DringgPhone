// Package vm is the glue between the presentations of internal/core/present (state to display model, already
// translated and sanitised) and the props of the kit components: which tone a call state has, which icon a presentation
// names, in which order the actions are laid out, which labels the compact grids use, how a duration is written, what the
// status chip says. Every function is pure (no window, no application core, no clock but the one passed in) and is table
// tested. It decides nothing the core decides: it never re-implements a rule of the presentation package.
package vm

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
)

// Spacing of the screens. The spec numbers live in internal/tokens; these are the names the screens use for the call
// family of them (a view never writes a literal size).
var (
	// Pad is the padding of a pane's content.
	Pad = tokens.CallCardPad
	// Gap is the space between the blocks of a pane.
	Gap = tokens.CallCardGap
	// GapSmall is the space between the controls of a group.
	GapSmall = tokens.CallActionGap
	// CardMaxWidth caps the width of the call card and the dial pane so that a wide window does not stretch them.
	CardMaxWidth = tokens.CallCardMaxWidth
)

// LayoutSpace holds the pane padding and group gaps for the active layout density.
type LayoutSpace struct {
	Pad      float32
	Gap      float32
	GapSmall float32
}

// Space returns the pane padding and group gaps for env: default values normally,
// tightened spacing tokens when compact mode is active.
func Space(env theme.Env) LayoutSpace {
	if env.Compact {
		return LayoutSpace{Pad: tokens.CompactPad, Gap: tokens.CompactGap, GapSmall: tokens.CompactGapSmall}
	}
	return LayoutSpace{Pad: Pad, Gap: Gap, GapSmall: GapSmall}
}

// IconFor maps a semantic icon of the presentations to a kit (Lucide) icon.
func IconFor(i present.Icon) *ui.SVG {
	switch i {
	case present.IconPhone, present.IconPhoneFilled:
		return kit.IconPhone
	case present.IconPhoneDown, present.IconPhoneDownFilled:
		return kit.IconPhoneOff
	case present.IconPhoneIncoming:
		return kit.IconPhoneIncoming
	case present.IconPhoneOutgoing:
		return kit.IconPhoneOutgoing
	case present.IconPhoneForwarded:
		return kit.IconPhoneForwarded
	case present.IconCheckCircleFilled:
		return kit.IconCircleCheck
	case present.IconWarningFilled:
		return kit.IconCircleAlert
	case present.IconQuestionCircle:
		return kit.IconCircleHelp
	case present.IconWifiOff, present.IconWifiWarning:
		return kit.IconWifiOff
	case present.IconPause:
		return kit.IconPause
	case present.IconMicOff:
		return kit.IconMicOff
	case present.IconSpeakerOff:
		return kit.IconVolumeX
	case present.IconLock:
		return kit.IconLock
	}
	return nil
}

// ToneOf is the colour family of a call, from its STATE (never from the colour token of the presentation, which is a
// different palette): in progress and ringing calls are ringing, a connected call is live, a held one (locally, by the
// remote, or not on the speaker) is held, a failed, missed or audio-less one is danger, any other end is ended.
func ToneOf(c domain.CallInfo, onSpeaker bool) kit.CallTone {
	switch c.State {
	case domain.CallDialing, domain.CallRinging, domain.CallIncoming, domain.CallConnecting:
		return kit.ToneRinging
	case domain.CallActive:
		switch c.Media {
		case domain.MediaLocalHold, domain.MediaRemoteHold:
			return kit.ToneHeld
		case domain.MediaError:
			return kit.ToneDanger
		}
		if !onSpeaker && !c.IsLocallyHeld() {
			return kit.ToneHeld
		}
		return kit.ToneLive
	case domain.CallEnded:
		if EndedAsFailure(c) {
			return kit.ToneDanger
		}
		return kit.ToneEnded
	}
	return kit.ToneNone
}

// EndedAsFailure is true for a call that ended in a way the user should notice: a missed incoming call, a lost connection or
// a SIP failure that is not busy, declined or cancelled.
func EndedAsFailure(c domain.CallInfo) bool {
	if c.State != domain.CallEnded {
		return false
	}
	if !c.WasConnected() && c.Direction == domain.DirectionIncoming {
		return true
	}
	if present.IsConnectionLost(c.SipStatus, c.Reason) {
		return true
	}
	switch c.SipStatus {
	case 486, 600, 603, 487:
		return false
	}
	return c.SipStatus >= 400
}

func glyphOf(i present.StateIcon) kit.StateGlyph {
	switch i.Kind {
	case present.StateIconSpinner:
		return kit.GlyphSpinner
	case present.StateIconRinging:
		return kit.GlyphRinging
	}
	return kit.GlyphStatic
}

// StatusOf is the state line of a call: tone from the state, glyph and icon from the presentation, text and detail as the
// core wrote them.
func StatusOf(c domain.CallInfo, onSpeaker bool, p present.StatePresentation) kit.CallStatus {
	st := kit.CallStatus{Tone: ToneOf(c, onSpeaker), Glyph: glyphOf(p.Icon), Text: p.Text, Detail: p.Detail.UnwrapOr("")}
	if p.Icon.Kind != present.StateIconSpinner {
		st.Icon = IconFor(p.Icon.Icon)
	}
	return st
}

// OnSpeaker is true when the call is the one the speaker and microphone are connected to.
func OnSpeaker(s *state.AppState, c domain.CallInfo) bool { return s.IsOnSpeaker(c) }

// DurationOf is the formatted duration of a call at now and its accessible name, both empty before the call connected.
func DurationOf(loc i18n.Localizer, c domain.CallInfo, now domain.Timestamp, shows bool) (text, label string) {
	if !shows {
		return "", ""
	}
	t, ok := present.CallDurationText(c, now).Get()
	if !ok {
		return "", ""
	}
	return t, loc.Tr(i18n.DurationValue, i18n.A("duration", t))
}

// SecurityOf maps the presentation's encryption indicator to the kit's.
func SecurityOf(s present.Security) kit.SecurityKind {
	switch s {
	case present.SecurityEncrypted:
		return kit.SecurityEncrypted
	case present.SecurityNotEncrypted:
		return kit.SecurityPlain
	}
	return kit.SecurityHidden
}

// NoticeOf is the transfer progress line of a card or a row.
func NoticeOf(loc i18n.Localizer, t domain.Option[present.TransferPresentation]) *kit.CallNotice {
	p, ok := t.Get()
	if !ok {
		return nil
	}
	n := &kit.CallNotice{CallStatus: kit.CallStatus{Text: p.Text, Detail: p.Detail.UnwrapOr("")}}
	switch p.Kind {
	case present.TransferKindInProgress:
		n.Tone, n.Glyph = kit.ToneRinging, kit.GlyphSpinner
	case present.TransferKindSucceeded:
		n.Tone, n.Icon = kit.ToneLive, kit.IconCircleCheck
	case present.TransferKindFailed:
		n.Tone, n.Icon = kit.ToneDanger, kit.IconCircleAlert
	default:
		n.Tone, n.Icon = kit.ToneHeld, kit.IconInfo
	}
	if p.IsDismissible() {
		n.Dismissible, n.DismissLabel = true, loc.T(i18n.DismissTransferMessage)
	}
	return n
}

// CallTitle is "Alice Martin, Connected": the accessible name of a card or a row.
func CallTitle(loc i18n.Localizer, name, status string) string {
	return uistr.T(loc, uistr.CallStateAndName, i18n.A("name", name), i18n.A("state", status))
}

// Caption is the account and codec line of a card ("to Office · G.711").
func Caption(loc i18n.Localizer, account, codec domain.Option[string]) string {
	out := ""
	if a, ok := account.Get(); ok && a != "" {
		out = loc.Tr(i18n.ToAccount, i18n.A("account", present.Sanitize(a, present.RemoteNameLimit)))
	}
	if c, ok := codec.Get(); ok && c != "" {
		if out != "" {
			out += " · "
		}
		out += present.Sanitize(c, 40)
	}
	return out
}

// AddressLine is the address shown under a name: empty when it is the name itself.
func AddressLine(uri, name string) string {
	a := present.RemotePartyAddress(uri)
	if a == name {
		return ""
	}
	return a
}

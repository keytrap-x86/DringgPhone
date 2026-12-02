package vm

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
)

// "Move to device" (the call handoff) as the screens present it. The texts are i18n.HandoffMsg; the decisions are here, so
// they are tested without a window.

// ---- who a retrieve or takeover call is with ----

// PartyMemo remembers who the calls the app placed itself really are with, for as long as the call is in the state: the retrieve and
// takeover calls of the handoff (their dialled URI is the park slot) and the call a directed pickup placed (its dialled URI is the
// pickup code and the extension). The handoff itself leaves the snapshot a few seconds after its outcome, the call stays. It is the
// ONE place that substitutes the party: the window applies it to every snapshot it takes, so every screen (card, compact surface,
// rows, bar, summaries, copy) shows and copies the party it names. An entry replaces the core's remote URI in every snapshot, so a
// different identity the core reports later for the call changes nothing. UI goroutine only; zero value ready.
type PartyMemo struct {
	entries map[domain.CallID]*partyEntry
	pending []partyPending
}

// partyEntry is the URI to show for a call. seen: the call has been in a snapshot's state (an entry is forgotten only after that,
// so one made before the snapshot that holds its call is not lost).
type partyEntry struct {
	uri  string
	seen bool
}

// partyPending is a party announced before the call exists: the first new outgoing call dialled to dial takes it.
type partyPending struct {
	dial, uri string
}

// NameAddr is `"name" <tel:number>` (or `<tel:number>` without a name), with what would break the syntax removed; false when
// both are empty.
func NameAddr(name, number string) (string, bool) {
	name = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r == '<' || r == '>' || r < 0x20 {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	number = strings.Map(func(r rune) rune {
		if r == '<' || r == '>' || r == '@' || r == ';' || r == '?' || r <= 0x20 {
			return -1
		}
		return r
	}, number)
	switch {
	case name == "" && number == "":
		return "", false
	case name == "":
		return "<tel:" + number + ">", true
	}
	return `"` + name + `" <tel:` + number + ">", true
}

// PartyURI is the remote URI to show for a call the handoff placed: the original call's URI (source), or a name-address
// made of the gateway's caller name and number (target). False for any other call.
func PartyURI(h intents.HandoffSnapshot, call domain.CallID) (string, bool) {
	p, ok := h.PartyFor(call)
	if !ok {
		return "", false
	}
	if p.URI != "" {
		return p.URI, true
	}
	return NameAddr(p.Name, p.Number)
}

// Expect announces that the next outgoing call dialled to dial (the string handed to the core) is with the party uri. Call it
// before the call is placed: the call can be in a snapshot before the placing intent reports its id. dial is what was handed to
// the core (a bare user part or a URI: only its user part is compared). A second Expect for the same user replaces the first.
func (m *PartyMemo) Expect(dial, uri string) {
	dial = dialledUser(dial)
	m.Unexpect(dial)
	m.pending = append(m.pending, partyPending{dial: dial, uri: uri})
}

// Unexpect drops the announcement for dial (the call was refused or failed to be placed).
func (m *PartyMemo) Unexpect(dial string) {
	dial = dialledUser(dial)
	m.pending = slices.DeleteFunc(m.pending, func(p partyPending) bool { return p.dial == dial })
}

// Bind sets the party of a call whose id is known (the placing intent's answer), taking the announcement for dial with it. A call
// that already has a party keeps it.
func (m *PartyMemo) Bind(call domain.CallID, dial, uri string) {
	m.Unexpect(dial)
	if _, ok := m.entries[call]; !ok {
		m.set(call, uri, false)
	}
}

func (m *PartyMemo) set(call domain.CallID, uri string, seen bool) {
	if m.entries == nil {
		m.entries = map[domain.CallID]*partyEntry{}
	}
	if e, ok := m.entries[call]; ok {
		e.uri, e.seen = uri, e.seen || seen
		return
	}
	m.entries[call] = &partyEntry{uri: uri, seen: seen}
}

// dialledUser is the user part of a remote URI as the call was dialled (percent escapes undone), "" when there is none.
func dialledUser(uri string) string {
	a := strings.TrimSpace(uri)
	if i := strings.IndexByte(a, '<'); i >= 0 {
		if j := strings.IndexByte(a[i:], '>'); j > 0 {
			a = a[i+1 : i+j]
		}
	}
	if i := strings.IndexByte(a, ':'); i >= 0 {
		a = a[i+1:]
	}
	if i := strings.IndexByte(a, '@'); i >= 0 {
		a = a[:i]
	}
	if i := strings.IndexByte(a, ';'); i >= 0 {
		a = a[:i]
	}
	if u, err := url.PathUnescape(a); err == nil {
		a = u
	}
	return a
}

// Apply learns the parties of the app's own calls and returns st with their RemoteURI replaced (st itself, untouched, when no call
// needs it). Calls that left the state are forgotten.
func (m *PartyMemo) Apply(st *state.AppState, h intents.HandoffSnapshot) *state.AppState {
	if st == nil {
		return st
	}
	for id, e := range m.entries {
		if _, ok := st.Calls[id]; ok {
			e.seen = true
		} else if e.seen {
			delete(m.entries, id)
		}
	}
	for id, c := range st.Calls {
		if uri, ok := PartyURI(h, id); ok {
			m.set(id, uri, true)
			continue
		}
		if _, known := m.entries[id]; known || c.Direction != domain.DirectionOutgoing {
			continue
		}
		// a retrieve or takeover call the handoff announced before placing it (its id is not known yet)
		if i := slices.IndexFunc(h.Expected, func(e intents.HandoffExpectation) bool { return dialledUser(e.Dial) == dialledUser(c.RemoteURI) }); i >= 0 {
			e := h.Expected[i]
			uri := e.URI
			if uri == "" {
				uri, _ = NameAddr(e.Name, e.Number)
			}
			if uri != "" {
				m.set(id, uri, true)
				continue
			}
		}
		if len(m.pending) == 0 {
			continue
		}
		if i := slices.IndexFunc(m.pending, func(p partyPending) bool { return p.dial == dialledUser(c.RemoteURI) }); i >= 0 {
			m.set(id, m.pending[i].uri, true)
			m.pending = slices.Delete(m.pending, i, i+1)
		}
	}
	if len(m.entries) == 0 {
		return st
	}
	var out *state.AppState
	for id, e := range m.entries {
		if c, ok := st.Calls[id]; ok && c.RemoteURI != e.uri {
			if out == nil {
				out = st.Clone()
			}
			c.RemoteURI = e.uri
			out.Calls[id] = c
		}
	}
	if out == nil {
		return st
	}
	return out
}

// ---- the card action ----

// MoveAction is the "Move to device" action of a call card.
type MoveAction struct {
	// Shown: the account has valid parking settings and the call can be acted on. Disabled with Reason otherwise.
	Shown, Disabled bool
	Reason          string
}

// MoveActionOf decides the action from the core's availability. Hidden when the account has no (valid) parking settings or
// is not shared with other devices, and for a call that is not active; disabled with the reason for everything else.
func MoveActionOf(loc i18n.Localizer, a intents.HandoffAvailability, st *state.AppState) MoveAction {
	switch a.Reason {
	case intents.RefuseNotConfigured, intents.RefuseNoAccount, intents.RefuseCallNotActive, intents.RefuseUnsupported:
		return MoveAction{} // hidden: nothing the user could do here, and no spinner, no request
	case intents.HandoffAllowed:
		if a.Available && len(st.LiveCalls()) >= engine.MaxCalls {
			// the retrieve call needs a line (the core refuses before parking, intents.RefuseNoLine)
			return MoveAction{Shown: true, Disabled: true, Reason: RefusalText(loc, intents.RefuseNoLine)}
		}
		return MoveAction{Shown: true, Disabled: !a.Available, Reason: ""}
	}
	return MoveAction{Shown: true, Disabled: true, Reason: RefusalText(loc, a.Reason)}
}

// RefusalText is the user's text of a refusal or an unavailability reason; an error that is not a refusal (the engine's)
// gives the generic "could not be moved".
func RefusalText(loc i18n.Localizer, r intents.HandoffRefusal) string {
	m := i18n.MoveFailed
	switch r {
	case intents.RefuseCallNotActive:
		m = i18n.MoveReasonCallNotActive
	case intents.RefuseTransferInProgress:
		m = i18n.MoveReasonTransfer
	case intents.RefuseNoAccount:
		m = i18n.MoveReasonNoAccount
	case intents.RefuseNotConfigured:
		m = i18n.MoveReasonNotConfigured
	case intents.RefuseNotEnrolled:
		m = i18n.MoveReasonNotEnrolled
	case intents.RefuseNoDevice:
		m = i18n.MoveReasonNoDevice
	case intents.RefuseInvalidTargets:
		m = i18n.MoveReasonChooseDevice
	case intents.RefuseNoLine:
		m = i18n.MoveReasonNoLine
	case intents.RefuseBusy:
		m = i18n.MoveReasonBusy
	case intents.RefuseNotCancellable:
		m = i18n.MoveReasonTooLateToCancel
	case intents.RefuseUnknownHandoff:
		m = i18n.MoveReasonNoLongerOffered
	case intents.RefusePeersUnknown:
		m = i18n.MoveReasonPeersUnknown
	case intents.RefuseUnsupported:
		m = i18n.MoveReasonUnsupported
	case intents.RefusePeersStale:
		m = i18n.MoveReasonPeersStale
	}
	return loc.H(m)
}

// MoveErrorText is the inline text of a failed handoff intent: the refusal's text, the core's presentable detail (a park
// transfer the engine refused), or the generic "could not be moved".
func MoveErrorText(loc i18n.Localizer, err error) string {
	var r intents.HandoffRefusal
	if errors.As(err, &r) {
		return RefusalText(loc, r)
	}
	if p, ok := intents.Presentable(err); ok && p.Detail != "" {
		return p.Detail
	}
	return loc.H(i18n.MoveFailed)
}

// ---- the panel ----

// MoveChoice is a device of the panel.
type MoveChoice struct {
	ID string
	// Label is the device's name ("Phone (offline)" when offline); Kind its kind in words; Icon its kind's icon.
	Label, Kind string
	Icon        *ui.SVG
	Online      bool
}

// MoveChoices are the candidate devices: online ones first, then offline ones (disabled), each group in the core's order.
func MoveChoices(loc i18n.Localizer, a intents.HandoffAvailability) []MoveChoice {
	var on, off []MoveChoice
	for _, p := range a.Candidates {
		ch := MoveChoice{ID: p.Device.InstallationID, Label: p.Device.Name, Online: p.Online, Kind: loc.H(i18n.MoveKindComputer), Icon: kit.IconLaptop}
		if p.Device.Kind == "mobile" {
			ch.Kind, ch.Icon = loc.H(i18n.MoveKindPhone), kit.IconPhone
		}
		if p.Online {
			on = append(on, ch)
		} else {
			ch.Label = loc.H(i18n.MoveDeviceOffline, i18n.A("name", p.Device.Name))
			off = append(off, ch)
		}
	}
	return append(on, off...)
}

// InitialSelection is what the panel selects when it opens: the only online device when there is exactly one, else nothing.
func InitialSelection(choices []MoveChoice) map[string]bool {
	sel := map[string]bool{}
	var online []string
	for _, c := range choices {
		if c.Online {
			online = append(online, c.ID)
		}
	}
	if len(online) == 1 {
		sel[online[0]] = true
	}
	return sel
}

// Targets are the selected online devices, in the panel's order (an offline device is never sent).
func Targets(choices []MoveChoice, sel map[string]bool) []string {
	var out []string
	for _, c := range choices {
		if c.Online && sel[c.ID] {
			out = append(out, c.ID)
		}
	}
	return out
}

// ---- the source's status notice ----

// HandoffNotice is the status of this device's handoff, drawn above the content (it outlives the original call's card, which
// disappears once the call is parked).
type HandoffNotice struct {
	Variant kit.AlertVariant
	Icon    *ui.SVG
	Title   string
	// Busy: in progress (a spinner); CanCancel shows Cancel (CancelLabel, CancelAccess).
	Busy                      bool
	CanCancel                 bool
	CancelLabel, CancelAccess string
}

// DeviceName is the name of a device of the handoff inputs (any account), "another device" when unknown.
func DeviceName(loc i18n.Localizer, in intents.HandoffInputs, id string) string {
	for _, list := range in.Peers {
		for _, p := range list {
			if p.Device.InstallationID == id && p.Device.Name != "" {
				return p.Device.Name
			}
		}
	}
	return loc.H(i18n.MoveAnotherDevice)
}

// SourceNotice presents a source handoff: progress, then the outcome (the model removes it after its linger time).
func SourceNotice(loc i18n.Localizer, s intents.SourceHandoff, in intents.HandoffInputs) HandoffNotice {
	n := HandoffNotice{Variant: kit.AlertDefault, Icon: kit.IconMonitorUp}
	claimed := loc.H(i18n.MoveAnotherDevice)
	if d, ok := s.ClaimedBy.Get(); ok && d.Name != "" {
		claimed = d.Name
	}
	switch s.Phase {
	case intents.SourceParking:
		n.Title, n.Busy = loc.H(i18n.MoveStatusParking), true
	case intents.SourceOffering:
		var names []string
		for _, id := range s.Targets {
			names = append(names, DeviceName(loc, in, id))
		}
		n.Title, n.Busy = loc.H(i18n.MoveStatusRinging, i18n.A("devices", strings.Join(names, ", "))), true
		n.CanCancel = s.CanCancel
		n.CancelLabel, n.CancelAccess = loc.H(i18n.MoveCancel), loc.H(i18n.MoveStatusCancelAccess)
	case intents.SourceClaimed:
		n.Title, n.Busy = loc.H(i18n.MoveStatusAnswering, i18n.A("device", claimed)), true
	case intents.SourceTaken:
		n.Title, n.Icon = loc.H(i18n.MoveStatusTaken, i18n.A("device", claimed)), kit.IconCircleCheck
	case intents.SourceRetrieving:
		n.Title, n.Busy = loc.H(i18n.MoveStatusRetrieving), true
	case intents.SourceRetrieved:
		n.Variant, n.Icon = kit.AlertWarning, kit.IconPhoneIncoming
		n.Title = loc.H(backText(s.Retrieve))
	default:
		n.Variant, n.Icon = kit.AlertError, kit.IconCircleAlert
		n.Title = loc.H(failText(s.Failure))
		if s.Failure == intents.FailureTakenOrEnded || s.Failure == intents.FailureOrphan {
			n.Variant, n.Icon = kit.AlertDefault, kit.IconInfo // neutral: the call may well be on the other device
		}
	}
	return n
}

func backText(r intents.HandoffRetrieveReason) i18n.HandoffMsg {
	switch r {
	case intents.RetrieveExpired, intents.RetrieveNoAnswer:
		return i18n.MoveBackNobodyAnswered
	case intents.RetrieveDeclined:
		return i18n.MoveBackDeclined
	case intents.RetrieveCancelled:
		return i18n.MoveBackCancelled
	case intents.RetrieveTargetFailed:
		return i18n.MoveBackTargetFailed
	case intents.RetrieveOfferFailed:
		return i18n.MoveBackUnreachable
	}
	return i18n.MoveBack
}

func failText(f intents.HandoffFailure) i18n.HandoffMsg {
	switch f {
	case intents.FailureTransfer:
		return i18n.MoveFailTransfer
	case intents.FailureCallEnded:
		return i18n.MoveFailCallEnded
	case intents.FailureRemoteHungUp:
		return i18n.MoveFailRemoteHungUp
	case intents.FailureNoLine:
		return i18n.MoveFailNoLine
	case intents.FailureTakenOrEnded:
		return i18n.MoveFailTakenOrEnded
	case intents.FailureOrphan:
		return i18n.MoveFailOrphan
	}
	return i18n.MoveFailRetrieve
}

// ---- the target's takeover card ----

// TakeOverView is how an incoming handoff is presented: Ringing (the incoming card), Busy (claiming, connecting: a status on
// the card's place) or an Outcome (lost: shown briefly). Connected shows nothing: the call's own card has taken over.
type TakeOverView struct {
	Ringing bool
	Card    kit.IncomingCallProps
	Busy    bool
	Outcome string
	Text    string
}

// TakeOverOf presents an incoming handoff.
func TakeOverOf(loc i18n.Localizer, h intents.IncomingHandoff) TakeOverView {
	name := strings.TrimSpace(h.CallerName)
	if name == "" {
		name = h.CallerNumber
	}
	if name == "" {
		name = loc.T(i18n.UnknownCaller)
	}
	device := h.From.Name
	if device == "" {
		device = loc.H(i18n.MoveAnotherDevice)
	}
	switch h.Phase {
	case intents.TargetIncoming:
		address := h.CallerNumber
		if address == name {
			address = ""
		}
		p := kit.IncomingCallProps{
			CallID: "handoff:" + h.ID, Label: loc.H(i18n.TakeOverFrom, i18n.A("device", device)), Name: name, Address: address,
			AccessLabel: loc.H(i18n.TakeOverAnnouncement, i18n.A("device", device), i18n.A("name", name)),
			AnswerLabel: loc.H(i18n.TakeOver), DeclineLabel: loc.T(i18n.Decline),
			AnswerAccess:  loc.H(i18n.TakeOverCallFrom, i18n.A("name", name), i18n.A("device", device)),
			DeclineAccess: loc.Tr(i18n.DeclineCallFrom, i18n.A("name", name)),
		}
		if address != "" {
			p.AccessLabel += ", " + address
		}
		return TakeOverView{Ringing: true, Card: p}
	case intents.TargetClaiming, intents.TargetConnecting:
		return TakeOverView{Busy: true, Text: loc.H(i18n.TakingOver)}
	case intents.TargetLost:
		m := i18n.TakeOverLostUnavailable
		switch h.Lost {
		case intents.LostTakenElsewhere:
			m = i18n.TakeOverLostTaken
		case intents.LostCancelled:
			m = i18n.TakeOverLostCancelled
		case intents.LostFailed:
			m = i18n.TakeOverLostFailed
		case intents.LostEnded:
			m = i18n.TakeOverLostEnded
		}
		return TakeOverView{Outcome: loc.H(m), Text: name}
	}
	return TakeOverView{}
}

// HandoffRinging are the incoming handoffs that ring now (phase Incoming): the screens treat them like a ringing call
// (overlays and popups close, the window asks for attention).
func HandoffRinging(h intents.HandoffSnapshot) []string {
	var out []string
	for _, in := range h.Incoming {
		if in.Phase == intents.TargetIncoming {
			out = append(out, in.ID)
		}
	}
	slices.Sort(out)
	return out
}

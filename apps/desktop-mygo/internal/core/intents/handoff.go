package intents

import (
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

// Call handoff: move an active call to another device of the same account through provider call parking.
//
// SOURCE (the device with the call): Begin parks the call with the existing blind transfer (Store.Transfer) to the
// account's park template filled with a slot of its range. Only a SUCCEEDED transfer posts the offer (the core ends the
// source call itself). The gateway then tells (listings, see Observe) whether another device took it (claimed, then
// completed: Taken) or not (declined, expired, failed, or the user's Cancel while offered): then the source retrieves
// the call itself by calling the slot on the same account (Retrieving, then Retrieved). A failed transfer leaves the
// call as it is (Failed, FailureTransfer); a failed offer after a successful park retrieves at once.
//
// TARGET (another device): an offered handoff of the listing is an IncomingHandoff (the later UI rings). Accept claims
// it; the winner gets the slot, calls it on that account and posts complete once the call is ACTIVE (release when the
// call fails first). Decline posts decline. A handoff that leaves "offered" while it is shown is Lost with a reason.
//
// The model is the house pattern of SupervisedTransferModel: not safe for concurrent use (the CALL lane owns it), it
// blocks on the engine (Transfer, PlaceCallOn, HangUp) but never on the network: gateway work comes out as
// HandoffRequest values the caller runs elsewhere (the realtime client's handoff goroutine) and feeds back to Result.
// Time is the store's clock; the caller re-runs Reconcile at NextDeadline and after every state change. The zero value
// is ready.
//
// Privacy: the slot, the caller name and the caller number never leave the model except in HandoffRequest (to the
// gateway) and in the engine calls; every type here that holds them prints a redacted form (Format).

// Named timeouts of the handoff.
const (
	// The budget: a provider's parking timeout is typically 45 s; the parked party must be back on a device before it.
	//
	// HandoffGiveUp: after the offer was accepted, the source gives up on the gateway and retrieves the call when no
	// further state arrived within this time (the offer itself lives 20 s at the gateway).
	HandoffGiveUp = 25 * time.Second
	// HandoffClaimedWait: once another device claimed the call, the source waits this long for "completed" before it
	// retrieves. Longer than the gateway's claim deadline, so the source never gives up before the gateway does.
	HandoffClaimedWait = 15 * time.Second
	// HandoffGatewayClaimDeadline is the gateway's claim deadline: a claim not completed within it fails.
	HandoffGatewayClaimDeadline = 12 * time.Second
	// HandoffTakeoverSetupMax caps the takeover call's setup. The budget is counted from the first claim request, so that
	// claim, its retry, the setup and the empty-slot window (HandoffEmptySlot) all end before the gateway's claim deadline,
	// HandoffTakeoverMargin before it; an exhausted budget does not dial (release).
	HandoffTakeoverSetupMax = 8 * time.Second
	HandoffTakeoverMargin   = 500 * time.Millisecond
	// HandoffCallSetup bounds the retrieve call (source) until ACTIVE.
	HandoffCallSetup = 15 * time.Second
	// HandoffReplyWait is how long a gateway request's reply is waited for (the client's 3 s request timeout and a margin)
	// before the model goes on without it.
	HandoffReplyWait = 5 * time.Second
	// HandoffOfferLifetime and HandoffOfferMargin: an offer lives at most this long at the gateway. HandoffBlindRetrieveAfter:
	// after an offer whose reply was lost, the slot is not dialled until a listing showed no live offer of this device, its
	// cancel was confirmed (a 404 on the cancel: it is gone), or this long after the offer request was SENT: the offer's
	// lifetime, plus the claim deadline of a claim made just before it expired, plus a margin. List and cancel are retried
	// meanwhile; the call waits safely parked. A 409 on the cancel follows the claimed path.
	HandoffOfferLifetime = 20 * time.Second
	HandoffOfferMargin   = 2 * time.Second
	// HandoffRequestTimeout bounds one gateway request (the realtime client uses it): an offer whose exchange started can
	// still be committed this long after.
	HandoffRequestTimeout = 3 * time.Second
	// HandoffBlindRetrieveAfter is counted from the START of the offer's request exchange (HandoffReply.Started; the time
	// it was queued until that is known): 20 s + 12 s + 3 s + 2 s = 37 s.
	HandoffBlindRetrieveAfter = HandoffOfferLifetime + HandoffGatewayClaimDeadline + HandoffRequestTimeout + HandoffOfferMargin
	// HandoffCancelRetryMin and HandoffCancelRetryMax space the retries of an unconfirmed cancel of this device's own
	// initiative (2 s, 4 s, 8 s, 8 s ...; a 429's Retry-After when longer): at most about 10 cancels before the blind bound.
	HandoffCancelRetryMin = 2 * time.Second
	HandoffCancelRetryMax = 8 * time.Second
	// HandoffVerifyWait: an offer whose reply was lost may exist at the gateway; the source waits this long for a listing
	// that says (and cancels it) before it retrieves. A 409 on a claim waits as long for the listing that says why.
	HandoffVerifyWait = 5 * time.Second
	// HandoffEmptySlot: a retrieve call answered and ended within this time found an empty slot (the server answers an
	// empty slot and hangs up, without a SIP error): the other party hung up while parked.
	HandoffEmptySlot = 2 * time.Second
	// HandoffSlotReuse: a slot this device used is avoided for this long.
	HandoffSlotReuse = time.Minute
	// HandoffLinger: a finished source handoff or a lost/connected incoming one stays in the snapshot this long (for
	// the UI to show the outcome briefly), then it is removed.
	HandoffLinger = 5 * time.Second
	// HandoffMaxTargets is the gateway's limit of targets per offer.
	HandoffMaxTargets = 7
)

// HandoffRefusal is why a handoff cannot start or an action is refused. It is the error of the intents (and the
// unavailability reason of HandoffAvailability); the UI maps it to its own text.
type HandoffRefusal int

// HandoffRefusal values.
const (
	// HandoffAllowed: no refusal (availability only).
	HandoffAllowed HandoffRefusal = iota
	// RefuseCallNotActive: the call is unknown, ended, or not active (ringing, connecting).
	RefuseCallNotActive
	// RefuseTransferInProgress: a transfer of the call is in flight.
	RefuseTransferInProgress
	// RefuseNoAccount: the call's account is not a saved account linked to the hosted service, or (target) the
	// handoff's account is not usable on this device.
	RefuseNoAccount
	// RefuseNotConfigured: the account's park template or slot range is missing or invalid.
	RefuseNotConfigured
	// RefuseNotEnrolled: the realtime client is not enrolled.
	RefuseNotEnrolled
	// RefuseNoDevice: no other device is online.
	RefuseNoDevice
	// RefuseInvalidTargets: the chosen targets are empty, more than 7, repeated, or not online candidates.
	RefuseInvalidTargets
	// RefuseNoLine: the four calls of the core are in use (the retrieve or takeover call would have no line).
	RefuseNoLine
	// RefuseBusy: a handoff of this device is already in progress.
	RefuseBusy
	// RefuseNotCancellable: nothing to cancel, or the handoff left "offered" (claimed by another device).
	RefuseNotCancellable
	// RefuseUnknownHandoff: no such incoming handoff, or it is no longer ringing.
	RefuseUnknownHandoff
	// RefusePeersUnknown: the devices of the call's account are not known yet (not fetched, or the fetch failed).
	RefusePeersUnknown
	// RefuseUnsupported: the gateway has no handoff (its sync carries no handoff_revision, or a 404 paused it).
	RefuseUnsupported
	// RefusePeersStale: the devices the panel shows were fetched too long ago (HandoffPeersFresh): it refreshes first.
	RefusePeersStale
)

// HandoffPeersFresh is how recent the Move panel's devices must be for BeginHandoff to use them.
const HandoffPeersFresh = 15 * time.Second

var refusalText = [...]string{"allowed", "the call is not active", "a transfer is in progress", "no usable account",
	"park settings missing or invalid", "real time not enrolled", "no other device online", "invalid target devices",
	"no free line", "a handoff is already in progress", "the handoff can no longer be cancelled", "unknown handoff",
	"the devices of the account are not known yet", "the gateway has no handoff", "the devices must be checked again"}

// Error is a short English description (for logs and tests; the UI uses its own catalogue).
func (r HandoffRefusal) Error() string {
	if int(r) >= 0 && int(r) < len(refusalText) {
		return "handoff: " + refusalText[r]
	}
	return "handoff: refused"
}

// HandoffPeer is a candidate target device.
type HandoffPeer struct {
	Device domain.HandoffDevice
	Online bool
}

// HandoffInputs is what the realtime client and the preferences know, read by the caller (the app) for one decision.
type HandoffInputs struct {
	// Enrolled and InstallationID: the realtime client's enrolment.
	Enrolled       bool
	InstallationID string
	// Supported: the gateway supports handoff (RefuseUnsupported otherwise).
	Supported bool
	// Peers are the other installations of the hosted accounts the Move panel fetched (/v1/handoff/peers), by hosted
	// account id; an account absent from the map is not fetched yet. PeersFresh says which were fetched within
	// HandoffPeersFresh (BeginHandoff needs that). This device is skipped if listed. The availability does not depend on
	// them (the panel fetches them when it opens).
	Peers      map[string][]HandoffPeer
	PeersFresh map[string]bool
	// Links maps a local profile to its hosted account id (realtime links).
	Links map[domain.UUID]string
	// Park are the per-account park settings.
	Park map[domain.UUID]domain.ParkSettings
	// Party is the party the screens show for the call to hand off (their override: a retrieve, takeover or pickup call
	// dials a slot or a code); empty: the model's own record of its calls, else the core's remote URI. Personal data.
	Party string
}

// HandoffAvailability says whether a call can be handed off, and to which devices.
type HandoffAvailability struct {
	Available bool
	// Reason is the first unmet condition (HandoffAllowed when Available).
	Reason HandoffRefusal
	// Candidates are the other devices of the call's account (online or not); only online ones can be chosen.
	Candidates []HandoffPeer
	// Profile is the saved account of the call (when known).
	Profile domain.Option[domain.UUID]
}

type handoffPlan struct {
	profile domain.UUID
	account domain.AccountID
	hosted  string
	park    domain.ParkPlan
}

// HandoffAvailabilityFor decides whether `call` can be handed off now: the account has valid park settings and a
// hosted link, the realtime client is enrolled, another device is online, and the call is active (or locally held)
// with no transfer in progress. Pure; cheap.
func HandoffAvailabilityFor(st *state.AppState, rules Rules, call domain.CallID, in HandoffInputs) HandoffAvailability {
	a, _ := handoffAvailability(st, rules, call, in)
	return a
}

func handoffAvailability(st *state.AppState, rules Rules, call domain.CallID, in HandoffInputs) (HandoffAvailability, handoffPlan) {
	var out HandoffAvailability
	refuse := func(r HandoffRefusal) (HandoffAvailability, handoffPlan) {
		out.Reason = r
		return out, handoffPlan{}
	}
	c, ok := st.Calls[call]
	if !ok || c.State != domain.CallActive {
		return refuse(RefuseCallNotActive)
	}
	if !rules.CanStartTransfer(c.Transfer) {
		return refuse(RefuseTransferInProgress)
	}
	account, ok := c.Account.Get()
	if !ok {
		return refuse(RefuseNoAccount)
	}
	i := slices.IndexFunc(st.Profiles, func(p state.AccountProfile) bool { return p.EngineID == domain.Some(account) })
	if i < 0 {
		return refuse(RefuseNoAccount)
	}
	profile := st.Profiles[i].ID()
	out.Profile = domain.Some(profile)
	hosted := in.Links[profile]
	if hosted == "" {
		return refuse(RefuseNoAccount)
	}
	park, problem := in.Park[profile].Check()
	if problem != domain.ParkOK {
		return refuse(RefuseNotConfigured)
	}
	if !in.Enrolled || in.InstallationID == "" {
		return refuse(RefuseNotEnrolled)
	}
	if !in.Supported {
		return refuse(RefuseUnsupported)
	}
	for _, p := range in.Peers[hosted] {
		if p.Device.InstallationID != in.InstallationID {
			out.Candidates = append(out.Candidates, p)
		}
	}
	out.Available = true
	return out, handoffPlan{profile: profile, account: account, hosted: hosted, park: park}
}

// ---- source ----

// HandoffSourcePhase is where the handoff of this device's call stands.
type HandoffSourcePhase int

// HandoffSourcePhase values.
const (
	// SourceParking: the park transfer was sent; waiting for the core's outcome (about 5 s).
	SourceParking HandoffSourcePhase = iota
	// SourceOffering: the call is parked and offered to the targets (ringing there).
	SourceOffering
	// SourceClaimed: a target accepted and is connecting (ClaimedBy).
	SourceClaimed
	// SourceTaken: the other device has the call. Final.
	SourceTaken
	// SourceRetrieving: nobody took it (Retrieve says why); this device is calling the slot (RetrieveCall).
	SourceRetrieving
	// SourceRetrieved: the call is back on this device (RetrieveCall). Final.
	SourceRetrieved
	// SourceFailed: see Failure. Final.
	SourceFailed
)

// IsFinal reports Taken, Retrieved and Failed.
func (p HandoffSourcePhase) IsFinal() bool { return p >= SourceTaken && p != SourceRetrieving }

// HandoffFailure is why a source handoff failed.
type HandoffFailure int

// HandoffFailure values.
const (
	FailureNone HandoffFailure = iota
	// FailureTransfer: the park transfer failed: the original call is unchanged.
	FailureTransfer
	// FailureCallEnded: the call ended before it was parked.
	FailureCallEnded
	// FailureRetrieve: the retrieve call could not be placed, failed or was not answered in time; the call may still be
	// parked at the provider.
	FailureRetrieve
	// FailureRemoteHungUp: the retrieve call was answered and ended at once: the other party hung up while parked.
	FailureRemoteHungUp
	// FailureNoLine: no free line for the retrieve call.
	FailureNoLine
	// FailureTakenOrEnded: the retrieve call found the slot empty after another device had claimed the call: that
	// device may have taken it after all (its confirmation came too late), or the other party hung up. Neutral.
	FailureTakenOrEnded
	// FailureOrphan: neutral: the gateway listed an offer of this device that this device no longer knows (after a restart);
	// it was withdrawn. The slot is unknown here, so nothing was retrieved.
	FailureOrphan
)

// HandoffRetrieveReason is why the source retrieves the call.
type HandoffRetrieveReason int

// HandoffRetrieveReason values.
const (
	RetrieveNone HandoffRetrieveReason = iota
	// RetrieveDeclined: every target declined.
	RetrieveDeclined
	// RetrieveExpired: nobody answered within the offer's lifetime at the gateway (20 s).
	RetrieveExpired
	// RetrieveTargetFailed: the device that accepted could not connect.
	RetrieveTargetFailed
	// RetrieveCancelled: the user cancelled the offer.
	RetrieveCancelled
	// RetrieveOfferFailed: the offer could not be posted.
	RetrieveOfferFailed
	// RetrieveNoAnswer: the gateway gave no further state in time (HandoffGiveUp / HandoffClaimedWait).
	RetrieveNoAnswer
	// RetrieveParkUnknown: the call ended before the core reported the park transfer's outcome; it is probably parked,
	// so it is not offered but retrieved.
	RetrieveParkUnknown
)

// SourceHandoff is the handoff of this device's call. Party (the original remote URI) is personal data: Format redacts.
type SourceHandoff struct {
	// Call is the original call (ended by the core once parked).
	Call domain.CallID
	// Party is the original call's remote URI, to show the retrieve call as the original party (not the slot).
	Party   string
	Profile domain.UUID
	Targets []string
	Phase   HandoffSourcePhase
	// HandoffID is the gateway's id once the offer was accepted.
	HandoffID string
	ClaimedBy domain.Option[domain.HandoffDevice]
	Retrieve  HandoffRetrieveReason
	// RetrieveCall is the call to the slot (Retrieving, Retrieved, and some failures).
	RetrieveCall domain.Option[domain.CallID]
	Failure      HandoffFailure
	// CanCancel: Cancel is accepted now (offered, no cancel in flight).
	CanCancel bool
}

// Format redacts Party (every verb).
func (s SourceHandoff) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "SourceHandoff{call:%d phase:%d id:%s retrieve:%d failure:%d party:%s}", s.Call, s.Phase, s.HandoffID, s.Retrieve, s.Failure, domain.RedactedText)
}

// ---- target ----

// HandoffTargetPhase is where an incoming handoff stands.
type HandoffTargetPhase int

// HandoffTargetPhase values.
const (
	// TargetIncoming: offered to this device (ringing).
	TargetIncoming HandoffTargetPhase = iota
	// TargetClaiming: Accept posted the claim.
	TargetClaiming
	// TargetConnecting: the claim was won; this device is calling the slot (Call).
	TargetConnecting
	// TargetConnected: the call is here (Call); complete was posted. Final.
	TargetConnected
	// TargetLost: see Lost. Final.
	TargetLost
)

// HandoffLostReason is why an incoming handoff went away.
type HandoffLostReason int

// HandoffLostReason values.
const (
	LostNone HandoffLostReason = iota
	// LostTakenElsewhere: another device took the call (or won the claim).
	LostTakenElsewhere
	// LostCancelled: the source cancelled.
	LostCancelled
	// LostExpired: nobody answered in time, or the handoff left the listing.
	LostExpired
	// LostDeclined: every target declined.
	LostDeclined
	// LostFailed: this device won the claim but could not connect (or the claim failed).
	LostFailed
	// LostEnded: the takeover call was answered and ended at once (an empty slot: the other party hung up while parked).
	LostEnded
)

// IncomingHandoff is a handoff offered to this device. CallerName and CallerNumber are personal data: Format redacts.
type IncomingHandoff struct {
	ID string
	// AccountID is the hosted account; Profile the local account it maps to (none: Accept is refused).
	AccountID    string
	Profile      domain.Option[domain.UUID]
	From         domain.HandoffDevice
	CallerName   string
	CallerNumber string
	Phase        HandoffTargetPhase
	Lost         HandoffLostReason
	// Call is the takeover call (Connecting, Connected).
	Call domain.Option[domain.CallID]
}

// Format redacts the caller (every verb).
func (h IncomingHandoff) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "IncomingHandoff{%s phase:%d lost:%d caller:%s}", h.ID, h.Phase, h.Lost, domain.RedactedText)
}

// HandoffSnapshot is the model as the UI sees it (a copy).
type HandoffSnapshot struct {
	Source   domain.Option[SourceHandoff]
	Incoming []IncomingHandoff
	// Expected announces the retrieve or takeover call about to be placed (published BEFORE the engine call), so that the
	// screens show its party even in a snapshot that holds the new call before the handoff knows its id.
	Expected []HandoffExpectation
}

// HandoffExpectation is a call about to be dialled by the handoff: Dial is what is dialled (the slot), URI the original
// party (source) or Name and Number (target). Personal data: Format redacts.
type HandoffExpectation struct {
	Dial, URI, Name, Number string
}

// Format redacts (every verb).
func (HandoffExpectation) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffExpectation{"+domain.RedactedText+"}")
}

// HandoffParty is who a retrieve or takeover call really is with (its dialled URI is the park slot). Personal data:
// Format redacts.
type HandoffParty struct {
	// URI is the original remote URI (source side); Name and Number the gateway's caller fields (target side).
	URI, Name, Number string
}

// Format redacts (every verb).
func (HandoffParty) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffParty{"+domain.RedactedText+"}")
}

// PartyFor says whether `call` is a retrieve or takeover call placed by the handoff and who it is with: the screens show
// that instead of the call's remote URI (the slot). Only while the handoff is in the snapshot (it lingers 5 s after the
// outcome): a screen that needs it longer keeps its own copy keyed by the call id.
func (s HandoffSnapshot) PartyFor(call domain.CallID) (HandoffParty, bool) {
	if src, ok := s.Source.Get(); ok && src.RetrieveCall == domain.Some(call) {
		return HandoffParty{URI: src.Party}, true
	}
	for _, in := range s.Incoming {
		if in.Call == domain.Some(call) {
			return HandoffParty{Name: in.CallerName, Number: in.CallerNumber}, true
		}
	}
	return HandoffParty{}, false
}

// ---- gateway requests ----

// HandoffRequest is gateway work the model asks for. Action 0 is an offer (the Offer* fields). Seq identifies the
// reply (HandoffResult). Slot, OfferName and OfferNumber are personal data: Format redacts.
type HandoffRequest struct {
	Seq       uint64
	Action    domain.HandoffAction
	HandoffID string
	// offer
	AccountID   string
	Targets     []string
	Slot        string
	OfferName   string
	OfferNumber string
	// Refresh asks for the gateway listing now (no other field is used).
	Refresh bool
}

// IsOffer reports an offer.
func (r HandoffRequest) IsOffer() bool { return r.Action == 0 && !r.Refresh }

// Format redacts (every verb).
func (r HandoffRequest) Format(f fmt.State, _ rune) {
	what := "offer"
	if !r.IsOffer() {
		what = r.Action.String()
	}
	_, _ = fmt.Fprintf(f, "HandoffRequest{%d %s %s %s}", r.Seq, what, r.HandoffID, domain.RedactedText)
}

// HandoffResult is the gateway's reply to request Seq.
type HandoffResult struct {
	Seq   uint64
	Reply domain.HandoffReply
}

// ---- the model ----

type sourceSession struct {
	pub          SourceHandoff
	account      domain.AccountID
	slot         string
	callerName   string
	callerNumber string
	plan         domain.ParkPlan
	hosted       string
	offerSeq     uint64
	cancelSeq    uint64
	cancelByUser bool
	cancelWhy    HandoffRetrieveReason
	// offerUnsure: the offer's reply was lost; the listing says whether the gateway has it.
	offerUnsure bool
	// retryCancel: a cancel of this device's own initiative must be sent again (its answer was not a confirmation).
	retryCancel bool
	offerSentAt domain.Timestamp
	// offerReqSeq is the offer request's sequence, kept to read its start time from a reply that arrives late.
	offerReqSeq uint64
	// cancelRetries counts the unconfirmed cancels (their spacing).
	cancelRetries int
	giveUpAt      domain.Timestamp
	deadline      domain.Option[domain.Timestamp]
	retrieveAt    domain.Timestamp
	wasClaimed    bool
	// known are the calls present at Begin; sawIncoming: a new incoming call on the account appeared since (the parked
	// party may ring back when the provider's parking timeout fires).
	known       map[domain.CallID]bool
	sawIncoming bool
	answeredAt  domain.Option[domain.Timestamp]
	doneAt      domain.Timestamp
}

type targetSession struct {
	pub        IncomingHandoff
	claimSeq   uint64
	claimTries int
	claimAt    domain.Timestamp
	// conflict: the claim was answered 409; the next listing says why (taken, cancelled, expired). lastState is the state
	// the latest listing gave (0: not listed yet).
	conflict      bool
	lastState     domain.HandoffState
	completeSeq   uint64
	completeTries int
	deadline      domain.Option[domain.Timestamp]
	doneAt        domain.Timestamp
}

type slotUse struct {
	profile domain.UUID
	slot    string
}

// HandoffModel is the call handoff state machine of this device (both roles). See the package comment above.
type HandoffModel struct {
	// Rand returns a uniform number in [0, n); nil uses math/rand/v2. Tests set it.
	Rand func(n uint64) uint64

	source   *sourceSession
	incoming []*targetSession
	seen     map[string]bool
	used     map[slotUse]domain.Timestamp
	seq      uint64
	// orphans are the source records of this device already withdrawn (Observe).
	orphans map[string]bool
	// expect is the call about to be dialled (HandoffSnapshot.Expected).
	expect *HandoffExpectation
	// parties are the real parties of the retrieve and takeover calls this model placed (their remote URI is the slot),
	// kept while the call is in the state: moving such a call again offers the real caller.
	parties map[domain.CallID]HandoffExpectation

	// OnAnnounce, when set, is called with the model's snapshot right before a retrieve or takeover call is placed (the
	// app publishes it, so the call's party is known before the call can appear in a snapshot). Same goroutine.
	OnAnnounce func(HandoffSnapshot)
}

// Format redacts the whole model (it holds the slot and the callers).
func (*HandoffModel) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffModel{<redacted>}")
}

func (m *HandoffModel) nextSeq() uint64 {
	m.seq++
	return m.seq
}

func at(t domain.Timestamp, d time.Duration) domain.Timestamp {
	return domain.Timestamp(t.Millis() + d.Milliseconds())
}

// Snapshot is a copy of the current handoffs.
func (m *HandoffModel) Snapshot() HandoffSnapshot {
	var s HandoffSnapshot
	if m.source != nil {
		p := m.source.pub
		p.Targets = slices.Clone(p.Targets)
		s.Source = domain.Some(p)
	}
	for _, t := range m.incoming {
		s.Incoming = append(s.Incoming, t.pub)
	}
	if m.expect != nil {
		s.Expected = []HandoffExpectation{*m.expect}
	}
	return s
}

// placeAnnounced places a call to dial on account, announcing its party first (OnAnnounce). Blocks on the engine.
func (m *HandoffModel) placeAnnounced(store *Store, account domain.AccountID, e HandoffExpectation) (domain.CallID, error) {
	m.expect = &e
	if m.OnAnnounce != nil {
		m.OnAnnounce(m.Snapshot())
	}
	id, err := store.PlaceCallOn(account, e.Dial)
	m.expect = nil
	if err == nil {
		if m.parties == nil {
			m.parties = map[domain.CallID]HandoffExpectation{}
		}
		m.parties[id] = e
	}
	return id, err
}

// partyURIOf is a name-address of a caller name and number ("" when both are empty).
func partyURIOf(name, number string) string {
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
		return ""
	case name == "":
		return "<tel:" + number + ">"
	}
	return `"` + name + `" <tel:` + number + ">"
}

// Busy reports a source handoff that is not final.
func (m *HandoffModel) Busy() bool { return m.source != nil && !m.source.pub.Phase.IsFinal() }

// NextDeadline is when Reconcile must run again at the latest (none: nothing timed is pending).
func (m *HandoffModel) NextDeadline() domain.Option[domain.Timestamp] {
	var best domain.Option[domain.Timestamp]
	take := func(t domain.Timestamp) {
		if b, ok := best.Get(); !ok || t < b {
			best = domain.Some(t)
		}
	}
	if s := m.source; s != nil {
		switch {
		case s.pub.Phase.IsFinal():
			take(at(s.doneAt, HandoffLinger))
		case s.pub.Phase == SourceRetrieving:
			if a, ok := s.answeredAt.Get(); ok {
				take(at(a, HandoffEmptySlot))
			} else {
				take(at(s.retrieveAt, HandoffCallSetup))
			}
		default:
			if d, ok := s.deadline.Get(); ok {
				take(d)
			}
		}
	}
	for _, t := range m.incoming {
		if t.pub.Phase == TargetConnected || t.pub.Phase == TargetLost {
			take(at(t.doneAt, HandoffLinger))
		} else if d, ok := t.deadline.Get(); ok {
			take(d)
		}
	}
	return best
}

// partyOf derives the caller name and number the offer shows on the targets from a remote URI: the display name (none
// when there is only an address) and the user part of the address.
func partyOf(store *Store, uri string) (name, number string) {
	address := present.RemotePartyAddress(uri)
	number = address
	if i := strings.IndexByte(address, '@'); i >= 0 {
		number = address[:i]
	}
	name = present.RemotePartyName(store.Localizer(), uri)
	if name == address || name == present.RemotePartyName(store.Localizer(), "") {
		name = ""
	}
	return SanitizeHandoffText(name, 128), SanitizeHandoffText(number, 64)
}

// SanitizeHandoffText is the gateway's rule for caller texts, applied before the offer (a refusal would come after the call
// is parked): characters of the categories Cc, Cf, Zl and Zp are removed, the rest is cut to max characters.
func SanitizeHandoffText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return strings.TrimSpace(s)
}

// pickSlot chooses a slot at random among those this device did not use on that account in the last minute (all of
// them when every slot was used).
func (m *HandoffModel) pickSlot(profile domain.UUID, plan domain.ParkPlan, now domain.Timestamp) string {
	random := m.Rand
	if random == nil {
		random = rand.Uint64N
	}
	for k, t := range m.used {
		if now.Millis()-t.Millis() >= HandoffSlotReuse.Milliseconds() {
			delete(m.used, k)
		}
	}
	size := plan.Size()
	fresh := func(i uint64) bool { _, recent := m.used[slotUse{profile, plan.Slot(i)}]; return !recent }
	if size <= 4096 {
		var free []uint64
		for i := range size {
			if fresh(i) {
				free = append(free, i)
			}
		}
		if len(free) > 0 {
			return plan.Slot(free[random(uint64(len(free)))])
		}
	} else {
		for range 64 {
			if i := random(size); fresh(i) {
				return plan.Slot(i)
			}
		}
	}
	return plan.Slot(random(size))
}

// Begin hands `call` off to `targets` (installation ids of online candidates): it checks the availability, that a line
// is free for a later retrieve, picks a slot and sends the park transfer. The transfer's error (engine) is returned as
// is; refusals are a HandoffRefusal. Blocks on the engine.
func (m *HandoffModel) Begin(store *Store, call domain.CallID, targets []string, in HandoffInputs) error {
	if m.Busy() {
		return RefuseBusy
	}
	st := store.State()
	av, plan := handoffAvailability(st, store.cfg.Rules, call, in)
	if !av.Available {
		return av.Reason
	}
	if _, fetched := in.Peers[plan.hosted]; !fetched || !in.PeersFresh[plan.hosted] {
		return RefusePeersStale // the panel refreshes the devices first
	}
	if len(targets) == 0 || len(targets) > HandoffMaxTargets {
		return RefuseInvalidTargets
	}
	for i, t := range targets {
		if slices.Contains(targets[:i], t) || !slices.ContainsFunc(av.Candidates, func(p HandoffPeer) bool { return p.Online && p.Device.InstallationID == t }) {
			return RefuseInvalidTargets
		}
	}
	if len(st.LiveCalls()) >= engine.MaxCalls {
		return RefuseNoLine
	}
	now := store.Clock().Now()
	slot := m.pickSlot(plan.profile, plan.park, now)
	previous := st.Calls[call].Transfer
	if err := store.Transfer(call, plan.park.ParkDestination(slot)); err != nil {
		return err
	}
	// As TransferAttended: the call shows "Requested" at once, so that an older final outcome (a failed earlier
	// transfer) is not read as this park's outcome before the core's REQUESTED event arrives.
	requested := domain.Some(domain.NewTransferProgress(domain.PhaseRequested))
	store.update(func(st *state.AppState) {
		if c, ok := st.Calls[call]; ok && c.Transfer == previous {
			c.Transfer = requested
			st.Calls[call] = c
		}
	})
	if m.used == nil {
		m.used = map[slotUse]domain.Timestamp{}
	}
	m.used[slotUse{plan.profile, slot}] = now
	// the real party: the screens' override, else this model's record of its own retrieve or takeover call, else the core's
	// remote URI (which for those calls is the slot)
	party := st.Calls[call].RemoteURI
	if p, ok := m.parties[call]; ok {
		party = p.URI
		if party == "" {
			party = partyURIOf(p.Name, p.Number)
		}
	}
	if in.Party != "" {
		party = in.Party
	}
	name, number := partyOf(store, party)
	if strings.TrimSpace(party) == "" {
		// the retrieve call must still show a party, never the slot
		party = partyURIOf(store.Localizer().T(i18n.UnknownCaller), "")
	}
	known := map[domain.CallID]bool{}
	for id := range st.Calls {
		known[id] = true
	}
	m.source = &sourceSession{
		pub:     SourceHandoff{Call: call, Party: party, Profile: plan.profile, Targets: slices.Clone(targets), Phase: SourceParking},
		account: plan.account, slot: slot, callerName: name, callerNumber: number, plan: plan.park, hosted: plan.hosted, known: known,
	}
	return nil
}

// Cancel withdraws the offer (only while offered and no other cancel is in flight). The retrieve follows the gateway's
// answer (Result). Refused once a target claimed the call.
func (m *HandoffModel) Cancel(store *Store) ([]HandoffRequest, error) {
	s := m.source
	if s == nil || !s.pub.CanCancel {
		return nil, RefuseNotCancellable
	}
	return m.cancelOffer(store.Clock().Now(), true, RetrieveCancelled), nil
}

// cancelOffer withdraws the offer; why is the retrieve reason once the gateway confirms. The reply is waited for
// HandoffReplyWait (a deadline in the future: the timer never spins while it is in flight).
func (m *HandoffModel) cancelOffer(now domain.Timestamp, byUser bool, why HandoffRetrieveReason) []HandoffRequest {
	s := m.source
	s.pub.CanCancel = false
	s.cancelByUser, s.cancelWhy = byUser, why
	s.cancelSeq = m.nextSeq()
	s.deadline = domain.Some(at(now, HandoffReplyWait))
	return []HandoffRequest{{Seq: s.cancelSeq, Action: domain.HandoffCancel, HandoffID: s.pub.HandoffID}}
}

// retrieve calls the slot on the source's account. Blocks on the engine.
func (m *HandoffModel) retrieve(store *Store, why HandoffRetrieveReason) {
	s := m.source
	now := store.Clock().Now()
	s.pub.Retrieve, s.pub.CanCancel, s.deadline = why, false, domain.None[domain.Timestamp]()
	fail := func(f HandoffFailure) {
		s.pub.Phase, s.pub.Failure, s.doneAt = SourceFailed, f, now
	}
	st := store.State()
	if len(st.LiveCalls()) >= engine.MaxCalls {
		fail(FailureNoLine)
		return
	}
	// The account of the call at Begin, resolved again: a routing plan may have re-added the engine account.
	account := s.account
	if i := slices.IndexFunc(st.Profiles, func(p state.AccountProfile) bool { return p.ID() == s.pub.Profile }); i >= 0 {
		if id, ok := st.Profiles[i].EngineID.Get(); ok {
			account = id
		}
	}
	id, err := m.placeAnnounced(store, account, HandoffExpectation{Dial: s.slot, URI: s.pub.Party})
	if err != nil {
		fail(FailureRetrieve)
		return
	}
	s.pub.Phase, s.pub.RetrieveCall, s.retrieveAt = SourceRetrieving, domain.Some(id), now
}

// Accept claims an incoming handoff (refused without a usable account or a free line). The local account is resolved
// again from in.Links (the listing may have arrived while the links were unknown). Blocks on nothing.
func (m *HandoffModel) Accept(store *Store, handoffID string, in HandoffInputs) ([]HandoffRequest, error) {
	t := m.target(handoffID)
	if t == nil || t.pub.Phase != TargetIncoming {
		return nil, RefuseUnknownHandoff
	}
	for profile, hosted := range in.Links {
		if hosted == t.pub.AccountID {
			t.pub.Profile = domain.Some(profile)
		}
	}
	st := store.State()
	if _, ok := m.engineAccount(st, t.pub.Profile); !ok {
		return nil, RefuseNoAccount
	}
	if len(st.LiveCalls()) >= engine.MaxCalls {
		return nil, RefuseNoLine
	}
	t.pub.Phase = TargetClaiming
	t.claimTries, t.claimAt, t.conflict = 1, store.Clock().Now(), false
	t.claimSeq = m.nextSeq()
	return []HandoffRequest{{Seq: t.claimSeq, Action: domain.HandoffClaim, HandoffID: handoffID}}, nil
}

// Decline declines an incoming handoff: it leaves the snapshot at once and is never shown again.
func (m *HandoffModel) Decline(store *Store, handoffID string) ([]HandoffRequest, error) {
	t := m.target(handoffID)
	if t == nil || t.pub.Phase != TargetIncoming {
		return nil, RefuseUnknownHandoff
	}
	m.incoming = slices.DeleteFunc(m.incoming, func(x *targetSession) bool { return x == t })
	return []HandoffRequest{{Seq: m.nextSeq(), Action: domain.HandoffDecline, HandoffID: handoffID}}, nil
}

func (m *HandoffModel) target(id string) *targetSession {
	for _, t := range m.incoming {
		if t.pub.ID == id {
			return t
		}
	}
	return nil
}

func (m *HandoffModel) engineAccount(st *state.AppState, profile domain.Option[domain.UUID]) (domain.AccountID, bool) {
	id, ok := profile.Get()
	if !ok {
		return 0, false
	}
	i := slices.IndexFunc(st.Profiles, func(p state.AccountProfile) bool { return p.ID() == id })
	if i < 0 {
		return 0, false
	}
	return st.Profiles[i].EngineID.Get()
}

func (m *HandoffModel) lose(t *targetSession, why HandoffLostReason, now domain.Timestamp) {
	t.pub.Phase, t.pub.Lost, t.doneAt, t.deadline = TargetLost, why, now, domain.None[domain.Timestamp]()
}

func lostReason(s domain.HandoffState) HandoffLostReason {
	switch s {
	case domain.HandoffCancelled:
		return LostCancelled
	case domain.HandoffExpired:
		return LostExpired
	case domain.HandoffDeclined:
		return LostDeclined
	}
	return LostTakenElsewhere // claimed, completed or failed by another device
}

// Observe applies a gateway listing. installationID is this device; resolve maps a hosted account id to the local
// profile linked to it. Blocks on the engine only to hang up a takeover call whose claim the gateway dropped.
func (m *HandoffModel) Observe(store *Store, list []domain.HandoffRecord, installationID string, resolve func(hosted string) domain.Option[domain.UUID]) []HandoffRequest {
	now := store.Clock().Now()
	var out []HandoffRequest
	if s := m.source; s != nil && s.offerUnsure && s.pub.Phase == SourceOffering && s.pub.HandoffID == "" {
		// The offer's reply was lost: the listing says whether the gateway has it. A live one is this device's, adopted
		// and withdrawn (a claimed one is followed as claimed); none: the offer never committed, retrieve.
		i := slices.IndexFunc(list, func(r domain.HandoffRecord) bool {
			return r.Role == domain.HandoffSourceRole && r.AccountID == s.hosted &&
				(r.State == domain.HandoffOffered || r.State == domain.HandoffClaimed || r.State == domain.HandoffCompleted)
		})
		s.offerUnsure = false
		switch {
		case i < 0:
			m.retrieve(store, RetrieveOfferFailed)
		case list[i].State == domain.HandoffCompleted:
			// another device took it meanwhile: moved, nothing to dial (the slot is empty)
			s.pub.HandoffID, s.wasClaimed = list[i].ID, true
			s.pub.Phase, s.pub.ClaimedBy, s.doneAt, s.deadline = SourceTaken, list[i].ClaimedBy, now, domain.None[domain.Timestamp]()
		case list[i].State == domain.HandoffOffered:
			s.pub.HandoffID = list[i].ID
			out = append(out, m.cancelOffer(now, false, RetrieveOfferFailed)...)
		default:
			s.pub.HandoffID = list[i].ID
			s.pub.Phase, s.pub.ClaimedBy, s.wasClaimed = SourceClaimed, list[i].ClaimedBy, true
			s.deadline = domain.Some(at(now, HandoffClaimedWait))
		}
	}
	if s := m.source; s != nil && s.pub.HandoffID != "" && (s.pub.Phase == SourceOffering || s.pub.Phase == SourceClaimed) {
		if i := slices.IndexFunc(list, func(r domain.HandoffRecord) bool {
			return r.ID == s.pub.HandoffID && r.Role == domain.HandoffSourceRole
		}); i >= 0 {
			out = append(out, m.observeSource(store, list[i], now)...)
		}
	}
	// A live offer of this device that this device does not follow (a lost reply, a restart) is withdrawn: nobody may claim
	// a slot this device is not watching. Once per offer; a neutral notice only when this device has no record at all.
	for _, r := range list {
		if r.Role != domain.HandoffSourceRole || r.State != domain.HandoffOffered || m.orphans[r.ID] {
			continue
		}
		if s := m.source; s != nil && s.pub.HandoffID == r.ID && (s.pub.Phase == SourceOffering || s.pub.Phase == SourceClaimed) {
			continue
		}
		if m.orphans == nil {
			m.orphans = map[string]bool{}
		}
		m.orphans[r.ID] = true
		out = append(out, HandoffRequest{Seq: m.nextSeq(), Action: domain.HandoffCancel, HandoffID: r.ID})
		if m.source == nil {
			m.source = &sourceSession{pub: SourceHandoff{Phase: SourceFailed, Failure: FailureOrphan, HandoffID: r.ID}, doneAt: now}
		}
	}
	for id := range m.orphans {
		if !slices.ContainsFunc(list, func(r domain.HandoffRecord) bool { return r.ID == id }) {
			delete(m.orphans, id)
		}
	}
	listed := map[string]bool{}
	for _, r := range list {
		if r.Role != domain.HandoffTargetRole {
			continue
		}
		listed[r.ID] = true
		t := m.target(r.ID)
		if t != nil {
			t.lastState = r.State
			if t.pub.Phase == TargetIncoming && r.State == domain.HandoffOffered {
				t.deadline = domain.Some(expiryOf(now, r.ExpiresIn))
			}
		}
		switch {
		case t == nil:
			if r.State == domain.HandoffOffered && !m.seen[r.ID] {
				if m.seen == nil {
					m.seen = map[string]bool{}
				}
				m.seen[r.ID] = true
				var profile domain.Option[domain.UUID]
				if resolve != nil {
					profile = resolve(r.AccountID)
				}
				m.incoming = append(m.incoming, &targetSession{pub: IncomingHandoff{ID: r.ID, AccountID: r.AccountID, Profile: profile,
					From: r.From, CallerName: r.CallerName, CallerNumber: r.CallerNumber, Phase: TargetIncoming},
					deadline: domain.Some(expiryOf(now, r.ExpiresIn))})
			}
		case t.pub.Phase == TargetIncoming && r.State != domain.HandoffOffered:
			m.lose(t, lostReason(r.State), now)
		case t.pub.Phase == TargetClaiming && t.conflict && r.State != domain.HandoffOffered:
			// the claim was refused (409): this listing says why
			m.lose(t, lostReason(r.State), now)
		case t.pub.Phase == TargetConnecting:
			mine := r.State == domain.HandoffClaimed && (!r.ClaimedBy.IsSome() || r.ClaimedBy.Unwrap().InstallationID == installationID || installationID == "")
			if !mine && r.State != domain.HandoffCompleted {
				id, hasCall := t.pub.Call.Get()
				c, inState := store.State().Calls[id]
				if hasCall && inState && c.State == domain.CallActive {
					// The gateway failed the claim but the call is up (a listing applied before the reconcile job): it is
					// real; keep it. complete would be refused.
					t.pub.Phase, t.doneAt, t.deadline = TargetConnected, now, domain.None[domain.Timestamp]()
					continue
				}
				// The gateway gave up on this claim (deadline): the source retrieves; the takeover must not compete.
				if hasCall && inState && !c.IsEnded() {
					_ = store.HangUp(id)
				}
				m.lose(t, LostFailed, now)
			}
		}
	}
	for _, t := range m.incoming {
		if (t.pub.Phase == TargetIncoming || t.pub.Phase == TargetClaiming && t.conflict) && !listed[t.pub.ID] {
			m.lose(t, LostExpired, now)
		}
	}
	for id := range m.seen {
		if !listed[id] && m.target(id) == nil {
			delete(m.seen, id)
		}
	}
	return out
}

func (m *HandoffModel) observeSource(store *Store, r domain.HandoffRecord, now domain.Timestamp) []HandoffRequest {
	s := m.source
	switch r.State {
	case domain.HandoffOffered:
		return nil
	case domain.HandoffClaimed:
		if s.pub.Phase == SourceOffering {
			s.pub.Phase, s.pub.ClaimedBy, s.pub.CanCancel, s.wasClaimed = SourceClaimed, r.ClaimedBy, false, true
			s.deadline = domain.Some(at(now, HandoffClaimedWait))
		}
	case domain.HandoffCompleted:
		s.pub.Phase, s.pub.CanCancel, s.doneAt, s.deadline = SourceTaken, false, now, domain.None[domain.Timestamp]()
		if r.ClaimedBy.IsSome() {
			s.pub.ClaimedBy = r.ClaimedBy
		}
	case domain.HandoffFailed:
		m.retrieve(store, RetrieveTargetFailed)
	case domain.HandoffDeclined:
		m.retrieve(store, RetrieveDeclined)
	case domain.HandoffExpired:
		m.retrieve(store, RetrieveExpired)
	case domain.HandoffCancelled:
		m.retrieve(store, RetrieveCancelled)
	}
	return nil
}

// Result applies the gateway's reply to a request. Blocks on the engine (retrieve and takeover calls).
func (m *HandoffModel) Result(store *Store, res HandoffResult) []HandoffRequest {
	now := store.Clock().Now()
	reply := res.Reply
	if s := m.source; s != nil && res.Seq != 0 {
		switch res.Seq {
		case s.offerReqSeq:
			if reply.Started > s.offerSentAt {
				s.offerSentAt = reply.Started // the blind bound counts from the start of the exchange
			}
			if s.offerSeq == 0 {
				// a reply after the model gave up waiting for it (an overdue reply): a committed offer is adopted and withdrawn
				if reply.Status == domain.HandoffOK && s.pub.Phase == SourceOffering && s.pub.HandoffID == "" {
					s.offerUnsure, s.pub.HandoffID = false, reply.HandoffID
					return m.cancelOffer(now, false, RetrieveOfferFailed)
				}
				return nil
			}
			s.offerSeq = 0
			if s.pub.Phase != SourceOffering {
				return nil
			}
			switch reply.Status {
			case domain.HandoffOK:
				s.pub.HandoffID, s.pub.CanCancel = reply.HandoffID, true
				s.deadline = domain.Some(s.giveUpAt) // set when the offer was sent
				return nil
			case domain.HandoffUnreachable:
				// Not a definite refusal: the gateway may have committed it. Ask for the listing first (Observe).
				return m.offerUnsure(now)
			}
			m.retrieve(store, RetrieveOfferFailed)
			return nil
		case s.cancelSeq:
			s.cancelSeq = 0
			if s.pub.Phase != SourceOffering {
				return nil
			}
			why := s.cancelWhy
			switch {
			case reply.Status == domain.HandoffOK:
				m.retrieve(store, why)
			case reply.Status == domain.HandoffConflict:
				// Claimed (or finished) meanwhile: the handoff is live; the listing says what happened; keep following, bounded
				// by the blind bound too.
				s.wasClaimed = true
				s.deadline = domain.Some(min(at(now, HandoffClaimedWait), m.safeAfter()))
				return []HandoffRequest{{Seq: m.nextSeq(), Refresh: true}}
			case s.cancelByUser:
				// Not cancelled (unknown or refused): the offer still runs; the user may try again.
				s.pub.CanCancel = true
				s.deadline = domain.Some(max(s.giveUpAt, at(now, time.Second)))
			case reply.Status == domain.HandoffRejected || now >= m.safeAfter():
				// 404: the gateway no longer has it; or the offer has expired at the gateway by now: the slot is safe
				m.retrieve(store, why)
			default:
				// not confirmed: the offer may still live; send the cancel again later, the call stays parked
				s.retryCancel = true
				wait := min(HandoffCancelRetryMin<<min(s.cancelRetries, 4), HandoffCancelRetryMax)
				wait = max(wait, time.Duration(reply.RetryAfter)*time.Millisecond)
				s.cancelRetries++
				s.deadline = domain.Some(min(at(now, wait), m.safeAfter()))
			}
			return nil
		}
	}
	for _, t := range m.incoming {
		if res.Seq != 0 && res.Seq == t.completeSeq {
			t.completeSeq = 0
			if reply.Status == domain.HandoffUnreachable && t.completeTries < 2 {
				t.completeTries++
				t.completeSeq = m.nextSeq()
				return []HandoffRequest{{Seq: t.completeSeq, Action: domain.HandoffComplete, HandoffID: t.pub.ID}}
			}
			return nil // a 409 (claim deadline passed) leaves the call as it is: it is real
		}
		if res.Seq == 0 || res.Seq != t.claimSeq {
			continue
		}
		t.claimSeq = 0
		if t.pub.Phase != TargetClaiming {
			return nil
		}
		switch {
		case reply.Status == domain.HandoffOK:
			return m.takeOver(store, t, reply.Slot, now)
		case reply.Status == domain.HandoffConflict:
			// refused: the listing says why (taken, cancelled, expired): the latest one when it already moved on, else the next
			// one (bounded by HandoffVerifyWait)
			if t.lastState != 0 && t.lastState != domain.HandoffOffered {
				m.lose(t, lostReason(t.lastState), now)
				return nil
			}
			t.conflict = true
			t.deadline = domain.Some(at(now, HandoffVerifyWait))
			return []HandoffRequest{{Seq: m.nextSeq(), Refresh: true}}
		case reply.Status == domain.HandoffUnreachable && t.claimTries < 2:
			// A won claim may repeat before its deadline (the gateway answers the same slot): retry once.
			t.claimTries++
			t.claimSeq = m.nextSeq()
			return []HandoffRequest{{Seq: t.claimSeq, Action: domain.HandoffClaim, HandoffID: t.pub.ID}}
		default:
			m.lose(t, LostFailed, now)
		}
		return nil
	}
	return nil
}

// takeOver places the takeover call to the won slot. Blocks on the engine.
func (m *HandoffModel) takeOver(store *Store, t *targetSession, slot string, now domain.Timestamp) []HandoffRequest {
	release := []HandoffRequest{{Seq: m.nextSeq(), Action: domain.HandoffRelease, HandoffID: t.pub.ID}}
	st := store.State()
	account, ok := m.engineAccount(st, t.pub.Profile)
	if !ok || len(st.LiveCalls()) >= engine.MaxCalls || !domain.ValidHandoffSlot(slot) {
		m.lose(t, LostFailed, now)
		return release
	}
	// The setup budget: claim, retry, setup and the empty-slot window end before the gateway's claim deadline.
	end := at(t.claimAt, HandoffGatewayClaimDeadline-HandoffEmptySlot-HandoffTakeoverMargin)
	budget := min(time.Duration(end.Millis()-now.Millis())*time.Millisecond, HandoffTakeoverSetupMax)
	if budget <= 0 {
		m.lose(t, LostFailed, now)
		return release
	}
	if strings.TrimSpace(t.pub.CallerName) == "" && strings.TrimSpace(t.pub.CallerNumber) == "" {
		// the gateway allows both empty: the takeover call must still show a party, never the slot
		t.pub.CallerName = store.Localizer().T(i18n.UnknownCaller)
	}
	id, err := m.placeAnnounced(store, account, HandoffExpectation{Dial: slot, Name: t.pub.CallerName, Number: t.pub.CallerNumber})
	if err != nil {
		m.lose(t, LostFailed, now)
		return release
	}
	t.pub.Phase, t.pub.Call = TargetConnecting, domain.Some(id)
	t.deadline = domain.Some(at(now, budget))
	return nil
}

// HandoffExpiryMargin is added to a listing's expires_in before an incoming offer is dropped locally.
const HandoffExpiryMargin = 2 * time.Second

func expiryOf(now domain.Timestamp, expiresIn uint64) domain.Timestamp {
	return at(now, time.Duration(min(expiresIn, 3600))*time.Second+HandoffExpiryMargin)
}

// safeAfter is when an offer of this device, and a claim made just before it expired, are surely over (from its sending).
func (m *HandoffModel) safeAfter() domain.Timestamp {
	return at(m.source.offerSentAt, HandoffBlindRetrieveAfter)
}

// offerUnsure follows an offer whose reply was lost: ask for the listing, wait HandoffVerifyWait for it.
func (m *HandoffModel) offerUnsure(now domain.Timestamp) []HandoffRequest {
	s := m.source
	s.offerUnsure = true
	s.deadline = domain.Some(min(at(now, HandoffVerifyWait), m.safeAfter()))
	return []HandoffRequest{{Seq: m.nextSeq(), Refresh: true}}
}

// Reconcile follows the calls and the clock: the park transfer's outcome, the retrieve and takeover calls, the
// deadlines and the end of the lingering outcomes. Call it after every state change and at NextDeadline. Blocks on the
// engine.
func (m *HandoffModel) Reconcile(store *Store) []HandoffRequest {
	now := store.Clock().Now()
	st := store.State()
	for id := range m.parties {
		if _, ok := st.Calls[id]; !ok {
			delete(m.parties, id)
		}
	}
	var out []HandoffRequest
	if s := m.source; s != nil {
		out = append(out, m.reconcileSource(store, st, now)...)
	}
	for _, t := range slices.Clone(m.incoming) {
		switch t.pub.Phase {
		case TargetClaiming:
			if t.conflict && now >= t.deadline.UnwrapOr(now+1) {
				m.lose(t, LostExpired, now) // no listing said why in time
			}
		case TargetConnecting:
			id := t.pub.Call.Unwrap()
			c, ok := st.Calls[id]
			switch {
			case ok && c.State == domain.CallActive && c.StartTime.IsSome():
				// complete only once the call survived the empty-slot window (an empty slot is answered, then hung up)
				start := c.StartTime.Unwrap()
				if now.Millis()-start.Millis() >= HandoffEmptySlot.Milliseconds() {
					t.pub.Phase, t.doneAt, t.deadline = TargetConnected, now, domain.None[domain.Timestamp]()
					t.completeTries, t.completeSeq = 1, m.nextSeq()
					out = append(out, HandoffRequest{Seq: t.completeSeq, Action: domain.HandoffComplete, HandoffID: t.pub.ID})
				} else {
					t.deadline = domain.Some(at(start, HandoffEmptySlot))
				}
			case ok && c.IsEnded():
				why := LostFailed
				if c.StartTime.IsSome() {
					why = LostEnded // answered and ended within the window: an empty slot
				}
				m.lose(t, why, now)
				out = append(out, HandoffRequest{Seq: m.nextSeq(), Action: domain.HandoffRelease, HandoffID: t.pub.ID})
			case now >= t.deadline.UnwrapOr(now+1):
				// Not active in time (or the call never appeared in the state).
				if ok {
					_ = store.HangUp(id)
				}
				m.lose(t, LostFailed, now)
				out = append(out, HandoffRequest{Seq: m.nextSeq(), Action: domain.HandoffRelease, HandoffID: t.pub.ID})
			}
		case TargetIncoming:
			// listings stopped: the offer has expired at the gateway by now (its expires_in and a margin)
			if d, ok := t.deadline.Get(); ok && now >= d {
				m.lose(t, LostExpired, now)
			}
		case TargetConnected, TargetLost:
			if now >= at(t.doneAt, HandoffLinger) {
				m.incoming = slices.DeleteFunc(m.incoming, func(x *targetSession) bool { return x == t })
			}
		}
	}
	return out
}

func (m *HandoffModel) reconcileSource(store *Store, st *state.AppState, now domain.Timestamp) []HandoffRequest {
	s := m.source
	switch s.pub.Phase {
	case SourceParking:
		c, ok := st.Calls[s.pub.Call]
		var phase domain.TransferPhase
		if ok {
			if t, has := c.Transfer.Get(); has {
				phase = t.Phase
			}
		}
		switch {
		case phase == domain.PhaseSucceeded:
			s.pub.Phase = SourceOffering
			s.offerSeq = m.nextSeq()
			s.offerReqSeq = s.offerSeq
			s.offerSentAt = now                                 // the start of the exchange replaces it when the reply says (Result)
			s.giveUpAt = at(now, HandoffGiveUp)                 // counted from the request, so a slow reply cannot stretch it
			s.deadline = domain.Some(at(now, HandoffReplyWait)) // until the reply
			return []HandoffRequest{{Seq: s.offerSeq, AccountID: s.hosted, Targets: slices.Clone(s.pub.Targets), Slot: s.slot,
				OfferName: s.callerName, OfferNumber: s.callerNumber}}
		case phase == domain.PhaseFailed:
			s.pub.Phase, s.pub.Failure, s.doneAt = SourceFailed, FailureTransfer, now
		case phase == domain.PhaseOutcomeUnknown:
			m.retrieve(store, RetrieveParkUnknown)
		case !ok || c.IsEnded():
			s.pub.Phase, s.pub.Failure, s.doneAt = SourceFailed, FailureCallEnded, now
		}
	case SourceOffering, SourceClaimed:
		m.noteIncoming(st)
		d, ok := s.deadline.Get()
		if !ok || now < d {
			return nil
		}
		// Every branch below makes progress (a new future deadline or a new phase): the timer never re-arms on the past.
		switch {
		case s.offerSeq != 0:
			// the offer's reply is overdue: as a lost reply
			s.offerSeq = 0
			return m.offerUnsure(now)
		case s.offerUnsure && now >= m.safeAfter():
			// no listing came, but the offer has expired at the gateway by now: the slot is safe
			s.offerUnsure = false
			m.retrieve(store, RetrieveOfferFailed)
		case s.offerUnsure:
			// no listing yet: ask again; the call stays parked
			s.deadline = domain.Some(min(at(now, HandoffVerifyWait), m.safeAfter()))
			return []HandoffRequest{{Seq: m.nextSeq(), Refresh: true}}
		case s.retryCancel && now >= m.safeAfter():
			s.retryCancel = false
			m.retrieve(store, s.cancelWhy)
		case s.retryCancel:
			s.retryCancel = false
			return m.cancelOffer(now, false, s.cancelWhy)
		case s.cancelSeq != 0 && s.cancelByUser:
			// the user's cancel is unanswered: forget it, the offer still runs; the user may try again
			s.cancelSeq, s.pub.CanCancel = 0, true
			s.deadline = domain.Some(max(s.giveUpAt, at(now, time.Second)))
		case s.cancelSeq != 0 && now >= m.safeAfter():
			s.cancelSeq = 0
			m.retrieve(store, s.cancelWhy)
		case s.cancelSeq != 0:
			// the cancel's answer is overdue: send it again; the call stays parked
			s.cancelSeq = 0
			return m.cancelOffer(now, false, s.cancelWhy)
		case s.pub.Phase == SourceOffering && s.pub.HandoffID != "" && !s.wasClaimed:
			// Give up: withdraw the offer first (best effort) so no target claims a slot this device is about to call.
			return m.cancelOffer(now, false, RetrieveNoAnswer)
		default:
			m.retrieve(store, RetrieveNoAnswer)
		}
	case SourceRetrieving:
		m.noteIncoming(st)
		id := s.pub.RetrieveCall.Unwrap()
		c, ok := st.Calls[id]
		switch {
		case ok && c.IsEnded():
			start, answered := c.StartTime.Get()
			end := c.EndTime.UnwrapOr(now)
			switch {
			case !answered:
				s.pub.Phase, s.pub.Failure = SourceFailed, FailureRetrieve
			case end.Millis()-start.Millis() < HandoffEmptySlot.Milliseconds() && (s.wasClaimed || s.sawIncoming):
				// the slot was empty, but another device had claimed the call, or the parked party rang back here (the
				// provider's parking timeout): neutral, not "the other party hung up"
				s.pub.Phase, s.pub.Failure = SourceFailed, FailureTakenOrEnded
			case end.Millis()-start.Millis() < HandoffEmptySlot.Milliseconds():
				s.pub.Phase, s.pub.Failure = SourceFailed, FailureRemoteHungUp
			default:
				s.pub.Phase = SourceRetrieved
			}
			s.doneAt = now
		case ok && c.State == domain.CallActive && c.StartTime.IsSome():
			start := c.StartTime.Unwrap()
			s.answeredAt = domain.Some(start)
			if now.Millis()-start.Millis() >= HandoffEmptySlot.Milliseconds() {
				s.pub.Phase, s.doneAt = SourceRetrieved, now
			}
		case now >= at(s.retrieveAt, HandoffCallSetup):
			// Not answered in time (or the call never appeared in the state).
			if ok {
				_ = store.HangUp(id)
			}
			s.pub.Phase, s.pub.Failure, s.doneAt = SourceFailed, FailureRetrieve, now
		}
	default: // final
		if now >= at(s.doneAt, HandoffLinger) {
			m.source = nil
		}
	}
	return nil
}

// noteIncoming records a new incoming call on the source's account (the parked party ringing back after the provider's
// parking timeout). The model leaves it alone: it rings and is answered as any call.
func (m *HandoffModel) noteIncoming(st *state.AppState) {
	s := m.source
	for id, c := range st.Calls {
		if !s.known[id] && c.Direction == domain.DirectionIncoming && c.Account == domain.Some(s.account) {
			s.sawIncoming = true
		}
	}
}

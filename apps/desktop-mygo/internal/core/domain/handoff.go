package domain

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// Vocabulary of the call handoff between devices of one account (the hosted gateway's /v1/handoff/* endpoints): the
// call is parked at the SIP provider, the gateway carries the offer and arbitrates "first accepted claim wins".
//
// Personal data. The park slot, the caller name and the caller number never reach a log, a receipt, a snapshot file or
// persistent storage. The types below that carry them print a redacted form with every fmt verb (Format); never log a
// field of theirs directly.

// HandoffState is the gateway state of a handoff.
type HandoffState int

// HandoffState values (the zero value is not a state).
const (
	HandoffOffered HandoffState = 1 + iota
	HandoffClaimed
	HandoffCompleted
	HandoffFailed
	HandoffDeclined
	HandoffCancelled
	HandoffExpired
)

var handoffStateWire = [...]string{"", "offered", "claimed", "completed", "failed", "declined", "cancelled", "expired"}

// HandoffStateFromWire reads the wire text; false for anything else.
func HandoffStateFromWire(s string) (HandoffState, bool) {
	for i := 1; i < len(handoffStateWire); i++ {
		if handoffStateWire[i] == s {
			return HandoffState(i), true
		}
	}
	return 0, false
}

// String is the wire text ("HandoffState(n)" for anything else).
func (s HandoffState) String() string {
	if s >= HandoffOffered && s <= HandoffExpired {
		return handoffStateWire[s]
	}
	return "HandoffState(" + strconv.Itoa(int(s)) + ")"
}

// IsFinished reports a final state (everything but offered and claimed).
func (s HandoffState) IsFinished() bool { return s >= HandoffCompleted && s <= HandoffExpired }

// HandoffRole is what this device is for a handoff.
type HandoffRole int

// HandoffRole values.
const (
	HandoffSourceRole HandoffRole = 1 + iota
	HandoffTargetRole
)

// String is the wire text.
func (r HandoffRole) String() string {
	switch r {
	case HandoffSourceRole:
		return "source"
	case HandoffTargetRole:
		return "target"
	}
	return "HandoffRole(" + strconv.Itoa(int(r)) + ")"
}

// HandoffDevice is a device of the gateway (installation id, user-visible name, "desktop" or "mobile").
type HandoffDevice struct {
	InstallationID string
	Name           string
	Kind           string
}

// HandoffRecord is one handoff of /v1/handoff/list. The listing never carries the slot. CallerName and CallerNumber are
// personal data: Format redacts them.
type HandoffRecord struct {
	ID           string
	AccountID    string
	Role         HandoffRole
	State        HandoffState
	From         HandoffDevice
	CallerName   string
	CallerNumber string
	ClaimedBy    Option[HandoffDevice]
	// ExpiresIn is the gateway's remaining time of the current state, in seconds.
	ExpiresIn uint64
}

// Format prints the id, role and state only (every verb).
func (r HandoffRecord) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffRecord{"+r.ID+" "+r.Role.String()+" "+r.State.String()+" caller:"+RedactedText+"}")
}

// HandoffAction is a gateway request on an existing handoff.
type HandoffAction int

// HandoffAction values.
const (
	HandoffClaim HandoffAction = 1 + iota
	HandoffComplete
	HandoffRelease
	HandoffDecline
	HandoffCancel
)

// String is the path element of the endpoint ("claim", ...).
func (a HandoffAction) String() string {
	switch a {
	case HandoffClaim:
		return "claim"
	case HandoffComplete:
		return "complete"
	case HandoffRelease:
		return "release"
	case HandoffDecline:
		return "decline"
	case HandoffCancel:
		return "cancel"
	}
	return "HandoffAction(" + strconv.Itoa(int(a)) + ")"
}

// HandoffStatus is the outcome class of a gateway request.
type HandoffStatus int

// HandoffStatus values.
const (
	// HandoffOK: 2xx with a valid body.
	HandoffOK HandoffStatus = iota
	// HandoffConflict: 409 (handoff_unavailable, or handoff_active for an offer).
	HandoffConflict
	// HandoffRejected: 400, 403 or 404 (invalid request, wrong role, unknown handoff).
	HandoffRejected
	// HandoffUnreachable: the outcome is unknown: transport error, timeout, 401, 429, 5xx, an invalid body, no enrolment
	// yet, or the client stopped. The request may or may not have been applied.
	HandoffUnreachable
)

// String names the status.
func (s HandoffStatus) String() string {
	switch s {
	case HandoffOK:
		return "ok"
	case HandoffConflict:
		return "conflict"
	case HandoffRejected:
		return "rejected"
	case HandoffUnreachable:
		return "unreachable"
	}
	return "HandoffStatus(" + strconv.Itoa(int(s)) + ")"
}

// HandoffReply is the result of a gateway request. Slot (claim only) is personal data: Format redacts it.
type HandoffReply struct {
	Status HandoffStatus
	// HandoffID is the new handoff of an accepted offer.
	HandoffID string
	// Slot is the retrieve dial string of a won claim.
	Slot string
	// State is the state the gateway reported (complete, release, decline, cancel), when it did.
	State Option[HandoffState]
	// Started is when the request exchange started (0: it was never sent: refused before, queue full, stopped).
	Started Timestamp
	// RetryAfter is a 429's Retry-After (0 otherwise).
	RetryAfter int64 // milliseconds
}

// Format prints the status and the handoff id only (every verb).
func (r HandoffReply) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "HandoffReply{"+r.Status.String()+" "+r.HandoffID+"}")
}

// ValidHandoffSlot is the gateway's slot rule: 1 to 32 characters of 0-9 * # +.
func ValidHandoffSlot(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c == '*' || c == '#' || c == '+') {
			return false
		}
	}
	return true
}

// ---- per-account park settings ----

// ParkSettings are the two per-account settings of the handoff, as the user typed them: the park transfer template
// (contains "{slot}", e.g. "8{slot}") and the slot range ("first-last", e.g. "701-720"). Both empty (the default) means
// the feature is off for the account. Not personal data (a provider configuration).
type ParkSettings struct {
	Template string
	Slots    string
}

// ParkSlotToken is the placeholder of the template.
const ParkSlotToken = "{slot}"

// ParkProblem is why ParkSettings are not usable.
type ParkProblem int

// ParkProblem values.
const (
	// ParkOK: valid.
	ParkOK ParkProblem = iota
	// ParkNotConfigured: both settings are empty (the feature is off).
	ParkNotConfigured
	// ParkTemplateMissing / ParkSlotsMissing: one setting is set, the other is empty.
	ParkTemplateMissing
	ParkSlotsMissing
	// ParkTemplateInvalid: no "{slot}", another brace, a space or control character, or longer than 64 bytes.
	ParkTemplateInvalid
	// ParkSlotsInvalid: not "first-last" with 1 to 9 digits each (no leading zero), first <= last.
	ParkSlotsInvalid
)

// ParkPlan is valid ParkSettings, ready to use.
type ParkPlan struct {
	template    string
	first, last uint64
}

// Check validates the settings (spaces around each value are ignored).
func (s ParkSettings) Check() (ParkPlan, ParkProblem) {
	t, r := strings.TrimSpace(s.Template), strings.TrimSpace(s.Slots)
	switch {
	case t == "" && r == "":
		return ParkPlan{}, ParkNotConfigured
	case t == "":
		return ParkPlan{}, ParkTemplateMissing
	case r == "":
		return ParkPlan{}, ParkSlotsMissing
	}
	rest := strings.ReplaceAll(t, ParkSlotToken, "")
	if !strings.Contains(t, ParkSlotToken) || len(t) > 64 || strings.ContainsAny(rest, "{}") ||
		strings.ContainsFunc(t, func(c rune) bool { return unicode.IsControl(c) || unicode.IsSpace(c) }) {
		return ParkPlan{}, ParkTemplateInvalid
	}
	a, b, ok := strings.Cut(r, "-")
	first, ok1 := parkNumber(a)
	last, ok2 := parkNumber(b)
	if !ok || !ok1 || !ok2 || first > last {
		return ParkPlan{}, ParkSlotsInvalid
	}
	return ParkPlan{template: t, first: first, last: last}, ParkOK
}

func parkNumber(s string) (uint64, bool) {
	if s == "" || len(s) > 9 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}

// Size is the number of slots of the range.
func (p ParkPlan) Size() uint64 { return p.last - p.first + 1 }

// Slot is the retrieve dial string of the i-th slot of the range (0 <= i < Size).
func (p ParkPlan) Slot(i uint64) string { return strconv.FormatUint(p.first+i, 10) }

// ParkDestination is the blind-transfer destination that parks the call in slot.
func (p ParkPlan) ParkDestination(slot string) string {
	return strings.ReplaceAll(p.template, ParkSlotToken, slot)
}

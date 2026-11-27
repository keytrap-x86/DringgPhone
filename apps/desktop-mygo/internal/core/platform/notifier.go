package platform

import (
	"slices"
	"strconv"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

// Notification categories.
const (
	IncomingCategory = "org.dringg.call.incoming"
	MissedCategory   = "org.dringg.call.missed"
)

// IncomingID is the notification identifier of an incoming call: "incoming.<call>".
func IncomingID(call domain.CallID) string { return "incoming." + strconv.Itoa(int(call)) }

// MissedID is the notification identifier of a missed call: "missed.<call>".
func MissedID(call domain.CallID) string { return "missed." + strconv.Itoa(int(call)) }

// NotificationAuthorization is the permission to show system notifications. The zero value is NotDetermined.
type NotificationAuthorization int

// NotificationAuthorization values.
const (
	// AuthNotDetermined: not asked yet (or cannot be known).
	AuthNotDetermined NotificationAuthorization = iota
	AuthAuthorized
	AuthDenied
	// AuthUnavailable: no way to show system notifications here.
	AuthUnavailable
)

// NotificationKind is the kind of a notification.
type NotificationKind int

// NotificationKind values.
const (
	// NotificationIncomingCall shows Answer and Decline actions.
	NotificationIncomingCall NotificationKind = iota
	// NotificationMissedCall is passive, no actions.
	NotificationMissedCall
)

// NotificationLevel is the interruption level.
type NotificationLevel int

// NotificationLevel values.
const (
	LevelActive NotificationLevel = iota
	LevelPassive
)

// NotificationContent is a plain-text notification. Title and body are already sanitised (presentation text).
type NotificationContent struct {
	Identifier string
	Title      string
	Body       string
	Kind       NotificationKind
	Call       domain.CallID
	Level      NotificationLevel
	PlaysSound bool
}

// Category is the category constant of the notification's kind. An out-of-range Kind has NO category (""): the
// notification then offers no Answer/Decline actions, which is safer than showing an unknown kind as an incoming call.
func (c NotificationContent) Category() string {
	switch c.Kind {
	case NotificationIncomingCall:
		return IncomingCategory
	case NotificationMissedCall:
		return MissedCategory
	}
	return ""
}

// NotificationActionKind is the kind of a NotificationAction.
type NotificationActionKind int

// NotificationActionKind values.
const (
	ActionAnswer NotificationActionKind = iota
	ActionDecline
	// ActionOpen: the notification body was clicked.
	ActionOpen
)

// NotificationAction is what the user did with a notification; routed to the store by the platform package. Build it
// with AnswerAction, DeclineAction or OpenAction. Comparable; Call is only meaningful for Answer and Decline.
type NotificationAction struct {
	Kind NotificationActionKind
	Call domain.CallID
}

// AnswerAction is Answer(call).
func AnswerAction(call domain.CallID) NotificationAction {
	return NotificationAction{Kind: ActionAnswer, Call: call}
}

// DeclineAction is Decline(call).
func DeclineAction(call domain.CallID) NotificationAction {
	return NotificationAction{Kind: ActionDecline, Call: call}
}

// OpenAction is Open.
func OpenAction() NotificationAction { return NotificationAction{Kind: ActionOpen} }

// Notifier shows toasts (Windows) / `org.freedesktop.Notifications` (Linux). Implementations must be safe for
// concurrent use.
type Notifier interface {
	Authorization() NotificationAuthorization
	// RequestAuthorization shows the system prompt if needed; returns the resulting status.
	RequestAuthorization() NotificationAuthorization
	Post(content NotificationContent)
	// Remove removes both delivered and pending notifications.
	Remove(identifiers []string)
}

// FakeNotifier records everything the app asks of the system. Safe for concurrent use (one mutex); the zero value is
// ready.
type FakeNotifier struct {
	mu           sync.Mutex
	posted       []NotificationContent
	removed      []string
	authRequests int
	status       domain.Option[NotificationAuthorization]
	grant        domain.Option[NotificationAuthorization]
}

// NewFakeNotifier returns an empty fake.
func NewFakeNotifier() *FakeNotifier { return &FakeNotifier{} }

// SetStatus sets the authorization status the fake reports.
func (f *FakeNotifier) SetStatus(s NotificationAuthorization) {
	f.mu.Lock()
	f.status = domain.Some(s)
	f.mu.Unlock()
}

// SetGrant sets what RequestAuthorization resolves to when the status is NotDetermined.
func (f *FakeNotifier) SetGrant(s NotificationAuthorization) {
	f.mu.Lock()
	f.grant = domain.Some(s)
	f.mu.Unlock()
}

// Posted returns a copy of everything posted, in order.
func (f *FakeNotifier) Posted() []NotificationContent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.posted)
}

// Removed returns a copy of every removed identifier, in order.
func (f *FakeNotifier) Removed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.removed)
}

// AuthRequests is the number of RequestAuthorization calls.
func (f *FakeNotifier) AuthRequests() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.authRequests
}

// Live lists the identifiers posted and not removed since (one entry per post, in order).
func (f *FakeNotifier) Live() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var live []string
	for _, p := range f.posted {
		if !slices.Contains(f.removed, p.Identifier) {
			live = append(live, p.Identifier)
		}
	}
	return live
}

// Authorization is the configured status, NotDetermined by default.
func (f *FakeNotifier) Authorization() NotificationAuthorization {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status.UnwrapOr(AuthNotDetermined)
}

// RequestAuthorization counts the request; if the status is NotDetermined it becomes the configured grant
// (Authorized by default).
func (f *FakeNotifier) RequestAuthorization() NotificationAuthorization {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authRequests++
	if f.status.UnwrapOr(AuthNotDetermined) == AuthNotDetermined {
		f.status = domain.Some(f.grant.UnwrapOr(AuthAuthorized))
	}
	return f.status.UnwrapOr(AuthNotDetermined)
}

// Post records the notification.
func (f *FakeNotifier) Post(content NotificationContent) {
	f.mu.Lock()
	f.posted = append(f.posted, content)
	f.mu.Unlock()
}

// Remove records the removed identifiers.
func (f *FakeNotifier) Remove(identifiers []string) {
	f.mu.Lock()
	f.removed = append(f.removed, identifiers...)
	f.mu.Unlock()
}

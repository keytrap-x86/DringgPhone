package present

import (
	"slices"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// Decides, from state changes, which notifications to post and remove. Holds no OS knowledge: it produces
// [NotifierCommand]s which [CallNotifier.Execute] runs against a platform.Notifier in order, so a removal can never
// overtake the post it belongs to. Ported from `CallNotifier.swift` (decision logic only) through Rust
// `presentation/notifications.rs`.

// NotifierCommandKind is the kind of a [NotifierCommand].
type NotifierCommandKind int

// NotifierCommandKind values.
const (
	// CommandRequestAuthorization asks the OS for permission (once, lazily).
	CommandRequestAuthorization NotifierCommandKind = iota
	// CommandPost posts Content.
	CommandPost
	// CommandRemove removes the notifications with IDs.
	CommandRemove
)

// NotifierCommand is one thing to do against the notification centre. Content is only meaningful for
// CommandPost and IDs for CommandRemove.
type NotifierCommand struct {
	Kind    NotifierCommandKind
	Content platform.NotificationContent
	IDs     []string
}

// CallNotifier tracks which notifications are shown. Not safe for concurrent use (one observer goroutine). Build it
// with [NewCallNotifier]; the zero value is also ready (its maps are created on first use, authorization NotDetermined).
type CallNotifier struct {
	authorization platform.NotificationAuthorization
	// posted are the incoming notifications currently shown.
	posted                 map[domain.CallID]struct{}
	notifiedMissed         map[domain.CallID]struct{}
	authorizationRequested bool
}

// NewCallNotifier is a notifier that has not asked for permission yet.
func NewCallNotifier() *CallNotifier {
	return &CallNotifier{
		authorization:  platform.AuthNotDetermined,
		posted:         map[domain.CallID]struct{}{},
		notifiedMissed: map[domain.CallID]struct{}{},
	}
}

// lazyInit makes the zero value usable.
func (n *CallNotifier) lazyInit() {
	if n.posted == nil {
		n.posted = map[domain.CallID]struct{}{}
	}
	if n.notifiedMissed == nil {
		n.notifiedMissed = map[domain.CallID]struct{}{}
	}
}

// Authorization is the last known authorization.
func (n *CallNotifier) Authorization() platform.NotificationAuthorization { return n.authorization }

// NotificationsOff: whether the system may show notifications; true hides nothing in the app, it only drives the
// settings hint.
func (n *CallNotifier) NotificationsOff() bool { return n.authorization == platform.AuthDenied }

// ensureAuthorization asks for permission the first time an account is registered. Nothing is asked at launch and a
// denial is never asked again.
func (n *CallNotifier) ensureAuthorization(s *state.AppState, out []NotifierCommand) []NotifierCommand {
	if n.authorizationRequested {
		return out
	}
	for _, a := range s.Accounts {
		if a.Registration == domain.RegistrationRegistered {
			n.authorizationRequested = true
			return append(out, NotifierCommand{Kind: CommandRequestAuthorization})
		}
	}
	return out
}

// StateDidChange is the commands a state change calls for. accountTitle names the account of a call (already a
// display string; it is sanitised here); nil means "no title".
func (n *CallNotifier) StateDidChange(loc i18n.Localizer, old, new *state.AppState,
	accountTitle func(domain.CallInfo) domain.Option[string]) []NotifierCommand {
	n.lazyInit()
	out := []NotifierCommand{}
	out = n.ensureAuthorization(new, out)

	// Ringing now -> post once.
	for _, call := range new.CallList() {
		if _, shown := n.posted[call.ID]; call.State == domain.CallIncoming && !shown {
			n.posted[call.ID] = struct{}{}
			body := loc.T(i18n.IncomingCall)
			if accountTitle != nil {
				if title, ok := accountTitle(call).Get(); ok {
					if account := SanitizeDefault(title); account != "" {
						body = loc.Tr(i18n.IncomingCallOnAccount, i18n.A("account", account))
					}
				}
			}
			out = append(out, NotifierCommand{Kind: CommandPost, Content: platform.NotificationContent{
				Identifier: platform.IncomingID(call.ID),
				Title:      CallerNameFromURI(loc, call.RemoteURI),
				Body:       body,
				Kind:       platform.NotificationIncomingCall,
				Call:       call.ID,
				Level:      platform.LevelActive,
				PlaysSound: true,
			}})
		}
	}

	// No longer ringing for any reason (answered, declined, cancelled, removed): take the notification away. The
	// ids go in ascending order (Rust BTreeSet).
	var stale []domain.CallID
	for id := range n.posted {
		if c, ok := new.Calls[id]; !ok || c.State != domain.CallIncoming {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		slices.Sort(stale)
		ids := make([]string, 0, len(stale))
		for _, id := range stale {
			delete(n.posted, id)
			ids = append(ids, platform.IncomingID(id))
		}
		out = append(out, NotifierCommand{Kind: CommandRemove, IDs: ids})
	}

	// Missed: passive notification, once per call.
	for _, missed := range new.MissedCalls {
		if _, done := n.notifiedMissed[missed.ID]; !done {
			n.notifiedMissed[missed.ID] = struct{}{}
			out = append(out, NotifierCommand{Kind: CommandPost, Content: platform.NotificationContent{
				Identifier: platform.MissedID(missed.ID),
				Title:      loc.T(i18n.MissedCall),
				Body:       CallerNameFromURI(loc, missed.RemoteURI),
				Kind:       platform.NotificationMissedCall,
				Call:       missed.ID,
				Level:      platform.LevelPassive,
				PlaysSound: false,
			}})
		}
	}
	// Acknowledged on the Calls view: the delivered missed-call notifications are no longer needed.
	if len(new.MissedCalls) == 0 && len(old.MissedCalls) > 0 {
		ids := make([]string, 0, len(old.MissedCalls))
		for _, m := range old.MissedCalls {
			ids = append(ids, platform.MissedID(m.ID))
		}
		out = append(out, NotifierCommand{Kind: CommandRemove, IDs: ids})
	}
	return out
}

// Execute runs the commands in order. A post is delivered only when the notifier is authorized (a still
// undetermined authorization is re-read first).
func (n *CallNotifier) Execute(commands []NotifierCommand, notifier platform.Notifier) {
	for _, c := range commands {
		switch c.Kind {
		case CommandRequestAuthorization:
			n.authorization = notifier.RequestAuthorization()
		case CommandPost:
			if n.authorization == platform.AuthNotDetermined {
				n.authorization = notifier.Authorization()
			}
			if n.authorization == platform.AuthAuthorized {
				notifier.Post(c.Content)
			}
		case CommandRemove:
			notifier.Remove(c.IDs)
		}
	}
}

// Process is StateDidChange + Execute.
func (n *CallNotifier) Process(loc i18n.Localizer, old, new *state.AppState,
	accountTitle func(domain.CallInfo) domain.Option[string], notifier platform.Notifier) {
	n.Execute(n.StateDidChange(loc, old, new, accountTitle), notifier)
}

// RefreshAuthorization re-reads the status (the user may have changed it in the system settings). Cheap; call when
// the app activates.
func (n *CallNotifier) RefreshAuthorization(notifier platform.Notifier) {
	n.authorization = notifier.Authorization()
}

// PresentationDecision is whether a notification may be shown as a system banner while the app is running.
type PresentationDecision int

// PresentationDecision values.
const (
	ShowBannerAndSound PresentationDecision = iota
	ShowQuietly
	Suppress
)

// DecidePresentation: incoming calls are already shown in the window when the app is frontmost and a window is
// key; otherwise the banner is shown. Missed calls are always shown quietly.
func DecidePresentation(kind platform.NotificationKind, appIsActive, hasKeyWindow bool) PresentationDecision {
	if kind == platform.NotificationMissedCall {
		return ShowQuietly
	}
	if appIsActive && hasKeyWindow {
		return Suppress
	}
	return ShowBannerAndSound
}

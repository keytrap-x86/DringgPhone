package present

import (
	"slices"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

const nCall = domain.CallID(7)

const alice = "\"Alice\" <sip:alice@example.com>"

func titleWork(domain.CallInfo) domain.Option[string] { return domain.Some("Work") }
func titleNone(domain.CallInfo) domain.Option[string] { return domain.None[string]() }

type nrig struct {
	n      *CallNotifier
	center *platform.FakeNotifier
	state  *state.AppState
}

func newNRig() *nrig {
	return &nrig{n: NewCallNotifier(), center: platform.NewFakeNotifier(), state: state.NewAppState()}
}

func (r *nrig) feed(e domain.Event) { r.feedHandled(e, false) }

func (r *nrig) feedHandled(e domain.Event, handled bool) {
	if handled {
		if c, ok := e.(domain.CallStateEvent); ok {
			r.state.MarkUserHandled(c.Call)
		}
	}
	before := r.state.Clone()
	r.state = state.Reduce(r.state, e, t0)
	r.n.Process(en, before, r.state, titleWork, r.center)
}

func (r *nrig) register() {
	r.feed(domain.RegistrationEvent{Account: accT, State: domain.RegistrationRegistered, SipStatus: 200, Reason: "OK"})
}

func nCS(st domain.CallState, uri string, status int32, id domain.CallID) domain.Event {
	return domain.CallStateEvent{Call: id, Account: accT, State: st, Direction: domain.DirectionIncoming, RemoteURI: uri, SipStatus: status}
}

func postedIDs(c *platform.FakeNotifier) []string {
	out := []string{}
	for _, p := range c.Posted() {
		out = append(out, p.Identifier)
	}
	return out
}

// Rust: notifications.rs::authorization_not_requested_until_first_registered_account
// CORE-301
func TestAuthorizationNotRequestedUntilFirstRegisteredAccount(t *testing.T) {
	r := newNRig()
	r.feed(domain.RegistrationEvent{Account: accT, State: domain.RegistrationInProgress})
	eq(t, r.center.AuthRequests(), 0, "nothing at launch or while registering")
	r.register()
	eq(t, r.center.AuthRequests(), 1)
	eq(t, r.n.Authorization(), platform.AuthAuthorized)
	r.feed(domain.RegistrationEvent{Account: 2, State: domain.RegistrationRegistered, SipStatus: 200})
	eq(t, r.center.AuthRequests(), 1, "asked once")
}

// Rust: notifications.rs::denial_is_recorded_not_nagged_and_nothing_posted
// CORE-301
func TestDenialIsRecordedNotNaggedAndNothingPosted(t *testing.T) {
	r := newNRig()
	r.center.SetGrant(platform.AuthDenied)
	r.register()
	isTrue(t, r.n.NotificationsOff())
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	eq(t, len(r.center.Posted()), 0, "no system notification when denied; the in-window banner still works")
	r.feed(nCS(domain.CallEnded, alice, 0, nCall))
	eq(t, r.center.AuthRequests(), 1, "never asks again after denial")
}

// Rust: notifications.rs::posts_on_incoming_with_actions_category_and_default_sound
// CORE-303
func TestPostsOnIncomingWithActionsCategoryAndDefaultSound(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	p := r.center.Posted()
	eq(t, len(p), 1)
	n := p[0]
	eq(t, n.Identifier, "incoming.7")
	eq(t, n.Title, "Alice")
	eq(t, n.Body, "Incoming call on Work")
	eq(t, n.Kind, platform.NotificationIncomingCall)
	eq(t, n.Call, nCall)
	eq(t, n.Level, platform.LevelActive)
	eq(t, n.PlaysSound, true)
	eq(t, n.Category(), platform.IncomingCategory)
}

// Rust: notifications.rs::incoming_posted_only_once_per_call
// CORE-303
func TestIncomingPostedOnlyOncePerCall(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feed(domain.CallMediaEvent{Call: nCall, State: domain.MediaInactive})
	eq(t, len(r.center.Posted()), 1)
}

// Rust: notifications.rs::removed_when_answered
// CORE-305
func TestNotificationRemovedWhenAnswered(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feedHandled(nCS(domain.CallConnecting, alice, 0, nCall), true)
	eq(t, len(r.center.Live()), 0)
	eqSlice(t, r.center.Removed(), []string{"incoming.7"})
	r.feed(nCS(domain.CallActive, alice, 0, nCall))
	r.feed(nCS(domain.CallEnded, alice, 0, nCall))
	eq(t, len(r.center.Posted()), 1, "answered then ended: no missed-call notification")
}

// Rust: notifications.rs::removed_when_declined_locally
func TestNotificationRemovedWhenDeclinedLocally(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feedHandled(nCS(domain.CallEnded, alice, 603, nCall), true)
	eq(t, len(r.center.Live()), 0)
	eq(t, len(r.center.Posted()), 1, "declined is not missed")
}

// Rust: notifications.rs::removed_when_caller_cancels_and_missed_posted
// CORE-306
func TestNotificationRemovedWhenCallerCancelsAndMissedPosted(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feed(nCS(domain.CallEnded, alice, 487, nCall))
	eqSlice(t, r.center.Removed(), []string{"incoming.7"})
	eqSlice(t, postedIDs(r.center), []string{"incoming.7", "missed.7"})
	m := r.center.Posted()[1]
	eq(t, m.Title, "Missed call")
	eq(t, m.Body, "Alice")
	eq(t, m.Level, platform.LevelPassive)
	eq(t, m.PlaysSound, false)
	eq(t, m.Category(), platform.MissedCategory)
}

// Rust: notifications.rs::removed_when_call_disappears_from_state
func TestNotificationRemovedWhenCallDisappearsFromState(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	old := r.state
	r.state = state.NewAppState() // e.g. engine restarted
	r.n.Process(en, old, r.state, titleNone, r.center)
	eqSlice(t, r.center.Removed(), []string{"incoming.7"})
}

// Rust: notifications.rs::two_calls_independent
func TestNotificationsTwoCallsIndependent(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feed(nCS(domain.CallIncoming, alice, 0, 8))
	live := r.center.Live()
	slices.Sort(live)
	eqSlice(t, live, []string{"incoming.7", "incoming.8"})
	r.feedHandled(nCS(domain.CallConnecting, alice, 0, nCall), true)
	eqSlice(t, r.center.Live(), []string{"incoming.8"})
}

// Rust: notifications.rs::missed_notification_cleared_when_calls_view_shown
// CORE-307
func TestMissedNotificationClearedWhenCallsViewShown(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, alice, 0, nCall))
	r.feed(nCS(domain.CallEnded, alice, 0, nCall))
	old := r.state.Clone()
	r.state.ClearMissedCalls()
	r.n.Process(en, old, r.state, titleNone, r.center)
	isTrue(t, slices.Contains(r.center.Removed(), "missed.7"))
}

// Rust: notifications.rs::removal_never_overtakes_post (From testRemovalNeverOvertakesPost: both in one burst,
// executed in order)
// CORE-308
func TestRemovalNeverOvertakesPost(t *testing.T) {
	r := newNRig()
	r.register()
	a := r.state
	r.state = state.Reduce(r.state, nCS(domain.CallIncoming, alice, 0, nCall), t0)
	cmds := r.n.StateDidChange(en, a, r.state, titleNone)
	b := r.state
	r.state = state.Reduce(r.state, nCS(domain.CallEnded, alice, 0, nCall), t0)
	cmds = append(cmds, r.n.StateDidChange(en, b, r.state, titleNone)...)
	r.n.Execute(cmds, r.center)
	isTrue(t, !slices.Contains(r.center.Live(), "incoming.7"))
	eq(t, cmds[0].Kind, CommandPost)
	eq(t, cmds[1].Kind, CommandRemove)
}

// Rust: notifications.rs::hostile_caller_never_reaches_notification_raw
// CORE-312
func TestHostileCallerNeverReachesNotificationRaw(t *testing.T) {
	r := newNRig()
	r.register()
	r.feed(nCS(domain.CallIncoming, "\"\u202Eevil\x07\nname\" <sip:x@y>", 0, nCall))
	eq(t, r.center.Posted()[0].Title, "evil name")
}

// Rust: notifications.rs::hostile_account_title_is_sanitised_and_empty_title_omitted
// CORE-304
func TestHostileAccountTitleIsSanitisedAndEmptyTitleOmitted(t *testing.T) {
	r := newNRig()
	r.register()
	before := r.state
	r.state = state.Reduce(r.state, nCS(domain.CallIncoming, alice, 0, nCall), t0)
	r.n.Process(en, before, r.state, func(domain.CallInfo) domain.Option[string] { return domain.Some("Wo\u202Erk\n") }, r.center)
	eq(t, r.center.Posted()[0].Body, "Incoming call on Work")
	r2 := newNRig()
	r2.register()
	before = r2.state
	r2.state = state.Reduce(r2.state, nCS(domain.CallIncoming, alice, 0, nCall), t0)
	r2.n.Process(en, before, r2.state, func(domain.CallInfo) domain.Option[string] { return domain.Some("\u200B") }, r2.center)
	eq(t, r2.center.Posted()[0].Body, "Incoming call")
}

// Rust: notifications.rs::incoming_suppressed_only_when_frontmost_and_key (From NotificationPresentationTests)
// CORE-311
func TestIncomingSuppressedOnlyWhenFrontmostAndKey(t *testing.T) {
	in, missed := platform.NotificationIncomingCall, platform.NotificationMissedCall
	eq(t, DecidePresentation(in, true, true), Suppress)
	eq(t, DecidePresentation(in, true, false), ShowBannerAndSound)
	eq(t, DecidePresentation(in, false, true), ShowBannerAndSound)
	eq(t, DecidePresentation(in, false, false), ShowBannerAndSound)
	for _, a := range []bool{true, false} {
		for _, k := range []bool{true, false} {
			eq(t, DecidePresentation(missed, a, k), ShowQuietly)
		}
	}
}

// new (no Rust test): CORE-305 several stale incoming ids go in ONE Remove command in ascending call order, however
// the calls were posted.
func TestStaleIncomingRemovedInOneCommandInAscendingOrder(t *testing.T) {
	n := NewCallNotifier()
	old := state.NewAppState()
	cur := state.Reduce(state.NewAppState(), nCS(domain.CallIncoming, alice, 0, 30), t0)
	cur = state.Reduce(cur, nCS(domain.CallIncoming, alice, 0, 4), t0)
	cur = state.Reduce(cur, nCS(domain.CallIncoming, alice, 0, 12), t0)
	n.StateDidChange(en, old, cur, titleNone)
	cmds := n.StateDidChange(en, cur, state.NewAppState(), titleNone)
	eq(t, len(cmds), 1)
	eq(t, cmds[0].Kind, CommandRemove)
	eqSlice(t, cmds[0].IDs, []string{"incoming.4", "incoming.12", "incoming.30"})
}

// new (no Rust test): CORE-308 command order of one change: authorization, incoming posts, stale removal, missed
// posts. CORE-306 a missed call is notified once.
func TestCommandOrderWithinOneChange(t *testing.T) {
	n := NewCallNotifier()
	old := state.NewAppState()
	old = state.Reduce(old, nCS(domain.CallIncoming, alice, 0, 1), t0)
	n.StateDidChange(en, state.NewAppState(), old, titleNone) // call 1 shown
	cur := state.Reduce(old, domain.RegistrationEvent{Account: accT, State: domain.RegistrationRegistered, SipStatus: 200}, t0)
	cur = state.Reduce(cur, nCS(domain.CallEnded, alice, 487, 1), t0)  // missed 1, incoming 1 stale
	cur = state.Reduce(cur, nCS(domain.CallIncoming, alice, 0, 2), t0) // new incoming 2
	cmds := n.StateDidChange(en, old, cur, titleNone)
	kinds := []NotifierCommandKind{}
	for _, c := range cmds {
		kinds = append(kinds, c.Kind)
	}
	eqSlice(t, kinds, []NotifierCommandKind{CommandRequestAuthorization, CommandPost, CommandRemove, CommandPost})
	eq(t, cmds[1].Content.Identifier, "incoming.2")
	eq(t, cmds[3].Content.Identifier, "missed.1")
	again := n.StateDidChange(en, cur, cur, titleNone)
	eq(t, len(again), 0, "nothing is posted twice")
}

// new (no Rust test): CORE-309 a post while authorization is undetermined re-reads the notifier status first;
// CORE-310 RefreshAuthorization re-reads it.
func TestExecuteRereadsUndeterminedAuthorizationAndRefresh(t *testing.T) {
	n := NewCallNotifier()
	center := platform.NewFakeNotifier()
	center.SetStatus(platform.AuthAuthorized)
	content := platform.NotificationContent{Identifier: "incoming.1", Kind: platform.NotificationIncomingCall, Call: 1}
	n.Execute([]NotifierCommand{{Kind: CommandPost, Content: content}}, center)
	eq(t, n.Authorization(), platform.AuthAuthorized)
	eq(t, len(center.Posted()), 1)
	center.SetStatus(platform.AuthDenied)
	n.RefreshAuthorization(center)
	isTrue(t, n.NotificationsOff())
	n.Execute([]NotifierCommand{{Kind: CommandPost, Content: content}}, center)
	eq(t, len(center.Posted()), 1, "denied: not posted")
	n.Execute([]NotifierCommand{{Kind: CommandRemove, IDs: []string{"a", "b"}}}, center)
	eqSlice(t, center.Removed(), []string{"a", "b"})
}

// new (no Rust test): CORE-304 a nil account-title function means no title.
func TestNilAccountTitleMeansNone(t *testing.T) {
	n := NewCallNotifier()
	cur := state.Reduce(state.NewAppState(), nCS(domain.CallIncoming, alice, 0, nCall), t0)
	cmds := n.StateDidChange(fr, state.NewAppState(), cur, nil)
	eq(t, len(cmds), 1)
	eq(t, cmds[0].Content.Body, fr.T(i18n.IncomingCall))
}

// new: the zero CallNotifier is ready (its maps are created on first use).
func TestZeroCallNotifierDoesNotPanic(t *testing.T) {
	var n CallNotifier
	s := state.Reduce(state.NewAppState(), domain.CallStateEvent{Call: nCall, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: alice}, domain.TimestampFromSecs(1))
	cmds := n.StateDidChange(i18n.Localizer{}, state.NewAppState(), s, nil)
	isTrue(t, len(cmds) == 1 && cmds[0].Kind == CommandPost, cmds)
	eq(t, n.Authorization(), platform.AuthNotDetermined)
}

// Package shell is the main window of the desktop DringgPhone: the window state, the root view and everything that is not a
// destination (title bar and status chip, navigation, bands, the incoming call card, the call bar, the quit and shortcut
// dialogs), and the Destination interface the screens plug into (Dial and Calls live in sibling packages; History, Contacts
// and Settings come in later lots and register here).
//
// What the shell takes from the application core is the narrow Core interface below, which *app.Core satisfies as it is. The
// shell never calls a blocking method: every intent is a named intent of the core (run on its CALL or SLOW lane), its result
// comes back through a done callback on the UI goroutine. It keeps no application state of its own: only view state (the
// selection, open popovers and dialogs, what is being typed, focus bookkeeping, the failure counters that re-arm the call
// controls).
package shell

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/theme"
)

// Core is what the shell and the destinations use of the application core. Every method returns at once (the work runs on a
// lane of the core and its result arrives through done on the UI goroutine), except the cheap reads (Snapshot, Localizer,
// Store().State/Rules).
//
// Store is here for READS only (its State, Rules and Localizer, and the construction of the transfer sheet model): a
// screen never calls one of its mutating or blocking methods, which belong to the lanes.
type Core interface {
	Snapshot() app.Snapshot
	Subscribe(wake func()) (off func())
	Localizer() i18n.Localizer
	Store() *intents.Store

	// CALL lane
	PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error))
	Answer(id domain.CallID, done func(error))
	HangUp(id domain.CallID, done func(error))
	DropUnverified(id domain.CallID, done func(error))
	ToggleHold(id domain.CallID, done func(error))
	ToggleMute(id domain.CallID, done func(error))
	ToggleRecording(id domain.CallID, done func(error))
	SwitchTo(id domain.CallID, done func(error))
	SendDTMFTo(call domain.CallID, digits string, done func(error))
	// PlayKeyTone plays the tone of a dial key for the user (never to a call), if the preference allows. Cheap, never blocks.
	PlayKeyTone(key rune)
	Transfer(call domain.CallID, destination string, done func(error))
	SupervisedBegin(source domain.CallID, destination string, done func(domain.Option[intents.Consultation], error))
	SupervisedComplete(source domain.CallID, done func(domain.Option[intents.Consultation], error))
	SupervisedCancel(source domain.CallID, done func(domain.Option[intents.Consultation], error))
	DismissCall(id domain.CallID) bool
	DismissTransferMessage(id domain.CallID) bool
	DismissError() bool
	ClearMissedCalls() bool
	SubmitCall(work func(*app.CallEnv)) bool
	// VoiceLevel is the 0..1 level of the remote party of a call, read by the voice visualizer's poller goroutine. It BLOCKS on the
	// engine thread: never call it on the UI goroutine (the shell never does; calls.voicePoller owns the goroutine).
	VoiceLevel(call domain.CallID) (float32, bool)

	// SLOW lane
	SetAccountEnabled(enabled bool, profile domain.UUID, done func(error))
	RetryRegistration(profile domain.UUID, done func(error))
	RealtimeSelect(local domain.UUID, mode realtime.SelectionMode, done func(realtime.View, error))
	ContactsSearch(query string, done func([]contacts.Contact))
	HistoryReload(done func(app.HistoryData))
	Submit(work func(*app.Env)) bool

	// Quit (every quit path asks while a call is live)
	QuitConfirming()
	ConfirmPendingQuit()
	CancelQuit()
	// SetQuitAsker registers the "may I quit?" question of the quits that do not pass through the window (OS menu, signal, tray); see
	// app.Core.SetQuitAsker for the contract. The window registers once, when it is built.
	SetQuitAsker(ask func(proceed func()) bool)
	// MainWindowHidden tells the core that the main window no longer shows a settings pane (see app.Core.MainWindowHidden).
	MainWindowHidden()

	// The small published signals (see internal/app/signals.go): the navigation mailbox for Settings and the Dial account selection.
	PostNavigation(r app.NavigationRequest)
	TakeNavigation() (app.NavigationRequest, bool)
	SetDialAccount(id domain.Option[domain.UUID])

	// Move to device (the call handoff): CALL lane intents (done on the UI goroutine), and the availability of a call (pure,
	// cheap). See app/handoff.go.
	BeginHandoff(call domain.CallID, targets []string, party string, done func(error))
	CancelHandoff(done func(error))
	AcceptHandoff(handoffID string, done func(error))
	DeclineHandoff(handoffID string, done func(error))
	HandoffAvailability(s app.Snapshot, call domain.CallID) intents.HandoffAvailability
	// HandoffFetchPeers asks for the devices of the call's account (the Move panel); they arrive in the snapshot.
	HandoffFetchPeers(call domain.CallID)
}

// DestID names a destination of the main window.
type DestID uint8

// The destinations, in the order of the navigation (Settings has no nav item: the gear of the title bar opens it).
const (
	DestDial DestID = iota
	DestCalls
	DestHistory
	DestContacts
	DestSettings
	numDests
)

// NavDests are the destinations that have an item in the navigation, in order. The first item is the phone: it stands for DestDial
// and for DestCalls (NavIndex), which share it; DestCalls has no item of its own.
var NavDests = []DestID{DestDial, DestHistory, DestContacts}

// NavIndex is the navigation item that stands for a destination: Calls is shown under the phone item, with Dial. It reports false
// for a destination with no item (Settings).
func NavIndex(d DestID) (int, bool) {
	if d == DestCalls {
		d = DestDial
	}
	for i, n := range NavDests {
		if n == d {
			return i, true
		}
	}
	return 0, false
}

// Frame is what a destination gets with every view call and every observation.
type Frame struct {
	// Snap is the snapshot of this frame (never nil, never modified).
	Snap *app.Snapshot
	// Now is the time durations are computed against.
	Now domain.Timestamp
	// Layout is the split view's layout of this frame: the mode and the width of every pane.
	Layout kit.SplitLayout
	// Width is the width of the pane being built.
	Width float32
	// Height is the height of the pane being built (the content area less the bottom bar in the compact layout), measured the
	// frame before; a destination uses it to drop what a short window has no room for. Zero is "unknown".
	Height float32
	// Svc is the window.
	Svc Services
}

// Compact is true in the compact layout (one pane at a time).
func (f Frame) Compact() bool { return f.Layout.Mode == kit.ModeCompact }

// Shortcut is a keyboard shortcut of a destination: handled while the destination is current, listed in the shortcut sheet.
type Shortcut struct {
	Mods ui.Modifiers
	Key  ui.Key
	// Caps are the key caps of the sheet ("Cmd", "Shift", "M"); Label what it does (translated).
	Caps  []string
	Label string
	// New marks a shortcut the previous apps did not have.
	New bool
	// Run runs on the UI goroutine.
	Run func()
}

// Destination is a screen of the main window: its list pane and its detail pane. In the compact layout only one of them is
// built: the list, or the detail when ShowsDetail is true (a push). A destination keeps its own view state; it reads the
// application state from the Frame and acts through Frame.Svc.
//
// Later lots implement it for History, Contacts and Settings and register with Window.Register.
type Destination interface {
	ID() DestID
	// Title is the translated name of the destination.
	Title(loc i18n.Localizer) string
	// Entered is called when the destination becomes the current one; Left when another one does.
	Entered(f Frame)
	Left()
	// Observe is called on the UI goroutine with every new snapshot while the destination is current (and once when it
	// becomes current), before the frame is built.
	Observe(f Frame)
	// ShowsDetail is the top of the compact stack: true shows the detail pane, false the list.
	ShowsDetail() bool
	// Back pops the compact stack; it reports whether it did anything.
	Back() bool
	// Escape closes the topmost layer of the destination (a panel, a form); it reports whether there was one.
	Escape() bool
	// Typed receives a digit, a letter or one of "*", "#", "+" typed with no text field focused (a printable key, no Cmd, Ctrl or Alt; the three
	// symbols come from the window's text observer, on every destination, so a destination must ignore (return true or false) what it
	// does not use); it reports
	// whether it took it.
	Typed(f Frame, r rune) bool
	// Shortcuts are the destination's own keyboard shortcuts.
	Shortcuts(os kit.OS, loc i18n.Localizer) []Shortcut
	// List and Detail build the two panes.
	List(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame)
	Detail(c *ui.Context, env theme.Env, loc i18n.Localizer, f Frame)
}

// Services is what the window offers to its destinations: the intents (every one returns at once), the navigation and the
// view-state bookkeeping that is shared between the shell and the screens.
type Services interface {
	// Loc is the language of the run.
	Loc() i18n.Localizer
	OS() kit.OS
	// Hints are the shortcut texts of the call actions for this OS.
	Hints() (mute, hold, keypad, transfer string)
	// Post runs fn on the UI goroutine later (never inline).
	Post(fn func())
	// SlowJob runs work on the core's SLOW lane, then apply on the UI goroutine. work may use the lane's models; it must not
	// touch the UI or any view state.
	SlowJob(work func(*app.Env), apply func())

	// CALL lane intents. A done callback runs on the UI goroutine. A failure of Answer, HangUp, Hold, Mute, Switch and tones is
	// already in the store's banner; its callback is for re-arming (Rearm).
	PlaceCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error))
	// PlaceDialCall is the shared Dial/Contacts placement guard (Rust DialView::call and call_destination). A concurrent request
	// is refused through done with the localized Calling… error. History keeps its independent PlaceCall route and guard.
	PlaceDialCall(destination string, account domain.Option[domain.UUID], done func(domain.CallID, error))
	// PlacePartyCall is PlaceDialCall for a call the screens must present as being with party (a remote URI such as `"Name" <tel:1001>`)
	// instead of the dialled string (the directed pickup). Same guard, same callback; the substitution is the window's PartyMemo.
	PlacePartyCall(destination string, account domain.Option[domain.UUID], party string, done func(domain.CallID, error))
	// DialCallPlacing reports that shared in-flight request; Dial uses it as its Call button's disabled reason.
	DialCallPlacing() bool
	Answer(id domain.CallID)
	HangUp(id domain.CallID)
	ToggleHold(id domain.CallID)
	ToggleMute(id domain.CallID)
	ToggleRecording(id domain.CallID)
	SwitchTo(id domain.CallID)
	SendTones(call domain.CallID, digits string)
	// KeyTone is the sound of a key that builds the number to dial (0-9, "*", "#"; anything else is silent). It is for the user's ear
	// only: a key sent to a call as a tone (SendTones) makes no such sound, since it could reach the microphone.
	KeyTone(key rune)
	// VoiceLevel is Core.VoiceLevel: blocking, for a goroutine of the voice visualizer's poller only.
	VoiceLevel(call domain.CallID) (float32, bool)
	Transfer(call domain.CallID, destination string, done func(error))
	SupervisedBegin(source domain.CallID, destination string, done func(error))
	SupervisedComplete(source domain.CallID)
	SupervisedCancel(source domain.CallID)
	DismissCall(id domain.CallID)
	DismissTransferMessage(id domain.CallID)

	// NewTransferSheet builds the model of the transfer sheet of a call (a plain value: its methods do not block; its Submit is
	// never used, the transfer goes through Transfer or SupervisedBegin).
	NewTransferSheet(call domain.CallID, remoteName string) *intents.TransferSheetModel
	// CallRow draws one call as a row (see Window.CallRow): the kit's guarded controls, the call's id, the failure counter.
	CallRow(c *ui.Context, env theme.Env, f Frame, r present.CallRowPresentation, o RowOptions) kit.CallRowResult
	// Frame is the frame of the current destination with the layout of the last frame (for keyboard shortcuts, which run
	// between frames).
	Frame() Frame
	// Consultation is the supervised transfer in progress, if any (its phase follows the calls).
	Consultation() domain.Option[intents.Consultation]
	// Rearm is the counter that re-arms the call controls of a call after a failed attempt (kit CallID/Rearm).
	Rearm(id domain.CallID) uint64
	// Latch is the ONE report latch of the window, passed to every call control wherever it is hosted (rule 11).
	Latch() *kit.CallLatch
	// PadSendsTones reports the DTMF routing: true when pad keys send tones to the call on the speaker. PadMode is the user's
	// choice (tones by default) and SetPadMode changes it.
	PadSendsTones() bool
	PadMode() intents.PadMode
	SetPadMode(m intents.PadMode)

	// Navigation.
	Current() DestID
	Go(d DestID)
	FocusDial()
	OpenSettings(req present.NavigationRequest)
	// OpenSettingsRequest is OpenSettings with the application core's own request (it can ask for the EMPTY account form,
	// app.NavAddAccount, whether or not an account exists).
	OpenSettingsRequest(req app.NavigationRequest)
	// TakeSettingsRequest returns the pending request to open Settings on a pane or an account, once: it is the core's mailbox
	// (TakeNavigation), so a request posted while Settings is current is seen in the next Observe, with the wake-up of its post.
	TakeSettingsRequest() (app.NavigationRequest, bool)
	// PendingMove is the move (a destination, or the quit) that waits for this destination to let go of what it holds (a save in
	// flight): name says where it leads, in the words of the language ("History", "quit"). CancelPendingMove drops it for good: nothing
	// happens when the save ends, and the destination is told (MoveForgetter).
	PendingMove() (name string, ok bool)
	CancelPendingMove()
	// SetDialAccount tells the core which account the Dial view selected (cheap; the core publishes it).
	SetDialAccount(id domain.Option[domain.UUID])
	// ShowError keeps an error the user must see until dismissed (a failure that no inline line shows).
	ShowError(err error)

	// MoveAvailability is whether a call can be moved to another device now, and to which (cheap). BeginHandoff parks the call and
	// rings the targets; done gets the refusal or the error to show inline. CancelHandoff withdraws the offer of this device.
	MoveAvailability(call domain.CallID) intents.HandoffAvailability
	// MovePeers is what the Move panel knows of the devices of the call's account: fetched (an answer arrived) and fresh
	// (within intents.HandoffPeersFresh); MoveFetchPeers asks for them (the panel opened, or every 5 s while it is open).
	MovePeers(call domain.CallID) (fetched, fresh bool)
	MoveFetchPeers(call domain.CallID)
	BeginHandoff(call domain.CallID, targets []string, done func(error))
	CancelHandoff()
}

// SuggestionSource is where the dial field gets its suggestions: contacts and recent destinations matching a typed text. The
// default asks the core (CoreSuggestions); a later lot fills in more.
type SuggestionSource interface {
	// Query asks for the suggestions of text (at most limit). done is called on the UI goroutine, never inline, with the
	// text it answers; the caller drops an answer whose text is no longer the typed one. A newer Query supersedes an older.
	Query(text string, limit int, done func(text string, items []Suggestion))
}

// SuggestionKind tells where a suggestion comes from.
type SuggestionKind uint8

// SuggestionKind values.
const (
	SuggestContact SuggestionKind = iota
	SuggestRecent
)

// Suggestion is one candidate under the dial field. Everything is already sanitised.
type Suggestion struct {
	Kind SuggestionKind
	Name string
	// Address is what is dialled when the suggestion is chosen.
	Address string
	// Hint is the trailing text (the time of a recent call).
	Hint string
	// Presence is the availability glyph on the avatar (none when unknown).
	Presence kit.PresenceStatus
	// PresenceLabel is the translated text of Presence (empty when unknown).
	PresenceLabel string
}

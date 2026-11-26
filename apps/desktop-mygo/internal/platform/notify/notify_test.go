package notify

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

func str(s string) *string { return &s }

// Rust: notify/mod.rs::response_routing_table
// Parity rows: PLAT-086.
func TestResponseRoutingTable(t *testing.T) {
	rows := []struct {
		id     string
		action *string
		want   platform.NotificationAction
		ok     bool
	}{
		{"incoming.7", str("answer"), platform.AnswerAction(7), true},
		{"incoming.7", str("decline"), platform.DeclineAction(7), true},
		{"incoming.7", nil, platform.OpenAction(), true},
		{"incoming.7", str("default"), platform.OpenAction(), true},
		{"missed.3", nil, platform.OpenAction(), true},
		{"missed.3", str("answer"), platform.NotificationAction{}, false},
		{"incoming.7", str("rm -rf"), platform.NotificationAction{}, false},
		{"incoming.x", str("answer"), platform.NotificationAction{}, false},
		{"other.7", nil, platform.NotificationAction{}, false},
		{"", nil, platform.NotificationAction{}, false},
	}
	for _, r := range rows {
		got, ok := ActionFor(r.id, r.action)
		if ok != r.ok || got != r.want {
			t.Errorf("%q %v: got %v %v", r.id, r.action, got, ok)
		}
	}
	if len(Buttons(platform.NotificationIncomingCall)) != 2 || len(Buttons(platform.NotificationMissedCall)) != 0 {
		t.Fatal("buttons")
	}
}

func content(kind platform.NotificationKind) platform.NotificationContent {
	return platform.NotificationContent{Identifier: "incoming.1", Title: "t", Body: "b", Kind: kind, Call: 1, Level: platform.LevelActive, PlaysSound: true}
}

// Rust: notify/mod.rs::gate_suppresses_incoming_while_focused_and_quiets_missed
// Parity rows: PLAT-088, PLAT-089, PLAT-090.
func TestGateSuppressesIncomingWhileFocusedAndQuietsMissed(t *testing.T) {
	fake := platform.NewFakeNotifier()
	fg := true
	g := NewGated(fake, func() bool { return fg }, false)
	g.Post(content(platform.NotificationIncomingCall))
	if len(fake.Posted()) != 0 {
		t.Fatal("the in-window banner shows it")
	}
	g.Post(content(platform.NotificationMissedCall))
	if len(fake.Posted()) != 1 || fake.Posted()[0].PlaysSound {
		t.Fatal("missed must be quiet")
	}
	fg = false
	g.Post(content(platform.NotificationIncomingCall))
	if len(fake.Posted()) != 2 || !fake.Posted()[1].PlaysSound {
		t.Fatal("incoming with sound")
	}
	g.Remove([]string{"incoming.1"})
	if !reflect.DeepEqual(fake.Removed(), []string{"incoming.1"}) {
		t.Fatal(fake.Removed())
	}
}

// Rust: notify/mod.rs::custom_ringtone_disables_duplicate_notification_sound
// Parity rows: PLAT-089, PLAT-090.
func TestCustomRingtoneDisablesDuplicateNotificationSound(t *testing.T) {
	fake := platform.NewFakeNotifier()
	g := NewGated(fake, func() bool { return false }, true)
	g.Post(content(platform.NotificationIncomingCall))
	if len(fake.Posted()) != 1 || fake.Posted()[0].PlaysSound {
		t.Fatal("sound must be off")
	}
}

// Rust: notify/mod.rs::worker_posts_and_removes_through_a_fake_backend
// Parity rows: PLAT-092, PLAT-101, PLAT-103.
func TestWorkerPostsAndRemovesThroughAFakeBackend(t *testing.T) {
	surf := &FakeSurface{}
	n := New(Options{Surface: surf, OS: "linux"})
	defer n.Close()
	w := StartWorker(i18n.Localizer{}, NewGated(n, func() bool { return false }, false))
	now := domain.TimestampFromSecs(1_000)
	s0 := state.NewAppState()
	s1 := state.Reduce(s0, domain.RegistrationEvent{Account: 1, State: domain.RegistrationRegistered, SipStatus: 200}, now)
	ring := func(st domain.CallState) domain.Event {
		return domain.CallStateEvent{Call: 5, Account: 1, State: st, Direction: domain.DirectionIncoming, RemoteURI: "\"Al‮ice\" <sip:a@b>", SipStatus: 487}
	}
	s2 := state.Reduce(s1, ring(domain.CallIncoming), now)
	s3 := state.Reduce(s2, ring(domain.CallEnded), now)
	w.StateChanged(s0, s1)
	w.StateChanged(s1, s2)
	w.StateChanged(s2, s3)
	w.Stop()
	n.Flush()
	if got, want := surf.Log(), []string{"show:incoming.5", "close:incoming.5", "show:missed.5"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	sh := surf.Shown()
	if sh[0].Title != "Alice" || sh[0].Silent || !sh[1].Silent {
		t.Fatalf("%+v", sh)
	}
	if w.Authorization() != platform.AuthAuthorized {
		t.Fatal(w.Authorization())
	}
}

// Rust: notify/mod.rs::unavailable_has_no_settings_row
func TestUnavailableHasNoSettingsRow(t *testing.T) {
	if _, ok := StatusKey(platform.AuthUnavailable); ok {
		t.Fatal("row")
	}
	if k, ok := StatusKey(platform.AuthDenied); !ok || k != i18n.NotificationsOff {
		t.Fatal("denied")
	}
	surf := &FakeSurface{}
	surf.SetUnsupported(true)
	n := New(Options{Surface: surf})
	defer n.Close()
	if n.RequestAuthorization() != platform.AuthUnavailable {
		t.Fatal("unavailable")
	}
}

// new (no Rust test): body click on the live notification (accepted gap, parity-gaps.md section 2) reaches the sink as Open on its own goroutine.
func TestClickMapsToOpenAction(t *testing.T) {
	surf := &FakeSurface{}
	got := make(chan platform.NotificationAction, 1)
	n := New(Options{Surface: surf, Sink: func(a platform.NotificationAction) { got <- a }})
	defer n.Close()
	n.Post(platform.NotificationContent{Identifier: "incoming.9", Title: "x", Kind: platform.NotificationIncomingCall})
	n.Flush()
	if !surf.Click("incoming.9") {
		t.Fatal("no live notification")
	}
	select {
	case a := <-got:
		if a != platform.OpenAction() {
			t.Fatal(a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout")
	}
}

// new (no Rust test): post/replace/remove keep their order through the queue.
func TestPostReplaceRemoveOrdering(t *testing.T) {
	surf := &FakeSurface{}
	n := New(Options{Surface: surf})
	defer n.Close()
	c := platform.NotificationContent{Identifier: "incoming.1", Kind: platform.NotificationIncomingCall, PlaysSound: true}
	n.Post(c)
	n.Post(c)
	n.Remove([]string{"incoming.1"})
	n.Post(platform.NotificationContent{Identifier: "missed.1", Kind: platform.NotificationMissedCall})
	n.Flush()
	want := []string{"show:incoming.1", "show:incoming.1", "close:incoming.1", "show:missed.1"}
	if got := surf.Log(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if g := surf.Shown()[0].Group; g != platform.IncomingCategory {
		t.Fatal(g)
	}
}

// new (no Rust test): M4 the authorisation state machine per OS name (injected).
func TestAuthorizationStateMachinePerOS(t *testing.T) {
	post := platform.NotificationContent{Identifier: "missed.1", Kind: platform.NotificationMissedCall}
	for _, os := range []string{"windows", "linux", "freebsd"} {
		surf := &FakeSurface{}
		n := New(Options{Surface: surf, OS: os})
		if n.Authorization() != platform.AuthAuthorized || n.RequestAuthorization() != platform.AuthAuthorized {
			t.Fatalf("%s: no permission model", os)
		}
		// Prime never shows anything where there is no prompt.
		if n.Prime(context.Background(), "t", "b") != platform.AuthAuthorized || len(surf.Log()) != 0 {
			t.Fatalf("%s: prime must be a no-op", os)
		}
		surf.DenyNext(true)
		n.Post(post)
		n.Flush()
		if n.Authorization() != platform.AuthDenied {
			t.Fatalf("%s: denial", os)
		}
		n.Close()
	}

	// darwin with primer text: RequestAuthorization shows the REAL outcome.
	for _, deny := range []bool{false, true} {
		surf := &FakeSurface{}
		surf.DenyNext(deny)
		n := New(Options{Surface: surf, OS: "darwin", PrimeTitle: "Notifications", PrimeBody: "On"})
		if n.Authorization() != platform.AuthNotDetermined {
			t.Fatal("darwin starts undetermined")
		}
		got := n.RequestAuthorization()
		want := platform.AuthAuthorized
		if deny {
			want = platform.AuthDenied
		}
		if got != want || n.Authorization() != want {
			t.Fatalf("deny=%v: %v", deny, got)
		}
		if !deny {
			// the benign notification was shown with the caller's text, silent, and closed again
			sh := surf.Shown()
			if len(sh) != 1 || sh[0].Title != "Notifications" || sh[0].Body != "On" || !sh[0].Silent {
				t.Fatalf("%+v", sh)
			}
			if log := surf.Log(); len(log) != 2 || log[1] != "close:"+sh[0].ID {
				t.Fatalf("%v", log)
			}
		}
		n.Close()
	}

	// darwin, explicit Prime; a second Prime while granted shows nothing more.
	surf := &FakeSurface{}
	n := New(Options{Surface: surf, OS: "darwin"})
	defer n.Close()
	if n.Prime(context.Background(), "A", "B") != platform.AuthAuthorized || n.Prime(context.Background(), "A", "B") != platform.AuthAuthorized {
		t.Fatal("prime")
	}
	if len(surf.Shown()) != 1 {
		t.Fatalf("primed twice: %d", len(surf.Shown()))
	}

	// darwin without primer text: degraded, optimistic, the first post decides.
	surf2 := &FakeSurface{}
	d := New(Options{Surface: surf2, OS: "darwin"})
	defer d.Close()
	if d.RequestAuthorization() != platform.AuthAuthorized || len(surf2.Shown()) != 0 {
		t.Fatal("degraded request must not show anything")
	}
	surf2.DenyNext(true)
	d.Post(post)
	d.Flush()
	if d.Authorization() != platform.AuthDenied {
		t.Fatal("first post denied")
	}

	// unsupported wins over every state.
	surf3 := &FakeSurface{}
	surf3.SetUnsupported(true)
	u := New(Options{Surface: surf3, OS: "darwin"})
	defer u.Close()
	if u.Authorization() != platform.AuthUnavailable || u.Prime(context.Background(), "a", "b") != platform.AuthUnavailable {
		t.Fatal("unavailable")
	}
}

// new: M4 Denied is not sticky: Recheck makes the next post attempt again; success returns to Authorized, a new
// refusal back to Denied; Recheck changes nothing else.
func TestDenialIsNotStickyAfterRecheck(t *testing.T) {
	surf := &FakeSurface{}
	n := New(Options{Surface: surf, OS: "darwin"})
	defer n.Close()
	n.Recheck() // nothing to forget
	if n.Authorization() != platform.AuthNotDetermined {
		t.Fatal("recheck must not grant")
	}
	surf.DenyNext(true)
	n.Prime(context.Background(), "a", "b")
	if n.Authorization() != platform.AuthDenied {
		t.Fatal("denied")
	}
	n.Recheck()
	if n.Authorization() != platform.AuthAuthorized {
		t.Fatal("recheck reports retry as Authorized so the core posts again")
	}
	surf.DenyNext(false)
	n.Post(platform.NotificationContent{Identifier: "missed.2", Kind: platform.NotificationMissedCall})
	n.Flush()
	if n.Authorization() != platform.AuthAuthorized || len(surf.Shown()) != 1 {
		t.Fatal("retry succeeded")
	}
	surf.DenyNext(true)
	n.Post(platform.NotificationContent{Identifier: "missed.3", Kind: platform.NotificationMissedCall})
	n.Flush()
	if n.Authorization() != platform.AuthDenied {
		t.Fatal("denied again")
	}
	n.Recheck()
	n.Recheck()
	surf.DenyNext(true)
	n.Post(platform.NotificationContent{Identifier: "missed.4", Kind: platform.NotificationMissedCall})
	n.Flush()
	if n.Authorization() != platform.AuthDenied {
		t.Fatal("denied a third time")
	}
}

// new: M4(c) the Worker's cached status follows a denial through Recheck, so the core posts again afterwards.
func TestWorkerRecheckRefreshesTheCachedDenial(t *testing.T) {
	surf := &FakeSurface{}
	surf.DenyNext(true)
	n := New(Options{Surface: surf, OS: "darwin", PrimeTitle: "t", PrimeBody: "b"})
	defer n.Close()
	g := NewGated(n, func() bool { return false }, false)
	w := StartWorker(i18n.Localizer{}, g)
	now := domain.TimestampFromSecs(1_000)
	s0 := state.NewAppState()
	s1 := state.Reduce(s0, domain.RegistrationEvent{Account: 1, State: domain.RegistrationRegistered, SipStatus: 200}, now)
	w.StateChanged(s0, s1) // first registration: RequestAuthorization -> primer -> denied
	w.Refresh()
	deadline := time.Now().Add(5 * time.Second)
	for w.Authorization() != platform.AuthDenied && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if w.Authorization() != platform.AuthDenied {
		t.Fatal(w.Authorization())
	}
	surf.DenyNext(false) // the user allowed notifications in the system settings
	w.Recheck()
	s2 := state.Reduce(s1, domain.CallStateEvent{Call: 3, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: "sip:a@b"}, now)
	w.StateChanged(s1, s2)
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	n.Flush()
	found := false
	for _, e := range surf.Log() {
		found = found || e == "show:incoming.3"
	}
	if !found || w.Authorization() != platform.AuthAuthorized {
		t.Fatalf("%v %v", surf.Log(), w.Authorization())
	}
}

// new: m1 StateChanged/Refresh after Stop and a double Stop are no-ops (no panic).
// Parity rows: PLAT-094.
func TestWorkerCallsAfterStopAreNoOps(t *testing.T) {
	w := StartWorker(i18n.Localizer{}, platform.NewFakeNotifier())
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	s := state.NewAppState()
	w.StateChanged(s, s)
	w.Refresh()
	w.Recheck()
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	w.StateChanged(nil, nil)
}

// new: the worker keeps its own copy of the states it was handed.
// Parity rows: PLAT-094.
func TestStateChangedDoesNotRetainTheCallersStates(t *testing.T) {
	fake := platform.NewFakeNotifier()
	fake.SetStatus(platform.AuthAuthorized)
	w := StartWorker(i18n.Localizer{}, fake)
	now := domain.TimestampFromSecs(1)
	s0 := state.NewAppState()
	ring := state.Reduce(s0, domain.CallStateEvent{Call: 9, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming, RemoteURI: "sip:a@b"}, now)
	release := make(chan struct{})
	w.push(func(*present.CallNotifier) { <-release }) // hold the worker so the mutation below races with nothing
	w.StateChanged(s0, ring)
	ring.Calls = map[domain.CallID]domain.CallInfo{} // the caller reuses its state
	close(release)
	w.Stop()
	if len(fake.Posted()) != 1 {
		t.Fatalf("the worker saw the caller's later mutation: %d posts", len(fake.Posted()))
	}
}

// new: m3 a failing Show always reaches the callback or the counter.
func TestShowErrorsAreNeverDropped(t *testing.T) {
	surf := &FakeSurface{}
	surf.SetShowError(errors.New("no daemon"))
	n := New(Options{Surface: surf, OS: "linux"})
	n.Post(platform.NotificationContent{Identifier: "missed.1"})
	n.Post(platform.NotificationContent{Identifier: "missed.2"})
	n.Flush()
	if n.DroppedErrors() != 2 {
		t.Fatalf("counter %d", n.DroppedErrors())
	}
	n.Close()
	var got []error
	var mu sync.Mutex
	n2 := New(Options{Surface: surf, OS: "linux", OnError: func(e error) { mu.Lock(); got = append(got, e); mu.Unlock() }})
	defer n2.Close()
	n2.Post(platform.NotificationContent{Identifier: "missed.1"})
	n2.Flush()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || n2.DroppedErrors() != 0 {
		t.Fatal(got, n2.DroppedErrors())
	}
}

// new: M3 Close cancels a Show that waits for the OS prompt (prompt return), is idempotent, and Flush after Close is false.
func TestCloseCancelsAPendingShowPromptly(t *testing.T) {
	defer shortenCloseTimeout(200 * time.Millisecond)()
	surf := &FakeSurface{}
	entered := make(chan struct{}, 1)
	surf.BlockShows(make(chan struct{}), entered)
	n := New(Options{Surface: surf, OS: "linux", ShowTimeout: time.Minute})
	n.Post(platform.NotificationContent{Identifier: "incoming.1"})
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("Show not entered")
	}
	start := time.Now()
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("Close waited for the prompt")
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if n.Flush() {
		t.Fatal("Flush on a closed notifier")
	}
	n.Post(platform.NotificationContent{Identifier: "incoming.2"}) // no panic
	n.Remove([]string{"incoming.2"})
}

// new: M3 a surface that ignores its context (MyGo marshalled to a main thread that waits for us): Close, Flush
// and Worker.Stop return after the bound with an error.
func TestBoundedWaitsAgainstAStuckSurface(t *testing.T) {
	defer shortenCloseTimeout(200 * time.Millisecond)()
	stuck := &stuckSurface{release: make(chan struct{}), entered: make(chan struct{}, 4)}
	defer close(stuck.release)
	n := New(Options{Surface: stuck, OS: "linux"})
	n.Post(platform.NotificationContent{Identifier: "incoming.1"})
	<-stuck.entered
	start := time.Now()
	if n.Flush() {
		t.Fatal("Flush cannot succeed behind a stuck Show")
	}
	if err := n.Close(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 3*closeTimeout+time.Second {
		t.Fatalf("not bounded: %v", d)
	}
	// A Worker whose job is stuck in the notifier.
	fake := &stuckNotifier{release: stuck.release, entered: make(chan struct{}, 1)}
	w := StartWorker(i18n.Localizer{}, fake)
	now := domain.TimestampFromSecs(1)
	s0 := state.NewAppState()
	w.StateChanged(s0, state.Reduce(s0, domain.RegistrationEvent{Account: 1, State: domain.RegistrationRegistered, SipStatus: 200}, now))
	<-fake.entered
	if err := w.Stop(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatal(err)
	}
	if err := w.Stop(); !errors.Is(err, ErrCloseTimeout) {
		t.Fatal("second Stop still reports the abandoned worker", err)
	}
}

type stuckSurface struct{ release, entered chan struct{} }

func (*stuckSurface) Supported() bool { return true }
func (s *stuckSurface) Show(context.Context, Request) error {
	s.entered <- struct{}{}
	<-s.release
	return nil
}
func (*stuckSurface) Close(string) {}

type stuckNotifier struct{ release, entered chan struct{} }

func (*stuckNotifier) Authorization() platform.NotificationAuthorization {
	return platform.AuthNotDetermined
}
func (s *stuckNotifier) RequestAuthorization() platform.NotificationAuthorization {
	s.entered <- struct{}{}
	<-s.release
	return platform.AuthAuthorized
}
func (*stuckNotifier) Post(platform.NotificationContent) {}
func (*stuckNotifier) Remove([]string)                   {}

// new: M4 the ringtone flag of Gated has no default and can change; with it set the banner is silent.
func TestGatedRingtoneFlagCanChange(t *testing.T) {
	fake := platform.NewFakeNotifier()
	g := NewGated(fake, nil, false)
	g.Post(content(platform.NotificationIncomingCall))
	g.SetCustomRingtone(true)
	g.Post(content(platform.NotificationIncomingCall))
	p := fake.Posted()
	if len(p) != 2 || !p[0].PlaysSound || p[1].PlaysSound {
		t.Fatalf("%+v", p)
	}
}

// new (no Rust test): Post never blocks while the surface is stuck (permission prompt).
func TestPostDoesNotBlockWhileShowIsStuck(t *testing.T) {
	block := make(chan struct{})
	n := New(Options{Surface: blockingSurface{block}, ShowTimeout: 5 * time.Second, OS: "linux"})
	done := make(chan struct{})
	go func() {
		n.Post(platform.NotificationContent{Identifier: "incoming.1"})
		n.Post(platform.NotificationContent{Identifier: "incoming.2"})
		n.Remove([]string{"incoming.1"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("caller blocked")
	}
	close(block)
	n.Close()
}

type blockingSurface struct{ ch chan struct{} }

func (blockingSurface) Supported() bool { return true }
func (b blockingSurface) Show(ctx context.Context, r Request) error {
	select {
	case <-b.ch:
	case <-ctx.Done():
	}
	return nil
}
func (blockingSurface) Close(string) {}

func shortenCloseTimeout(d time.Duration) (restore func()) {
	old := closeTimeout
	closeTimeout = d
	return func() { closeTimeout = old }
}

// new: an unanswered primer (ShowTimeout) is not a dead end: the state falls back to "attempt again", so the
// first incoming call is still posted (and would prompt).
func TestUnansweredPrimerDoesNotSilenceNotifications(t *testing.T) {
	surf := &FakeSurface{}
	entered := make(chan struct{}, 4)
	surf.BlockShows(make(chan struct{}), entered) // the prompt stays open
	n := New(Options{Surface: surf, OS: "darwin", ShowTimeout: 50 * time.Millisecond, PrimeTitle: "t", PrimeBody: "b"})
	defer n.Close()
	if got := n.RequestAuthorization(); got != platform.AuthAuthorized {
		t.Fatalf("after an unanswered primer the core must be allowed to post: %v", got)
	}
	if len(surf.Shown()) != 0 {
		t.Fatal("nothing was shown by the blocked surface")
	}
	// the OS prompt is answered later: the next post goes through
	surf.BlockShows(nil, nil)
	n.Post(platform.NotificationContent{Identifier: "incoming.1", Kind: platform.NotificationIncomingCall, PlaysSound: true})
	n.Flush()
	if got := surf.Log(); len(got) != 1 || got[0] != "show:incoming.1" {
		t.Fatalf("%v", got)
	}
	if n.Authorization() != platform.AuthAuthorized {
		t.Fatal("granted by the successful post")
	}
}

// new: a denial that happens on a post reaches the Worker's cached status without Refresh or Recheck.
func TestWorkerLearnsOfADenialOnAPost(t *testing.T) {
	surf := &FakeSurface{}
	n := New(Options{Surface: surf, OS: "linux"})
	defer n.Close()
	g := NewGated(n, func() bool { return false }, false)
	w := StartWorker(i18n.Localizer{}, g)
	defer w.Stop()
	deadline := func(cond func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for !cond() && time.Now().Before(end) {
			time.Sleep(time.Millisecond)
		}
		if !cond() {
			t.Fatal("condition not reached")
		}
	}
	deadline(func() bool { return w.Authorization() == platform.AuthAuthorized })
	surf.DenyNext(true)
	g.Post(platform.NotificationContent{Identifier: "missed.1", Kind: platform.NotificationMissedCall})
	deadline(func() bool { return w.Authorization() == platform.AuthDenied })
	surf.DenyNext(false)
	n.Recheck()
	deadline(func() bool { return w.Authorization() == platform.AuthAuthorized })
}

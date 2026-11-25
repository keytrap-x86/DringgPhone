package notify

import (
	"context"
	"reflect"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

func str(s string) *string { return &s }

// Rust: notify/mod.rs::response_routing_table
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
func TestGateSuppressesIncomingWhileFocusedAndQuietsMissed(t *testing.T) {
	fake := platform.NewFakeNotifier()
	fg := true
	g := Gated{Inner: fake, Foreground: func() bool { return fg }}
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
func TestCustomRingtoneDisablesDuplicateNotificationSound(t *testing.T) {
	fake := platform.NewFakeNotifier()
	g := Gated{Inner: fake, Foreground: func() bool { return false }, CustomRingtone: true}
	g.Post(content(platform.NotificationIncomingCall))
	if len(fake.Posted()) != 1 || fake.Posted()[0].PlaysSound {
		t.Fatal("sound must be off")
	}
}

// Rust: notify/mod.rs::worker_posts_and_removes_through_a_fake_backend
func TestWorkerPostsAndRemovesThroughAFakeBackend(t *testing.T) {
	surf := &FakeSurface{}
	n := New(Options{Surface: surf})
	defer n.Close()
	w := StartWorker(i18n.Localizer{}, Gated{Inner: n, Foreground: func() bool { return false }})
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

// new (no Rust test): PLAT-084..087 body click on the live notification reaches the sink as Open on its own goroutine.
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

// new (no Rust test): PLAT-084 post/replace/remove keep their order through the queue.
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

// new (no Rust test): authorisation states per OS kind (prompting vs not) and denial.
func TestAuthorizationStates(t *testing.T) {
	surf := &FakeSurface{}
	prompting := New(Options{Surface: surf, PromptsOnFirstShow: true})
	defer prompting.Close()
	if prompting.Authorization() != platform.AuthNotDetermined {
		t.Fatal("before request")
	}
	if prompting.RequestAuthorization() != platform.AuthAuthorized {
		t.Fatal("optimistic")
	}
	surf.DenyNext(true)
	prompting.Post(platform.NotificationContent{Identifier: "missed.1", Kind: platform.NotificationMissedCall})
	prompting.Flush()
	if prompting.Authorization() != platform.AuthDenied {
		t.Fatal("denied after refusal")
	}
	plain := New(Options{Surface: &FakeSurface{}})
	defer plain.Close()
	if plain.Authorization() != platform.AuthAuthorized {
		t.Fatal("no permission model")
	}
}

// new (no Rust test): Post never blocks while the surface is stuck (permission prompt).
func TestPostDoesNotBlockWhileShowIsStuck(t *testing.T) {
	block := make(chan struct{})
	n := New(Options{Surface: blockingSurface{block}, ShowTimeout: 5 * time.Second})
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

package notify

import (
	"reflect"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

type blockedInitialAuthorization struct {
	*platform.FakeNotifier
	once             sync.Once
	entered, release chan struct{}
	mu               sync.Mutex
	order            []string
}

func (n *blockedInitialAuthorization) Authorization() platform.NotificationAuthorization {
	n.once.Do(func() { close(n.entered); <-n.release })
	n.mu.Lock()
	n.order = append(n.order, "authorization")
	n.mu.Unlock()
	return n.FakeNotifier.Authorization()
}
func (n *blockedInitialAuthorization) Post(c platform.NotificationContent) {
	n.mu.Lock()
	n.order = append(n.order, "post:"+c.Identifier)
	n.mu.Unlock()
	n.FakeNotifier.Post(c)
}
func (n *blockedInitialAuthorization) Remove(ids []string) {
	n.mu.Lock()
	for _, id := range ids {
		n.order = append(n.order, "remove:"+id)
	}
	n.mu.Unlock()
	n.FakeNotifier.Remove(ids)
}

// PLAT-091, PLAT-093: queue work behind an unfinished initial authorization read.
// Nothing is published or posted before that read completes; queued changes
// then retain FIFO order, and their final authorization becomes visible.
func TestWorkerRefreshesAuthorizationBeforeQueuedChanges(t *testing.T) {
	n := &blockedInitialAuthorization{FakeNotifier: platform.NewFakeNotifier(), entered: make(chan struct{}), release: make(chan struct{})}
	n.SetStatus(platform.AuthAuthorized)
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(n.release) }) }
	defer unblock()
	w := StartWorker(i18n.Localizer{}, n)
	select {
	case <-n.entered:
	case <-time.After(time.Second):
		t.Fatal("initial read never started")
	}
	if w.Authorization() != platform.AuthNotDetermined {
		t.Fatal("initial authorization was published before the read completed")
	}
	s0 := state.NewAppState()
	s1 := state.Reduce(s0, domain.CallStateEvent{Call: 5, Account: 1, State: domain.CallIncoming, Direction: domain.DirectionIncoming}, 1000)
	s2 := state.Reduce(s1, domain.CallStateEvent{Call: 5, Account: 1, State: domain.CallEnded, Direction: domain.DirectionIncoming}, 2000)
	w.StateChanged(s0, s1)
	w.StateChanged(s1, s2)
	if len(n.Posted()) != 0 {
		t.Fatal("queued changes overtook authorization")
	}
	unblock()
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	n.mu.Lock()
	order := append([]string(nil), n.order...)
	n.mu.Unlock()
	if !reflect.DeepEqual(order, []string{"authorization", "post:incoming.5", "remove:incoming.5", "post:missed.5"}) {
		t.Fatalf("worker order: %v", order)
	}
	if w.Authorization() != platform.AuthAuthorized {
		t.Fatal("completed worker status not published")
	}
}

// CORE-096: this pins the core notification-kind contract and its platform
// action model. The OS backend's lack of action buttons remains PLAT-085.
func TestIncomingActionsAndPassiveMissedKind(t *testing.T) {
	if !reflect.DeepEqual(Buttons(platform.NotificationIncomingCall), []string{ActionIDAnswer, ActionIDDecline}) {
		t.Fatal("incoming action contract changed")
	}
	if len(Buttons(platform.NotificationMissedCall)) != 0 || len(Buttons(platform.NotificationKind(99))) != 0 {
		t.Fatal("passive/unknown notification gained actions")
	}
	for id, want := range map[string]platform.NotificationAction{ActionIDAnswer: platform.AnswerAction(7), ActionIDDecline: platform.DeclineAction(7)} {
		got, ok := ActionFor("incoming.7", &id)
		if !ok || got != want {
			t.Fatal("incoming action lost call identity")
		}
	}
}

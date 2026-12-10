package engine

import (
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/dgcore"
	"reflect"
	"sync"
	"testing"
	"time"
)

// The command double terminates at the dgcore method boundary: it creates no
// native engine, account, socket, sound device, database or credential store.
type commandBinding struct {
	bindingCalls
	err    error
	name   string
	args   []any
	count  int
	before func()
}

func (b *commandBinding) record(name string, args ...any) error {
	if b.before != nil {
		b.before()
	}
	b.name, b.args = name, args
	b.count++
	return b.err
}
func (b *commandBinding) SetAvailability(a dgcore.Availability) error {
	return b.record("availability", a)
}
func (b *commandBinding) AccountAdd(a dgcore.AccountConfig) (int32, error) {
	return 31, b.record("add", a)
}
func (b *commandBinding) AccountRemove(id int32) error       { return b.record("remove", id) }
func (b *commandBinding) AccountRemoveIfIdle(id int32) error { return b.record("removeIdle", id) }
func (b *commandBinding) AccountSetRegistered(id int32, on bool) error {
	return b.record("registered", id, on)
}
func (b *commandBinding) CallMake(id int32, to string) (int32, error) {
	return 42, b.record("make", id, to)
}
func (b *commandBinding) PresenceSubscribe(id int32, to string) (int32, error) {
	return 53, b.record("subscribe", id, to)
}
func (b *commandBinding) PresenceUnsubscribe(id int32) error  { return b.record("unsubscribe", id) }
func (b *commandBinding) CallAnswer(id int32) error           { return b.record("answer", id) }
func (b *commandBinding) CallHangup(id, status int32) error   { return b.record("hangup", id, status) }
func (b *commandBinding) CallSetHold(id int32, on bool) error { return b.record("hold", id, on) }
func (b *commandBinding) CallSetMute(id int32, on bool) error { return b.record("mute", id, on) }
func (b *commandBinding) CallSendDTMF(id int32, digits string) error {
	return b.record("dtmf", id, digits)
}
func (b *commandBinding) CallTransfer(id int32, to string) error { return b.record("transfer", id, to) }
func (b *commandBinding) CallTransferAttended(id, consult int32) error {
	return b.record("attended", id, consult)
}
func (b *commandBinding) NetworkChange() error { return b.record("network") }
func (b *commandBinding) CallAudioLevel(id int32) (float32, float32, error) {
	return 0.25, 0.5, b.record("audioLevel", id)
}
func (b *commandBinding) CallStartRecording(id int32, path string) error {
	return b.record("startRecording", id, path)
}
func (b *commandBinding) CallStopRecording(id int32) error {
	return b.record("stopRecording", id)
}
func (b *commandBinding) CallRecordingState(id int32) (int32, uint32, error) {
	return dgcore.RecordingNone, 0, b.record("recordingState", id)
}
func (b *commandBinding) CallStats(id int32) (dgcore.CallStats, error) {
	return dgcore.CallStats{RxPackets: 17, TxPackets: 19}, b.record("stats", id)
}
func (b *commandBinding) SavedAccountPut(a dgcore.SavedAccount) (string, error) {
	return domain.UUIDFromUint64(91).String(), b.record("save", a)
}
func (b *commandBinding) SavedAccounts() ([]dgcore.SavedAccount, error) {
	return []dgcore.SavedAccount{{Username: "u", Domain: "d"}}, b.record("saved")
}
func (b *commandBinding) SavedAccountDelete(id string) error { return b.record("deleteSaved", id) }
func (b *commandBinding) History(offset, limit int) ([]dgcore.HistoryEntry, error) {
	return []dgcore.HistoryEntry{{ID: 72}}, b.record("history", offset, limit)
}
func (b *commandBinding) HistoryCount() (int, error)   { return 9, b.record("historyCount") }
func (b *commandBinding) HistoryDelete(id int64) error { return b.record("deleteHistory", id) }
func (b *commandBinding) HistoryClear() error          { return b.record("clearHistory") }
func (b *commandBinding) AudioDevices() ([]dgcore.AudioDevice, error) {
	return []dgcore.AudioDevice{{ID: 6, Name: "fake"}}, b.record("devices")
}
func (b *commandBinding) AudioGetDevices() (int32, int32, error) { return -1, 6, b.record("selected") }
func (b *commandBinding) AudioSetDevices(capture, playback int32) error {
	return b.record("setDevices", capture, playback)
}
func (b *commandBinding) RefreshAudioDevices() error { return b.record("refresh") }

// ENG-001, ENG-032, ENG-033, ENG-034, ENG-035, ENG-036, ENG-037, ENG-038,
// ENG-039, ENG-040, ENG-041, ENG-042, ENG-043, ENG-044, ENG-056: every adapter command invokes exactly
// one synchronous binding method, with unchanged arguments, guard first, and
// maps success/failure without retrying. SIP/media behavior beyond that binding
// boundary still requires its own core/live evidence.
func TestCoreEngineCommandsForwardExactlyOnce(t *testing.T) {
	id := domain.UUIDFromUint64(91)
	cfg := domain.NewAccountConfiguration("u", "d")
	saved := domain.NewSavedAccount("u", "d")
	cases := []struct {
		name string
		args []any
		run  func(*CoreEngine) (any, error)
		want any
	}{
		{"availability", []any{dgcore.AvailabilityBusy}, func(c *CoreEngine) (any, error) { return nil, c.SetAvailability(domain.AvailabilityBusy) }, nil},
		{"add", []any{accountConfig(cfg, domain.None[domain.Secret]())}, func(c *CoreEngine) (any, error) { return c.AddAccount(cfg, domain.None[domain.Secret]()) }, domain.AccountID(31)},
		{"remove", []any{int32(7)}, func(c *CoreEngine) (any, error) { return nil, c.RemoveAccount(7) }, nil},
		{"removeIdle", []any{int32(7)}, func(c *CoreEngine) (any, error) { return nil, c.RemoveAccountIfIdle(7) }, nil},
		{"registered", []any{int32(7), true}, func(c *CoreEngine) (any, error) { return nil, c.SetRegistered(7, true) }, nil},
		{"unregistered", []any{int32(7), false}, func(c *CoreEngine) (any, error) { return nil, c.SetRegistered(7, false) }, nil},
		{"make", []any{int32(7), "sip:600@invalid"}, func(c *CoreEngine) (any, error) { return c.MakeCall(7, "sip:600@invalid") }, domain.CallID(42)},
		{"subscribe", []any{int32(7), "sip:600@invalid"}, func(c *CoreEngine) (any, error) { return c.SubscribePresence(7, "sip:600@invalid") }, domain.PresenceID(53)},
		{"unsubscribe", []any{int32(8)}, func(c *CoreEngine) (any, error) { return nil, c.UnsubscribePresence(8) }, nil},
		{"answer", []any{int32(8)}, func(c *CoreEngine) (any, error) { return nil, c.Answer(8) }, nil},
		{"hangup", []any{int32(8), int32(0)}, func(c *CoreEngine) (any, error) { return nil, c.HangUp(8) }, nil},
		{"decline", []any{int32(8), int32(486)}, func(c *CoreEngine) (any, error) { return nil, c.DeclineIncoming(8) }, nil},
		{"hold", []any{int32(8), true}, func(c *CoreEngine) (any, error) { return nil, c.SetHold(8, true) }, nil},
		{"resume", []any{int32(8), false}, func(c *CoreEngine) (any, error) { return nil, c.SetHold(8, false) }, nil},
		{"mute", []any{int32(8), true}, func(c *CoreEngine) (any, error) { return nil, c.SetMute(8, true) }, nil},
		{"unmute", []any{int32(8), false}, func(c *CoreEngine) (any, error) { return nil, c.SetMute(8, false) }, nil},
		{"dtmf", []any{int32(8), "12*#ABCD"}, func(c *CoreEngine) (any, error) { return nil, c.SendDtmf(8, "12*#ABCD") }, nil},
		{"transfer", []any{int32(8), "601"}, func(c *CoreEngine) (any, error) { return nil, c.Transfer(8, "601") }, nil},
		{"attended", []any{int32(8), int32(9)}, func(c *CoreEngine) (any, error) { return nil, c.TransferAttended(8, 9) }, nil},
		{"network", nil, func(c *CoreEngine) (any, error) { return nil, c.HandleNetworkChange() }, nil},
		{"stats", []any{int32(8)}, func(c *CoreEngine) (any, error) { return c.Statistics(8) }, domain.CallStatistics{RxPackets: 17, TxPackets: 19}},
		{"audioLevel", []any{int32(8)}, func(c *CoreEngine) (any, error) {
			r, l, err := c.AudioLevel(8)
			return [2]float32{r, l}, err
		}, [2]float32{0.25, 0.5}},
		{"save", []any{savedToBinding(saved)}, func(c *CoreEngine) (any, error) { return c.SaveAccount(saved) }, id},
		{"saved", nil, func(c *CoreEngine) (any, error) {
			return func() (any, error) { v, e := c.SavedAccounts(); return len(v), e }()
		}, 1},
		{"deleteSaved", []any{id.String()}, func(c *CoreEngine) (any, error) { return nil, c.DeleteSavedAccount(id) }, nil},
		{"history", []any{3, 5}, func(c *CoreEngine) (any, error) {
			return func() (any, error) { v, e := c.History(3, 5); return len(v), e }()
		}, 1},
		{"historyCount", nil, func(c *CoreEngine) (any, error) { return c.HistoryCount() }, 9},
		{"deleteHistory", []any{int64(72)}, func(c *CoreEngine) (any, error) { return nil, c.DeleteHistoryEntry(72) }, nil},
		{"clearHistory", nil, func(c *CoreEngine) (any, error) { return nil, c.ClearHistory() }, nil},
		{"devices", nil, func(c *CoreEngine) (any, error) {
			return func() (any, error) { v, e := c.AudioDevices(); return len(v), e }()
		}, 1},
		{"selected", nil, func(c *CoreEngine) (any, error) {
			return func() (any, error) {
				a, b, e := c.SelectedAudioDevices()
				return [2]domain.AudioDeviceSelection{a, b}, e
			}()
		}, [2]domain.AudioDeviceSelection{domain.SystemDefaultSelection(), domain.DeviceSelection(6)}},
		{"setDevices", []any{int32(-1), int32(6)}, func(c *CoreEngine) (any, error) {
			return nil, c.SetAudioDevices(domain.SystemDefaultSelection(), domain.DeviceSelection(6))
		}, nil},
		{"refresh", nil, func(c *CoreEngine) (any, error) { return nil, c.RefreshAudioDevices() }, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, failure := range []bool{false, true} {
				guarded := 0
				b := &commandBinding{}
				if failure {
					b.err = &dgcore.Error{Status: dgcore.ErrNotFound, Message: "synthetic binding failure"}
				}
				b.before = func() {
					if guarded != 1 {
						t.Fatal("binding reached before exactly one UI guard")
					}
				}
				c := &CoreEngine{calls: b, offUI: func() { guarded++ }}
				got, err := tc.run(c)
				wantName := tc.name
				if wantName == "unregistered" {
					wantName = "registered"
				}
				if wantName == "decline" {
					wantName = "hangup"
				}
				if wantName == "resume" {
					wantName = "hold"
				}
				if wantName == "unmute" {
					wantName = "mute"
				}
				if b.count != 1 || b.name != wantName || !reflect.DeepEqual(b.args, tc.args) {
					t.Fatalf("forwarding %s: count=%d name=%s args=%v", tc.name, b.count, b.name, b.args)
				}
				if failure {
					e, ok := domain.AsEngineError(err)
					if !ok || e.Kind != domain.ErrNotFound || e.Message != "synthetic binding failure" {
						t.Fatalf("mapped failure: %v", err)
					}
				} else if err != nil || !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("result=%v error=%v want=%v", got, err, tc.want)
				}
			}
		})
	}
}

// ENG-001: the production default remains the original real binding pointer;
// introducing the private command seam changes neither diagnostics nor ownership.
func TestCoreEngineDefaultBindingAndSynchronousAcknowledgement(t *testing.T) {
	native := new(dgcore.Engine)
	c := &CoreEngine{eng: native, src: native}
	if c.binding() != native || c.Core() != native || c.src != native {
		t.Fatal("default binding/ownership changed")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	b := &commandBinding{before: func() { close(entered); <-release }}
	c = &CoreEngine{calls: b}
	done := make(chan error, 1)
	go func() { done <- c.Answer(8) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("binding not reached")
	}
	select {
	case <-done:
		t.Fatal("command acknowledged before binding completed")
	default:
	}
	unblock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("command failed to return")
	}
}

// ENG-015: configuration snapshots its explicit list; later source-list edits
// cannot alter the already-created engine's resolver configuration.
func TestExplicitDNSServersAreSnapshottedAtConfiguration(t *testing.T) {
	source := []string{"192.0.2.53", "2001:db8::53"}
	o := testOpts()
	o.DNSServers = source
	config := o.EngineConfig()
	source[0] = "198.51.100.53"
	o.DNSServers = append(o.DNSServers, "203.0.113.53")
	if !reflect.DeepEqual(config.DNSServers, []string{"192.0.2.53", "2001:db8::53"}) {
		t.Fatal("created configuration aliases a later DNS list")
	}
	b := &commandBinding{}
	c := &CoreEngine{calls: b}
	if err := c.HandleNetworkChange(); err != nil || b.count != 1 || b.name != "network" {
		t.Fatal("network-change notification did not stay a plain binding command")
	}
}

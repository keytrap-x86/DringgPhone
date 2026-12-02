package selfupdate

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// fakeRelease is an update whose install the test steers.
type fakeRelease struct {
	version, notes string
	// steps are the progress reports of Install; err its result. block, when set, holds Install until the context ends.
	steps [][2]int64
	err   error
	block bool
	calls int
}

func (r *fakeRelease) Version() string { return r.version }
func (r *fakeRelease) Notes() string   { return r.notes }
func (r *fakeRelease) Install(ctx context.Context, progress func(int64, int64)) error {
	r.calls++
	for _, s := range r.steps {
		progress(s[0], s[1])
	}
	if r.block {
		<-ctx.Done()
		return ctx.Err()
	}
	return r.err
}

// fakeBackend answers checks from a queue.
type fakeBackend struct {
	mu      sync.Mutex
	enabled bool
	results []checkResult
	checks  int
}

type checkResult struct {
	rel Release
	err error
}

func (b *fakeBackend) Enabled() bool { return b.enabled }
func (b *fakeBackend) Check(context.Context) (Release, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.checks++
	if len(b.results) == 0 {
		return nil, nil
	}
	r := b.results[0]
	b.results = b.results[1:]
	return r.rel, r.err
}

func (b *fakeBackend) count() int { b.mu.Lock(); defer b.mu.Unlock(); return b.checks }

// memory is a KV that records its writes.
type memory struct {
	mu sync.Mutex
	m  map[string]string
}

func (m *memory) Get(k string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[k]
	return v, ok
}
func (m *memory) Set(k, v string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[k] = v
	return nil
}

// timers is a manual clock: AfterFunc records, fire runs the pending timer.
type timers struct {
	mu      sync.Mutex
	now     time.Time
	pending *manualTimer
	armed   []time.Duration
}

type manualTimer struct {
	t       *timers
	f       func()
	stopped bool
}

func (m *manualTimer) Stop() bool {
	m.t.mu.Lock()
	defer m.t.mu.Unlock()
	was := !m.stopped
	m.stopped = true
	if m.t.pending == m {
		m.t.pending = nil
	}
	return was
}

func (t *timers) AfterFunc(d time.Duration, f func()) Timer {
	t.mu.Lock()
	defer t.mu.Unlock()
	m := &manualTimer{t: t, f: f}
	t.pending = m
	t.armed = append(t.armed, d)
	return m
}

func (t *timers) Now() time.Time { t.mu.Lock(); defer t.mu.Unlock(); return t.now }
func (t *timers) advance(d time.Duration) {
	t.mu.Lock()
	t.now = t.now.Add(d)
	t.mu.Unlock()
}

// fire runs the pending timer; false when none is armed.
func (t *timers) fire() bool {
	t.mu.Lock()
	m := t.pending
	t.pending = nil
	t.mu.Unlock()
	if m == nil {
		return false
	}
	m.f()
	return true
}

func (t *timers) last() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.armed) == 0 {
		return -1
	}
	return t.armed[len(t.armed)-1]
}

// rig is a service over the fakes; statuses arrive on ch (Post queues nothing: the subscriber only sends).
type rig struct {
	t  *testing.T
	s  *Service
	b  *fakeBackend
	kv *memory
	tm *timers
	ch chan Status
}

func newRig(t *testing.T, enabled bool, kv *memory) *rig {
	t.Helper()
	if kv == nil {
		kv = &memory{}
	}
	r := &rig{t: t, b: &fakeBackend{enabled: enabled}, kv: kv, tm: &timers{now: time.Unix(1_800_000_000, 0)}, ch: make(chan Status, 256)}
	r.s = New(Options{Backend: r.b, Current: "1.2.0", Store: kv, KeyPrefix: "updates.", Now: r.tm.Now, AfterFunc: r.tm.AfterFunc})
	r.s.Subscribe(func(st Status) { r.ch <- st })
	t.Cleanup(r.s.Close)
	return r
}

// until waits for a status that satisfies ok.
func (r *rig) until(what string, ok func(Status) bool) Status {
	r.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case st := <-r.ch:
			if ok(st) {
				return st
			}
		case <-deadline:
			r.t.Fatalf("timed out waiting for %s; status %+v", what, r.s.Status())
		}
	}
}

func (r *rig) phase(p Phase) Status {
	r.t.Helper()
	return r.until("the phase", func(st Status) bool { return st.Phase == p })
}

// manualRig is a rig whose automatic preference is off: nothing is checked or installed unless the test asks.
func manualRig(t *testing.T) *rig {
	t.Helper()
	return newRig(t, true, &memory{m: map[string]string{"updates.automatic": "false"}})
}

func (r *rig) start() Status {
	r.t.Helper()
	r.s.Start()
	return r.until("the probe", func(st Status) bool { return st.Known })
}

// A build that cannot update itself is probed, says so, and never checks: not in the background, not on request.
func TestUnsupportedBuildNeverChecks(t *testing.T) {
	r := newRig(t, false, nil)
	st := r.start()
	if st.Supported || st.Current != "1.2.0" {
		t.Fatalf("status %+v", st)
	}
	if r.tm.fire() {
		t.Fatal("a background check is armed in a build that cannot update")
	}
	r.s.Check()
	r.s.Install()
	r.s.Close()
	if r.b.count() != 0 {
		t.Fatalf("%d checks", r.b.count())
	}
}

// The launch checks at once, whatever the age of the last check, installs what it finds without being asked, and ends Ready:
// Available is never published in between, and the launch is told to wait, then to restart.
func TestStartupCheckInstallsTheUpdateFound(t *testing.T) {
	kv := &memory{m: map[string]string{"updates.last-check": "1799996400"}} // one hour before
	r := newRig(t, true, kv)
	rel := &fakeRelease{version: "1.3.0", notes: "notes"}
	r.b.results = []checkResult{{rel: rel}}
	st := r.start()
	if !st.Supported || !st.Automatic || st.Phase != Checking || st.StartupStep() != StartupWait {
		t.Fatalf("status %+v", st)
	}
	st = r.until("ready", func(st Status) bool {
		if st.Phase == Available {
			t.Errorf("Available was published before the automatic install: %+v", st)
		}
		if st.Phase != Ready && st.StartupStep() != StartupWait {
			t.Errorf("step %v in %+v", st.StartupStep(), st)
		}
		return st.Phase == Ready
	})
	if st.Version != "1.3.0" || st.Notes != "notes" || st.Manual || st.LastCheck.IsZero() || st.StartupStep() != StartupRestart {
		t.Fatalf("status %+v", st)
	}
	if rel.calls != 1 || r.b.count() != 1 {
		t.Fatalf("%d installs, %d checks", rel.calls, r.b.count())
	}
	if r.tm.fire() {
		t.Fatal("something is armed after the update was installed")
	}
	// the last check is kept (written after the publication: wait for the service's goroutines)
	r.s.Close()
	if v, ok := r.kv.Get("updates.last-check"); !ok || v != "1800000000" {
		t.Fatalf("last check kept as %q", v)
	}
}

// A launch that finds nothing goes on; the next check is a day later and is not repeated before.
func TestStartupCheckUpToDate(t *testing.T) {
	r := newRig(t, true, nil)
	r.start()
	st := r.phase(UpToDate)
	if st.Manual || st.StartupStep() != StartupProceed || r.tm.last() != 24*time.Hour {
		t.Fatalf("status %+v, next in %v", st, r.tm.last())
	}
	r.tm.advance(time.Hour)
	r.tm.fire()
	if r.b.count() != 1 || r.tm.last() != 23*time.Hour {
		t.Fatalf("%d checks, postponed by %v", r.b.count(), r.tm.last())
	}
	r.tm.advance(23 * time.Hour)
	r.tm.fire()
	r.phase(Checking)
	r.phase(UpToDate)
	if r.b.count() != 2 {
		t.Fatalf("%d checks after a day", r.b.count())
	}
}

// A launch without network: the check fails quietly, the launch goes on, and the check is tried again (15 s, doubled, at most
// 10 min) however recent the last completed one, until it completes; the update found then is installed.
func TestOfflineStartRetriesUntilTheUpdateIsInstalled(t *testing.T) {
	kv := &memory{m: map[string]string{"updates.last-check": "1799996400"}}
	r := newRig(t, true, kv)
	rel := &fakeRelease{version: "1.3.0"}
	offline := errors.New("offline")
	for i := 0; i < 8; i++ {
		r.b.results = append(r.b.results, checkResult{err: offline})
	}
	r.b.results = append(r.b.results, checkResult{rel: rel})
	r.start()
	want := []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	for i, d := range want {
		st := r.phase(Failed)
		if st.Manual || st.Err != "offline" || st.StartupStep() != StartupProceed {
			t.Fatalf("failure %d: %+v", i, st)
		}
		if r.tm.last() != d {
			t.Fatalf("retry %d in %v, want %v", i, r.tm.last(), d)
		}
		if !r.tm.fire() {
			t.Fatalf("no retry armed after failure %d", i)
		}
	}
	if st := r.phase(Ready); st.Version != "1.3.0" || st.Manual || rel.calls != 1 {
		t.Fatalf("status %+v, %d installs", st, rel.calls)
	}
}

// An automatic install that fails stays quiet: the update is Available (the user may install it), and it is tried again.
func TestAutomaticInstallFailureIsQuietAndRetried(t *testing.T) {
	r := newRig(t, true, nil)
	rel := &fakeRelease{version: "1.3.0", err: errors.New("bad signature")}
	r.b.results = []checkResult{{rel: rel}}
	r.start()
	r.phase(Downloading)
	st := r.phase(Available)
	if st.Manual || st.Err != "" || st.Version != "1.3.0" || st.StartupStep() != StartupProceed || r.tm.last() != 15*time.Second {
		t.Fatalf("status %+v, retry in %v", st, r.tm.last())
	}
	rel.err = nil
	if !r.tm.fire() {
		t.Fatal("no retry armed")
	}
	r.phase(Ready)
	if rel.calls != 2 || r.b.count() != 1 {
		t.Fatalf("%d installs, %d checks", rel.calls, r.b.count())
	}
}

// An update that cannot be installed is tried three times in a row, then only with the daily check: never a download every few
// minutes.
func TestAutomaticInstallTriesAreBounded(t *testing.T) {
	r := newRig(t, true, nil)
	rel := &fakeRelease{version: "1.3.0", err: errors.New("bad archive")}
	r.b.results = []checkResult{{rel: rel}, {rel: rel}, {rel: rel}}
	r.start()
	for i, d := range []time.Duration{15 * time.Second, 30 * time.Second, 24 * time.Hour} {
		r.phase(Downloading)
		r.phase(Available)
		if r.tm.last() != d {
			t.Fatalf("after failure %d: next in %v, want %v", i+1, r.tm.last(), d)
		}
		if i < 2 {
			r.tm.fire()
		}
	}
	if rel.calls != 3 || r.b.count() != 1 {
		t.Fatalf("%d installs, %d checks", rel.calls, r.b.count())
	}
	// a day later the feed is asked again; the same release gets one try a day
	r.tm.advance(24 * time.Hour)
	r.tm.fire()
	r.phase(Checking)
	r.phase(Downloading)
	r.phase(Available)
	if rel.calls != 4 || r.b.count() != 2 || r.tm.last() != 24*time.Hour {
		t.Fatalf("%d installs, %d checks, next in %v", rel.calls, r.b.count(), r.tm.last())
	}
}

// With the automatic preference off nothing is checked or installed by itself, and a launch does not wait; the user's check
// finds the update and leaves the install to the user. Turning the preference on installs the update already known.
func TestAutomaticPreference(t *testing.T) {
	r := manualRig(t)
	rel := &fakeRelease{version: "1.3.0"}
	r.b.results = []checkResult{{rel: rel}}
	if st := r.start(); st.Automatic || st.Phase != Idle || st.StartupStep() != StartupProceed {
		t.Fatalf("status %+v", st)
	}
	if r.tm.fire() || r.b.count() != 0 {
		t.Fatal("checked or armed although automatic updates are off")
	}
	r.s.Check()
	if st := r.phase(Available); !st.Manual || rel.calls != 0 {
		t.Fatalf("status %+v, %d installs", st, rel.calls)
	}
	if r.tm.fire() {
		t.Fatal("a manual check armed the background checks")
	}
	r.s.SetAutomatic(true)
	r.until("automatic on", func(st Status) bool { return st.Automatic })
	if r.tm.last() != 10*time.Second {
		t.Fatalf("armed in %v", r.tm.last())
	}
	r.s.SetAutomatic(false)
	r.until("automatic off", func(st Status) bool { return !st.Automatic })
	if r.tm.fire() {
		t.Fatal("still armed after turning automatic updates off")
	}
	r.s.SetAutomatic(true)
	r.until("automatic on", func(st Status) bool { return st.Automatic })
	r.tm.fire()
	r.phase(Ready)
	r.s.Close()
	if v, _ := r.kv.Get("updates.automatic"); v != "true" || rel.calls != 1 {
		t.Fatalf("kept %q, %d installs", v, rel.calls)
	}
}

// A failed manual check is Failed with its text.
func TestManualCheckFailure(t *testing.T) {
	r := manualRig(t)
	r.b.results = []checkResult{{err: errors.New("offline")}, {rel: &fakeRelease{version: "1.3.0"}}}
	r.start()
	r.s.Check()
	st := r.phase(Failed)
	if st.Err != "offline" || !st.Manual || !st.LastCheck.IsZero() {
		t.Fatalf("status %+v", st)
	}
	r.s.Check()
	if st := r.phase(Available); st.Err != "" || st.Version != "1.3.0" {
		t.Fatalf("status %+v", st)
	}
}

// The step of a launch for every status.
func TestStartupStep(t *testing.T) {
	for _, tc := range []struct {
		st   Status
		want StartupStep
	}{
		{Status{}, StartupWait},
		{Status{Known: true}, StartupProceed},
		{Status{Known: true, Supported: true}, StartupProceed},
		{Status{Known: true, Supported: true, Automatic: true}, StartupWait},
		{Status{Known: true, Supported: true, Automatic: true, Phase: Checking}, StartupWait},
		{Status{Known: true, Supported: true, Automatic: true, Phase: Downloading}, StartupWait},
		{Status{Known: true, Supported: true, Automatic: true, Phase: Ready}, StartupRestart},
		{Status{Known: true, Supported: true, Automatic: true, Phase: UpToDate}, StartupProceed},
		{Status{Known: true, Supported: true, Automatic: true, Phase: Failed}, StartupProceed},
		{Status{Known: true, Supported: true, Automatic: true, Phase: Available}, StartupProceed},
	} {
		if got := tc.st.StartupStep(); got != tc.want {
			t.Errorf("%+v: step %v, want %v", tc.st, got, tc.want)
		}
	}
}

// Install downloads on request with bounded progress publications, ends Ready, and then neither checks nor installs again.
func TestInstallReportsProgressAndEndsReady(t *testing.T) {
	r := manualRig(t)
	rel := &fakeRelease{version: "1.3.0", steps: [][2]int64{{10, 1000}, {11, 1000}, {12, 1000}, {500, 1000}, {1000, 1000}}}
	r.b.results = []checkResult{{rel: rel}}
	r.start()
	r.s.Install() // nothing to install yet
	r.s.Check()
	r.phase(Available)
	r.s.Install()
	var seen []int64
	st := r.until("ready", func(st Status) bool {
		if st.Phase == Downloading && st.Total > 0 {
			seen = append(seen, st.Downloaded)
		}
		return st.Phase == Ready
	})
	if st.Version != "1.3.0" || rel.calls != 1 {
		t.Fatalf("status %+v, %d installs", st, rel.calls)
	}
	if len(seen) != 3 || seen[0] != 10 || seen[1] != 500 || seen[2] != 1000 {
		t.Fatalf("progress publications %v (one a percent at most)", seen)
	}
	checks := r.b.count()
	r.s.Check()
	r.s.Install()
	if r.tm.fire() {
		t.Fatal("a background check is armed after the update was installed")
	}
	r.s.Close()
	if r.b.count() != checks || rel.calls != 1 {
		t.Fatalf("checked or installed again once ready: %d checks, %d installs", r.b.count(), rel.calls)
	}
}

// A failed install keeps the update and can be tried again.
func TestInstallFailureCanBeRetried(t *testing.T) {
	r := manualRig(t)
	rel := &fakeRelease{version: "1.3.0", err: errors.New("bad signature")}
	r.b.results = []checkResult{{rel: rel}}
	r.start()
	r.s.Check()
	r.phase(Available)
	r.s.Install()
	st := r.phase(Failed)
	if st.Err != "bad signature" || st.Version != "1.3.0" || !st.Manual {
		t.Fatalf("status %+v", st)
	}
	rel.err = nil
	r.s.Install()
	r.phase(Ready)
	if rel.calls != 2 {
		t.Fatalf("%d installs", rel.calls)
	}
}

// Close cancels a download in flight, returns, and publishes nothing afterwards; later calls do nothing.
func TestCloseCancelsADownload(t *testing.T) {
	r := manualRig(t)
	rel := &fakeRelease{version: "1.3.0", block: true}
	r.b.results = []checkResult{{rel: rel}}
	r.start()
	r.s.Check()
	r.phase(Available)
	r.s.Install()
	r.phase(Downloading)
	done := make(chan struct{})
	go func() { r.s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not return while a download was blocked")
	}
	for len(r.ch) > 0 {
		<-r.ch
	}
	r.s.Check()
	r.s.Install()
	r.s.SetAutomatic(false)
	r.s.Start()
	select {
	case st := <-r.ch:
		t.Fatalf("published after Close: %+v", st)
	case <-time.After(50 * time.Millisecond):
	}
	if st := r.s.Status(); st.Phase != Downloading {
		t.Fatalf("status changed after Close: %+v", st)
	}
}

// Subscribers get the publications in order, a removed one gets none, and nil is ignored.
func TestSubscribeOrderAndRemoval(t *testing.T) {
	r := manualRig(t)
	var mu sync.Mutex
	var got []Phase
	off := r.s.Subscribe(func(st Status) { mu.Lock(); got = append(got, st.Phase); mu.Unlock() })
	r.s.Subscribe(nil)
	r.start()
	r.s.Check()
	r.phase(UpToDate)
	off()
	r.s.Check()
	r.phase(UpToDate)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 || got[0] != Idle || got[1] != Checking || got[2] != UpToDate {
		t.Fatalf("got %v", got)
	}
}

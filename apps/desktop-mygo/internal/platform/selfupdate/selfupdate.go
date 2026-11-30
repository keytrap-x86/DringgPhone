// Package selfupdate is the application's own update flow over the toolkit's signed self-updater (mygo.Updater): it checks the
// update feed in the background and on request, downloads and installs a newer version on the user's request, and tells the
// screens where it stands. It draws nothing and imports no toolkit: the updater is behind Backend (main.go adapts
// mygo.Updater; tests pass a fake), so no test reaches the network or replaces a file.
//
// What it never does by itself: install (only Install, a user action, does) and restart (the caller owns the quit: a restart
// must go through the application's shutdown and never over a live call).
//
// Concurrency: every exported method is safe from any goroutine and returns at once. The blocking work (the probe of the
// install folder, the feed request, the download) runs on the service's own goroutines, never on the caller's. Subscribers
// are called through Options.Post (the UI goroutine in production), one call per change, in order.
package selfupdate

import (
	"context"
	"strconv"
	"sync"
	"time"
)

// Release is a newer version found by a check.
type Release interface {
	// Version is the version of the update; Notes its release notes (Markdown, possibly empty).
	Version() string
	Notes() string
	// Install downloads the update, verifies its signature and puts it in place of the app (BLOCKING). The running app is
	// not affected: the new version runs after a restart. progress may be called from any goroutine.
	Install(ctx context.Context, progress func(downloaded, total int64)) error
}

// Backend is the toolkit's updater.
type Backend interface {
	// Enabled reports whether this build can update itself (built with an update feed, and it can write where it is
	// installed). It may touch the disk: the service calls it off the caller's goroutine.
	Enabled() bool
	// Check asks the feed (BLOCKING). A nil Release with a nil error is "up to date".
	Check(ctx context.Context) (Release, error)
}

// Phase is where the update flow stands.
type Phase int

const (
	// Idle: nothing was checked yet in this run.
	Idle Phase = iota
	// Checking: a check is in flight.
	Checking
	// UpToDate: the last check found nothing newer.
	UpToDate
	// Available: a newer version was found and can be installed.
	Available
	// Downloading: the update is being downloaded and installed.
	Downloading
	// Ready: the update is installed; it runs after a restart.
	Ready
	// Failed: the last check or install failed (Status.Err says why); Status.Version is still set when an update is known.
	Failed
)

// Status is one publication of the service: a value, never shared.
type Status struct {
	// Known is false until the service has probed the build (Start); Supported tells whether it can update itself.
	Known     bool
	Supported bool
	Phase     Phase
	// Current is the running version; Version and Notes describe the update (Available, Downloading, Ready, or Failed after
	// an install).
	Current string
	Version string
	Notes   string
	// Downloaded and Total are the bytes of the download (Total 0: unknown).
	Downloaded, Total int64
	// Err is the failure text of Failed. It comes from the updater (a network or signature error); the screens sanitise and
	// bound it before showing it.
	Err string
	// Manual tells that the result answers a check the user asked for (the screens then say "up to date" or show the
	// failure; a background check that fails stays quiet).
	Manual bool
	// LastCheck is when a check last completed (zero: never). Automatic is the background-check preference.
	LastCheck time.Time
	Automatic bool
}

// KV is the string store of the two preferences (prefs.Store, prefs.Memory). Its calls may read or write a file: the service
// makes them on its own goroutines only.
type KV interface {
	Get(key string) (string, bool)
	Set(key, value string) error
}

// Timer is a stoppable one-shot timer.
type Timer interface{ Stop() bool }

// Options configure a Service. Backend is required.
type Options struct {
	Backend Backend
	// Current is the running version, shown beside the update's.
	Current string
	// Store keeps the preferences under KeyPrefix+"automatic" and KeyPrefix+"last-check"; nil: nothing is kept.
	Store     KV
	KeyPrefix string
	// Post runs fn on the goroutine the subscribers live on (the UI goroutine); nil: inline.
	Post func(fn func())
	// FirstDelay is the wait before the first background check (default 10 s); Interval the time between background checks
	// (default a day). A check is skipped while the last one is younger than Interval.
	FirstDelay, Interval time.Duration
	// CheckTimeout bounds one feed request (default 30 s).
	CheckTimeout time.Duration
	// Now and AfterFunc are the clock (tests).
	Now       func() time.Time
	AfterFunc func(d time.Duration, f func()) Timer
}

// Service is the update flow. Create it with New, then Start; Close ends it.
type Service struct {
	o Options

	mu      sync.Mutex
	st      Status
	release Release
	subs    map[int]func(Status)
	nextSub int
	started bool
	closed  bool
	timer   Timer
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	// storeMu serialises the writes of the automatic preference.
	storeMu sync.Mutex
}

// New builds a service; nothing runs and nothing is read until Start.
func New(o Options) *Service {
	if o.FirstDelay <= 0 {
		o.FirstDelay = 10 * time.Second
	}
	if o.Interval <= 0 {
		o.Interval = 24 * time.Hour
	}
	if o.CheckTimeout <= 0 {
		o.CheckTimeout = 30 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	if o.Post == nil {
		o.Post = func(fn func()) { fn() }
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{o: o, st: Status{Current: o.Current, Automatic: true}, subs: map[int]func(Status){}, ctx: ctx, cancel: cancel}
}

// Start probes the build and reads the preferences off the caller's goroutine, then arms the background checks. Idempotent.
func (s *Service) Start() {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		supported := s.o.Backend != nil && s.o.Backend.Enabled()
		automatic, last := true, time.Time{}
		if s.o.Store != nil {
			if v, ok := s.o.Store.Get(s.o.KeyPrefix + "automatic"); ok {
				automatic = v != "false"
			}
			if v, ok := s.o.Store.Get(s.o.KeyPrefix + "last-check"); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
					last = time.Unix(n, 0)
				}
			}
		}
		s.mu.Lock()
		s.st.Known, s.st.Supported, s.st.Automatic, s.st.LastCheck = true, supported, automatic, last
		s.armLocked(s.o.FirstDelay)
		s.publishLocked()
		s.mu.Unlock()
	}()
}

// Close stops the timer, cancels a check or a download in flight and waits for the service's goroutines. Nothing is published
// after it began (a publication already handed to Post may still run). Idempotent.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.subs = map[int]func(Status){}
	s.mu.Unlock()
	s.cancel()
	s.wg.Wait()
}

// Status is the current status.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Subscribe registers fn for every change (through Options.Post) and returns the function that removes it. nil is ignored.
func (s *Service) Subscribe(fn func(Status)) (off func()) {
	if fn == nil {
		return func() {}
	}
	s.mu.Lock()
	id := s.nextSub
	s.nextSub++
	s.subs[id] = fn
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.subs, id)
		s.mu.Unlock()
	}
}

// Check is the user's "Check for updates": it runs now whatever the preference and the age of the last check, and its result
// is marked Manual. Nothing happens while a check or a download runs, once an update is installed, or in a build that cannot
// update itself.
func (s *Service) Check() { s.check(true) }

// SetAutomatic turns the background checks on or off and keeps the choice.
func (s *Service) SetAutomatic(on bool) {
	s.mu.Lock()
	if s.closed || s.st.Automatic == on {
		s.mu.Unlock()
		return
	}
	s.st.Automatic = on
	if on {
		s.armLocked(s.o.FirstDelay)
	} else if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.publishLocked()
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		if s.o.Store == nil {
			return
		}
		// One writer at a time, and each writes the choice as it is then: quick changes cannot be kept out of order.
		s.storeMu.Lock()
		defer s.storeMu.Unlock()
		s.mu.Lock()
		now := s.st.Automatic
		s.mu.Unlock()
		_ = s.o.Store.Set(s.o.KeyPrefix+"automatic", strconv.FormatBool(now))
	}()
}

// Install downloads and installs the update that a check found (Available, or Failed after an install that can be tried
// again). The app keeps running; Ready follows, and the caller restarts when the user asks.
func (s *Service) Install() {
	s.mu.Lock()
	rel := s.release
	if s.closed || rel == nil || (s.st.Phase != Available && s.st.Phase != Failed) {
		s.mu.Unlock()
		return
	}
	s.st.Phase, s.st.Err, s.st.Downloaded, s.st.Total, s.st.Manual = Downloading, "", 0, 0, true
	s.publishLocked()
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		var lastPct int64 = -1
		err := rel.Install(s.ctx, func(done, total int64) {
			// One publication a percent at most: the download reports every chunk.
			pct := int64(0)
			if total > 0 {
				pct = done * 100 / total
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closed || s.st.Phase != Downloading || (pct == lastPct && done < total) {
				return
			}
			// A delta that fails starts over with the archive: the numbers may go back.
			lastPct = pct
			s.st.Downloaded, s.st.Total = done, total
			s.publishLocked()
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return
		}
		if err != nil {
			s.st.Phase, s.st.Err = Failed, err.Error()
		} else {
			s.st.Phase = Ready
			if s.timer != nil { // nothing more to look for in this run
				s.timer.Stop()
				s.timer = nil
			}
		}
		s.publishLocked()
	}()
}

// check runs one check; manual: asked by the user.
func (s *Service) check(manual bool) {
	s.mu.Lock()
	if s.closed || !s.st.Known || !s.st.Supported || s.st.Phase == Checking || s.st.Phase == Downloading || s.st.Phase == Ready {
		s.mu.Unlock()
		return
	}
	if !manual {
		if !s.st.Automatic {
			s.mu.Unlock()
			return
		}
		if age := s.o.Now().Sub(s.st.LastCheck); !s.st.LastCheck.IsZero() && age >= 0 && age < s.o.Interval {
			s.armLocked(s.o.Interval - age)
			s.mu.Unlock()
			return
		}
	}
	before := s.st
	s.st.Phase, s.st.Manual, s.st.Err = Checking, manual, ""
	s.publishLocked()
	s.wg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(s.ctx, s.o.CheckTimeout)
		rel, err := s.o.Backend.Check(ctx)
		cancel()
		now := s.o.Now()
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		switch {
		case err != nil && !manual && before.Phase == Available:
			// A background check that fails keeps the update already found.
			s.st.Phase, s.st.Manual = Available, false
		case err != nil:
			s.st.Phase, s.st.Err, s.st.Version, s.st.Notes = Failed, err.Error(), "", ""
			s.release = nil
		case rel == nil:
			s.st.Phase, s.st.Version, s.st.Notes, s.st.LastCheck = UpToDate, "", "", now
			s.release = nil
		default:
			s.st.Phase, s.st.Version, s.st.Notes, s.st.LastCheck = Available, rel.Version(), rel.Notes(), now
			s.release = rel
		}
		if s.st.Automatic {
			s.armLocked(s.o.Interval)
		}
		s.publishLocked()
		s.mu.Unlock()
		if err == nil && s.o.Store != nil {
			_ = s.o.Store.Set(s.o.KeyPrefix+"last-check", strconv.FormatInt(now.Unix(), 10))
		}
	}()
}

// armLocked schedules the next background check (replacing the pending one) when the build and the preference allow it.
func (s *Service) armLocked(d time.Duration) {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.closed || !s.st.Supported || !s.st.Automatic || s.st.Phase == Ready {
		return
	}
	s.timer = s.o.AfterFunc(d, func() { s.check(false) })
}

// publishLocked hands the current status to every subscriber through Post. Posting under the lock keeps the order of the
// publications; Post never runs fn inline in production (the UI queue), and the inline default of tests calls subscribers that
// must not call back into the service from the callback.
func (s *Service) publishLocked() {
	if len(s.subs) == 0 {
		return
	}
	st := s.st
	fns := make([]func(Status), 0, len(s.subs))
	for i := 0; i < s.nextSub; i++ {
		if fn, ok := s.subs[i]; ok {
			fns = append(fns, fn)
		}
	}
	s.o.Post(func() {
		for _, fn := range fns {
			fn(st)
		}
	})
}

// Package selfupdate is the application's own update flow over the toolkit's signed self-updater (mygo.Updater): it checks the
// update feed when the app starts, then once a day and on request, downloads and installs a newer version (by itself while the
// automatic preference is on, else on the user's request), and tells the screens where it stands. It draws nothing and imports no toolkit: the updater is behind Backend (main.go adapts
// mygo.Updater; tests pass a fake), so no test reaches the network or replaces a file.
//
// Start-up: Start checks at once, whatever the age of the last check. A check that fails (no network yet) is tried again after
// RetryDelay, doubled each time up to RetryMax, until one completes: a launch that came before the network still finds its update.
// Status.StartupStep tells a launch whether to wait for the flow, go on, or restart into the version just installed.
//
// What it never does by itself: restart (the caller owns the quit: a restart must go through the application's shutdown and
// never over a live call). With the automatic preference off it neither checks nor installs by itself.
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
	// LastCheck is when a check last completed (zero: never). Automatic is the preference: check by itself (at start, then
	// daily) and install what is found.
	LastCheck time.Time
	Automatic bool
}

// StartupStep is what a launch does about updates before it starts its engine.
type StartupStep int

const (
	// StartupWait: the flow is still probing, checking or downloading.
	StartupWait StartupStep = iota
	// StartupProceed: nothing to wait for (no update, a failure, automatic updates off, a build that cannot update itself).
	StartupProceed
	// StartupRestart: an update is installed; the launch restarts into it.
	StartupRestart
)

// StartupStep reads the step of a launch from a status. The caller bounds the wait itself: a feed that does not answer must
// not keep the app from starting.
func (st Status) StartupStep() StartupStep {
	switch {
	case !st.Known:
		return StartupWait
	case !st.Supported:
		return StartupProceed
	case st.Phase == Ready:
		return StartupRestart
	case st.Phase == Checking || st.Phase == Downloading:
		return StartupWait
	case st.Phase == Idle && st.Automatic:
		return StartupWait // Start publishes Checking with the probe; Idle is seen only before it
	}
	return StartupProceed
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
	// FirstDelay is the wait before the background check that follows turning the automatic preference on (default 10 s);
	// Interval the time between background checks (default a day). Such a check is skipped while the last one is younger than
	// Interval; the check of Start never is.
	FirstDelay, Interval time.Duration
	// RetryDelay is the wait before a failed check is tried again (default 15 s), doubled after every failure in a row up to
	// RetryMax (default 10 min).
	RetryDelay, RetryMax time.Duration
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
	// failures counts the checks and automatic installs that failed in a row (the retry backoff).
	failures int
	// autoTries counts the automatic installs of the update known that failed (at most autoInstallTries are made in a row).
	autoTries int
	timer     Timer
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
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
	if o.RetryDelay <= 0 {
		o.RetryDelay = 15 * time.Second
	}
	if o.RetryMax <= 0 {
		o.RetryMax = 10 * time.Minute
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

// Start probes the build and reads the preferences off the caller's goroutine, then checks at once when the build and the
// preference allow it (the first publication is then already Checking). Idempotent.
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
		if s.closed {
			s.mu.Unlock()
			return
		}
		s.st.Known, s.st.Supported, s.st.Automatic, s.st.LastCheck = true, supported, automatic, last
		if !s.checkLocked(checkStartup) {
			s.publishLocked()
		}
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
func (s *Service) Check() {
	s.mu.Lock()
	s.checkLocked(checkManual)
	s.mu.Unlock()
}

// SetAutomatic turns the automatic updates (the checks and the installs the flow makes by itself) on or off and keeps the choice.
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
	s.installLocked(true)
	s.mu.Unlock()
}

// installLocked starts the download of the update found; manual: asked by the user (an install the flow starts by itself stays
// quiet when it fails: the update is Available again and the next background check tries again).
func (s *Service) installLocked(manual bool) {
	rel := s.release
	if s.closed || rel == nil || (s.st.Phase != Available && s.st.Phase != Failed) {
		return
	}
	s.st.Phase, s.st.Err, s.st.Downloaded, s.st.Total, s.st.Manual = Downloading, "", 0, 0, manual
	if s.timer != nil { // no check while it downloads; the end arms what follows
		s.timer.Stop()
		s.timer = nil
	}
	s.publishLocked()
	s.wg.Add(1)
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
		switch {
		case err == nil:
			s.st.Phase = Ready // nothing more to look for in this run: no timer is armed
		case manual:
			s.st.Phase, s.st.Err = Failed, err.Error()
			s.armLocked(s.o.Interval)
		default:
			// Quiet, and bounded: after autoInstallTries the next step is the daily check (a release that cannot be installed
			// must not be downloaded again every few minutes by every copy).
			s.st.Phase = Available
			s.autoTries++
			next := s.retryDelayLocked()
			if s.autoTries >= autoInstallTries {
				next = s.o.Interval
			}
			s.armLocked(next)
		}
		s.publishLocked()
	}()
}

// autoInstallTries is how many times in a row the flow tries by itself to install one update before it leaves it to the daily
// check (and to the user's button).
const autoInstallTries = 3

// The three kinds of check.
type checkKind int

const (
	// checkBackground: the timer's. Skipped while the last check is younger than Interval.
	checkBackground checkKind = iota
	// checkStartup: the one of Start. It runs whatever the age of the last check.
	checkStartup
	// checkManual: the user's. It runs whatever the preference, and its result is marked Manual.
	checkManual
)

// checkLocked starts one check and reports whether it did (it then published Checking). An update found by a check that is not
// the user's is installed at once while the automatic preference is on.
func (s *Service) checkLocked(kind checkKind) bool {
	if s.closed || !s.st.Known || !s.st.Supported || s.st.Phase == Checking || s.st.Phase == Downloading || s.st.Phase == Ready {
		return false
	}
	manual := kind == checkManual
	if !manual {
		if !s.st.Automatic {
			return false
		}
		// The age rule does not hold a retry back: a check that failed is owed, however recent the last one that completed.
		if age := s.o.Now().Sub(s.st.LastCheck); kind == checkBackground && s.failures == 0 && !s.st.LastCheck.IsZero() && age >= 0 && age < s.o.Interval {
			s.armLocked(s.o.Interval - age)
			return false
		}
	}
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.st.Phase, s.st.Manual, s.st.Err = Checking, manual, ""
	s.publishLocked()
	s.wg.Add(1)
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
		next := s.o.Interval
		if err != nil {
			next = s.retryDelayLocked()
		} else {
			s.failures = 0
		}
		switch {
		case err != nil:
			s.st.Phase, s.st.Err, s.st.Version, s.st.Notes = Failed, err.Error(), "", ""
			s.release = nil
		case rel == nil:
			s.st.Phase, s.st.Version, s.st.Notes, s.st.LastCheck = UpToDate, "", "", now
			s.release = nil
		default:
			if rel.Version() != s.st.Version {
				s.autoTries = 0
			}
			s.st.Phase, s.st.Version, s.st.Notes, s.st.LastCheck = Available, rel.Version(), rel.Notes(), now
			s.release = rel
		}
		if err == nil && rel != nil && !manual && s.st.Automatic {
			s.installLocked(false) // publishes Downloading: Available is never seen in between
		} else {
			s.armLocked(next)
			s.publishLocked()
		}
		s.mu.Unlock()
		if err == nil && s.o.Store != nil {
			_ = s.o.Store.Set(s.o.KeyPrefix+"last-check", strconv.FormatInt(now.Unix(), 10))
		}
	}()
	return true
}

// retryDelayLocked counts one more failure and returns the wait before the next try: RetryDelay, doubled for every failure in
// a row, at most RetryMax.
func (s *Service) retryDelayLocked() time.Duration {
	d := s.o.RetryDelay
	for i := 0; i < s.failures && d < s.o.RetryMax; i++ {
		d *= 2
	}
	s.failures++
	return min(d, s.o.RetryMax)
}

// armLocked schedules the next background step (a check, or the install of an update already known), replacing the pending
// one, when the build and the preference allow it.
func (s *Service) armLocked(d time.Duration) {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.closed || !s.st.Supported || !s.st.Automatic || s.st.Phase == Ready {
		return
	}
	s.timer = s.o.AfterFunc(d, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.st.Phase == Available && s.st.Automatic && s.release != nil && s.autoTries < autoInstallTries {
			// An update is known and not installed (found by the user's check, or its automatic install failed): install it.
			// Past the tries, the feed is asked again instead (once a day): it may have a release that installs.
			s.installLocked(false)
			return
		}
		s.checkLocked(checkBackground)
	})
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

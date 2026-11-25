//go:build windows

package instance

import (
	"errors"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// Windows transport: a session-local named mutex decides who is primary; a named pipe carries the second launch's message
// to it. COMPILE-CHECKED ONLY (GOOS=windows build, vet, test -c): never executed on Windows by this work. Every point below
// that depends on how Windows behaves is a REASONED claim, listed in the report under "a human must check on Windows".
//
// SCOPE (F6f): per SESSION. The mutex is `Local\...` (session-local); the pipe name carries the session id (EndpointFor), so
// the two have the same scope: a second session of the same user elects its own primary instead of failing to create the pipe
// and running a second instance unnoticed.
//
// OS APIs (golang.org/x/sys/windows): CreateMutex + ERROR_ALREADY_EXISTS; CreateNamedPipe (PIPE_ACCESS_DUPLEX, byte mode,
// PIPE_WAIT, PIPE_REJECT_REMOTE_CLIENTS, FILE_FLAG_FIRST_PIPE_INSTANCE for the first instance so a squatter cannot pre-create
// the name; default security descriptor: only the owner, SYSTEM and administrators may write), ConnectNamedPipe,
// DisconnectNamedPipe, CancelIoEx (timeouts and wake-up), GetNamedPipeServerProcessId and user32!AllowSetForegroundWindow (the
// second process, which the user just started and which may therefore take the foreground, passes that right to the primary
// so its window can come to the front).
//
// CancelIoEx(h, nil) cancels every pending request on the handle, including SYNCHRONOUS calls (ReadFile, WriteFile,
// ConnectNamedPipe) blocked in another thread (documented behaviour). It cancels only what is pending at that moment: a call
// issued later is not affected. Everything below that cancels therefore does so REPEATEDLY until the other side is seen to
// have finished (cancelUntilDone, closeLoop), instead of once.

const (
	cancelEvery = 5 * time.Millisecond
	cancelGrace = time.Second
)

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// NewManager returns the mutex + named pipe manager of ep.
func NewManager(ep Endpoint) Manager { return &winManager{ep: ep} }

type winManager struct{ ep Endpoint }

// Acquire blocks for at most AcquireTimeout (4 s) in total (F6a: it was up to 20 attempts x 2.1 s): every attempt is clipped to
// the time that is left. The mutex is retried at every round, so a primary that exits while we wait is replaced.
func (m *winManager) Acquire(msg Forwarded) (Result, error) {
	name, err := windows.UTF16PtrFromString(m.ep.MutexName)
	if err != nil {
		return Result{}, setupError(err, "bad mutex name")
	}
	wire, encErr := Encode(msg)
	deadline := time.Now().Add(AcquireTimeout)
	var out Result
	var outErr error
	decided := false
	ferr := forwardUntil(deadline, time.Now, time.Sleep, func(left time.Duration) error {
		h, err := windows.CreateMutex(nil, false, name)
		if h == 0 {
			out, outErr, decided = Result{}, setupError(err, "CreateMutex failed"), true
			return nil
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			// We created the mutex: we are the primary. The pipe is created while we hold it, so a second launch that sees the
			// mutex but not yet the pipe (ERROR_FILE_NOT_FOUND) simply retries.
			first, perr := createFirstPipe(m.ep.Address, deadline)
			if perr != nil {
				_ = windows.CloseHandle(h)
				out, outErr = Result{}, setupError(perr, "cannot create the pipe %s", m.ep.Address)
			} else {
				out = Result{Role: RolePrimary, Server: newWinServer(m.ep.Address, h, first)}
			}
			decided = true
			return nil
		}
		_ = windows.CloseHandle(h)
		return forwardPipe(m.ep.Address, wire, left)
	})
	if decided {
		out.Dropped = droppedOf(encErr)
		return out, outErr
	}
	if ferr != nil {
		// DEVIATION (PLAT-021): never "forwarded" without an acknowledgement; the caller gets an error.
		return Result{}, unresponsive(ferr, "pipe %s (waited at most %v)", m.ep.Address, AcquireTimeout)
	}
	return Result{Role: RoleForwarded, Dropped: droppedOf(encErr)}, nil
}

// createFirstPipe creates the first pipe instance while we hold the mutex, retrying until the deadline. A dying primary closes
// its handles one at a time, so its mutex can already be gone while its last pipe instance still exists: the first-instance
// flag then fails (access denied) for a moment. Giving up at once would run this process WITHOUT the guard, and the next launch
// would become a second primary. (A squatter that really owns the name costs the whole bound, then a setup error.)
func createFirstPipe(name string, deadline time.Time) (windows.Handle, error) {
	for {
		h, err := createPipe(name, true)
		if err == nil {
			return h, nil
		}
		if time.Until(deadline) <= 0 {
			return 0, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func createPipe(name string, firstInstance bool) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	flags := uint32(windows.PIPE_ACCESS_DUPLEX)
	if firstInstance {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	return windows.CreateNamedPipe(p, flags,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		windows.PIPE_UNLIMITED_INSTANCES, 4096, 4096, 0, nil)
}

var errCancelled = errors.New("the operation did not finish in time")

// cancelUntilDone runs fn in a goroutine and waits for it at most timeout. On timeout it cancels the pending I/O of h
// (CancelIoEx) REPEATEDLY, every cancelEvery, until fn has returned. (F6e: the old code cancelled ONCE and then waited for the
// goroutine without end: a cancel that landed before the goroutine had issued its read found nothing to cancel, and the read
// that started right after blocked for ever.) After cancelGrace without success it stops waiting and returns errCancelled; the
// goroutine then ends when the handle is closed or the peer goes away.
func cancelUntilDone(h windows.Handle, timeout time.Duration, fn func() error) error {
	res := make(chan error, 1)
	go func() { res <- fn() }()
	t := time.NewTimer(timeout)
	select {
	case err := <-res:
		t.Stop()
		return err
	case <-t.C:
	}
	grace := time.NewTimer(cancelGrace)
	defer grace.Stop()
	tick := time.NewTicker(cancelEvery)
	defer tick.Stop()
	for {
		_ = windows.CancelIoEx(h, nil)
		select {
		case <-res:
			return errCancelled
		case <-tick.C:
		case <-grace.C:
			return errCancelled
		}
	}
}

// forwardPipe sends the encoded message and requires the primary's "OK\n" within min(ioTimeout, timeout).
func forwardPipe(pipe string, wire []byte, timeout time.Duration) error {
	if timeout > ioTimeout {
		timeout = ioTimeout
	}
	if timeout <= 0 {
		return errors.New("no time left")
	}
	f, err := os.OpenFile(pipe, os.O_RDWR, 0) // ERROR_FILE_NOT_FOUND (not created yet) and ERROR_PIPE_BUSY are transient
	if err != nil {
		return err
	}
	defer f.Close()
	h := windows.Handle(f.Fd())
	var pid uint32
	if windows.GetNamedPipeServerProcessId(h, &pid) == nil {
		procAllowSetForegroundWindow.Call(uintptr(pid)) // failure only means the window may not come to the front
	}
	return cancelUntilDone(h, timeout, func() error {
		if _, err := f.Write(wire); err != nil {
			return err
		}
		var reply [3]byte
		if _, err := readFull(f, reply[:]); err != nil {
			return err
		}
		if string(reply[:]) != "OK\n" {
			return errUnexpectedReply
		}
		return nil
	})
}

func readFull(f *os.File, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := f.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

type winServer struct {
	name  string
	mutex windows.Handle
	first windows.Handle

	d *deliverer

	mu       sync.Mutex
	started  bool
	closed   bool
	cur      windows.Handle // the instance the accept loop is (about to be) blocked in ConnectNamedPipe on; 0 when none
	conns    map[windows.Handle]struct{}
	wg       sync.WaitGroup // handler goroutines (tracked, F6c)
	loopDone chan struct{}
}

func newWinServer(name string, mutex, first windows.Handle) *winServer {
	return &winServer{name: name, mutex: mutex, first: first, d: newDeliverer(), conns: map[windows.Handle]struct{}{}, loopDone: make(chan struct{})}
}

// Serve starts receiving; see unixServer.Serve (queue + one delivery goroutine). At most maxConns connections are served at once
// (F6b); further ones are disconnected and retry within the client's own bound.
func (s *winServer) Serve(sink func(Forwarded)) {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.d.start(sink)
	s.mu.Unlock()
	go s.acceptLoop()
}

func (s *winServer) acceptLoop() {
	defer close(s.loopDone)
	sem := make(chan struct{}, maxConns)
	h := s.first
	failures := 0
	for {
		if h == 0 {
			var err error
			if h, err = createPipe(s.name, false); err != nil {
				if s.isClosed() || failures >= 20 {
					return // the listener ends; the app keeps running
				}
				failures++
				time.Sleep(50 * time.Millisecond)
				continue
			}
		}
		// Publish the instance BEFORE blocking, under the lock that Close sets `closed` under: either Close sees cur and
		// cancels it (repeatedly, see Close), or this loop sees `closed` and never blocks.
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = windows.CloseHandle(h)
			return
		}
		s.cur = h
		s.mu.Unlock()
		err := windows.ConnectNamedPipe(h, nil)
		s.mu.Lock()
		s.cur = 0
		closed := s.closed
		s.mu.Unlock()
		if closed {
			_ = windows.CloseHandle(h)
			return
		}
		if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			_ = windows.CloseHandle(h)
			h = 0
			time.Sleep(50 * time.Millisecond)
			continue
		}
		failures = 0
		connected := h
		h, _ = createPipe(s.name, false) // the next instance is ready before this one is served (0 on failure: made at the top)
		select {
		case sem <- struct{}{}:
		default:
			_ = windows.DisconnectNamedPipe(connected) // over the cap: dropped
			_ = windows.CloseHandle(connected)
			continue
		}
		if !s.track(connected) {
			<-sem
			_ = windows.CloseHandle(connected)
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return
		}
		go func() {
			defer s.wg.Done()
			defer func() { <-sem }()
			s.handle(connected)
		}()
	}
}

func (s *winServer) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *winServer) track(h windows.Handle) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[h] = struct{}{}
	s.wg.Add(1)
	return true
}

func (s *winServer) untrack(h windows.Handle) {
	s.mu.Lock()
	delete(s.conns, h)
	s.mu.Unlock()
}

// handle serves one connection: read (bounded), decode, queue, acknowledge, and wait until the client has taken the reply.
func (s *winServer) handle(h windows.Handle) {
	f := os.NewFile(uintptr(h), s.name)
	defer f.Close() // closes the handle (runs last)
	defer windows.DisconnectNamedPipe(h)
	defer s.untrack(h) // runs first: Close must not cancel I/O on a handle number that is already closed (and may be reused)

	var raw []byte
	var ok bool
	if err := cancelUntilDone(h, ioTimeout, func() error { raw, ok = readMessage(f); return nil }); err != nil || !ok {
		return
	}
	msg, err := Decode(raw)
	if err != nil {
		return // no reply, no delivery (PLAT-016)
	}
	// OK only AFTER the message is queued (F5); the sink is never called from here.
	if !s.d.enqueue(msg) {
		return
	}
	// F6c: DisconnectNamedPipe discards data the client has not read yet, so the reply must be taken before it. The old code
	// called FlushFileBuffers (no timeout: a client that never reads blocked the handler for ever). Now: write the reply, then
	// read until the client closes its end (it does, right after reading the 3 bytes); both under one bounded, repeatedly
	// cancelled wait. A client that never closes costs ioTimeout, not a goroutine for ever.
	_ = cancelUntilDone(h, ioTimeout, func() error {
		if _, err := f.Write([]byte("OK\n")); err != nil {
			return err
		}
		var b [1]byte
		_, _ = f.Read(b[:]) // io.EOF / broken pipe once the client has read the reply and closed
		return nil
	})
}

// Close stops listening, refuses further launches, wakes everything that blocks, waits (bounded by CloseTimeout in total) for
// the accept loop, the handlers and the queued deliveries, and releases the mutex. Safe from any goroutine; idempotent.
//
// F6d: the accept loop is woken with CancelIoEx on the instance it blocks on, REPEATEDLY until it has ended (not by connecting
// a throw-away client, which misses when every pipe instance is busy). The loop publishes the instance under the mutex Close
// sets `closed` under, and re-checks `closed` before every ConnectNamedPipe, so after Close has set the flag the loop can block
// at most once more, and the next cancel (5 ms later) frees it.
func (s *winServer) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	started := s.started
	s.mu.Unlock()

	s.d.refuse()
	deadline := time.Now().Add(CloseTimeout)
	if !started {
		if s.first != 0 {
			_ = windows.CloseHandle(s.first)
		}
	} else {
		handlersDone := make(chan struct{})
		go func() { s.wg.Wait(); close(handlersDone) }()
		loopEnded, handlersEnded := false, false
		for !(loopEnded && handlersEnded) && time.Now().Before(deadline) {
			s.mu.Lock()
			var hs []windows.Handle
			if s.cur != 0 {
				hs = append(hs, s.cur)
			}
			for c := range s.conns {
				hs = append(hs, c)
			}
			s.mu.Unlock()
			for _, h := range hs {
				_ = windows.CancelIoEx(h, nil)
			}
			var loop, handlers <-chan struct{} // a nil channel is never ready: no busy loop once one side is done
			if !loopEnded {
				loop = s.loopDone
			}
			if !handlersEnded {
				handlers = handlersDone
			}
			select {
			case <-loop:
				loopEnded = true
			case <-handlers:
				handlersEnded = true
			case <-time.After(cancelEvery):
			}
		}
	}
	drained := s.d.wait(max(time.Until(deadline), 0))
	err := windows.CloseHandle(s.mutex)
	if !drained {
		return ErrCloseTimeout
	}
	return err
}

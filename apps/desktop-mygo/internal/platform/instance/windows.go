//go:build windows

package instance

import (
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// Windows transport: a session-local named mutex decides who is primary; a named pipe carries the second launch's message
// to it. COMPILE-CHECKED ONLY (GOOS=windows build, vet, test -c): never executed on Windows by this work.
//
// OS APIs (golang.org/x/sys/windows, already an indirect requirement): CreateMutex + ERROR_ALREADY_EXISTS;
// CreateNamedPipe (PIPE_ACCESS_DUPLEX, byte mode, PIPE_WAIT, PIPE_REJECT_REMOTE_CLIENTS, FILE_FLAG_FIRST_PIPE_INSTANCE for the
// first instance so a squatter cannot pre-create the name; default security descriptor: only the owner, SYSTEM and
// administrators may write), ConnectNamedPipe, DisconnectNamedPipe, CancelIoEx (read timeout), GetNamedPipeServerProcessId
// and user32!AllowSetForegroundWindow (the second process, which the user just started and which may therefore take the
// foreground, passes that right to the primary so its window can come to the front).

const (
	retryAttempts = 20
	retryPause    = 100 * time.Millisecond
)

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// NewManager returns the mutex + named pipe manager of ep.
func NewManager(ep Endpoint) Manager { return &winManager{ep: ep} }

type winManager struct{ ep Endpoint }

func (m *winManager) Acquire(msg Forwarded) (Result, error) {
	name, err := windows.UTF16PtrFromString(m.ep.MutexName)
	if err != nil {
		return Result{}, setupError(err, "bad mutex name")
	}
	h, err := windows.CreateMutex(nil, false, name)
	if h == 0 {
		return Result{}, setupError(err, "CreateMutex failed")
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		_ = windows.CloseHandle(h)
		// The primary may still be starting: retry for about 2 s, and require its acknowledgement.
		ferr := forwardWithRetry(retryAttempts, retryPause, time.Sleep, func() error { return forwardPipe(m.ep.Address, msg) })
		if ferr == nil {
			return Result{Role: RoleForwarded}, nil
		}
		// DEVIATION (PLAT-021): never "forwarded" without an acknowledgement; the caller gets an error.
		return Result{}, unresponsive(ferr, "pipe %s after %d attempts", m.ep.Address, retryAttempts)
	}
	first, err := createPipe(m.ep.Address, true)
	if err != nil {
		_ = windows.CloseHandle(h)
		return Result{}, setupError(err, "cannot create the pipe %s", m.ep.Address)
	}
	return Result{Role: RolePrimary, Server: &winServer{name: m.ep.Address, mutex: h, first: first}}, nil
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

// forwardPipe sends msg and requires the primary's "OK\n" within the timeout (Rust ignored the reply content and had no timeout).
func forwardPipe(pipe string, msg Forwarded) error {
	f, err := os.OpenFile(pipe, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	var pid uint32
	if windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &pid) == nil {
		procAllowSetForegroundWindow.Call(uintptr(pid)) // failure only means the window may not come to the front
	}
	res := make(chan error, 1)
	go func() {
		if _, err := f.Write(Encode(msg)); err != nil {
			res <- err
			return
		}
		var reply [3]byte
		if _, err := io.ReadFull(f, reply[:]); err != nil {
			res <- err
			return
		}
		if string(reply[:]) != "OK\n" {
			res <- errors.New("unexpected reply")
			return
		}
		res <- nil
	}()
	select {
	case err := <-res:
		f.Close()
		return err
	case <-time.After(ioTimeout):
		_ = windows.CancelIoEx(windows.Handle(f.Fd()), nil)
		f.Close()
		return errors.New("the primary did not answer in time")
	}
}

const ioTimeout = 2 * time.Second

type winServer struct {
	name  string
	mutex windows.Handle
	first windows.Handle

	mu      sync.Mutex
	started bool
	closed  bool
	sinkMu  sync.Mutex
	done    chan struct{}
}

func (s *winServer) Serve(sink func(Forwarded)) {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.done = make(chan struct{})
	s.mu.Unlock()
	go func() {
		defer close(s.done)
		h := s.first
		for {
			if h == 0 {
				var err error
				if h, err = createPipe(s.name, false); err != nil {
					return // the listener ends; the app keeps running
				}
			}
			err := windows.ConnectNamedPipe(h, nil)
			if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
				_ = windows.CloseHandle(h)
				h = 0
				if s.isClosed() {
					return
				}
				time.Sleep(50 * time.Millisecond)
				continue
			}
			if s.isClosed() {
				_ = windows.CloseHandle(h)
				return
			}
			go s.handle(h, sink)
			h = 0
		}
	}()
}

func (s *winServer) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func (s *winServer) handle(h windows.Handle, sink func(Forwarded)) {
	f := os.NewFile(uintptr(h), s.name)
	defer f.Close()
	type readResult struct {
		buf []byte
		ok  bool
	}
	res := make(chan readResult, 1)
	go func() {
		buf := make([]byte, 0, 256)
		chunk := make([]byte, 1024)
		for {
			n, err := f.Read(chunk)
			buf = append(buf, chunk[:n]...)
			if len(buf) > MaxMessage {
				res <- readResult{nil, false}
				return
			}
			if IsComplete(buf) {
				res <- readResult{buf, true}
				return
			}
			if err != nil {
				res <- readResult{buf, errors.Is(err, io.EOF)}
				return
			}
		}
	}()
	var rr readResult
	select {
	case rr = <-res:
	case <-time.After(ioTimeout):
		_ = windows.CancelIoEx(h, nil)
		<-res
		_ = windows.DisconnectNamedPipe(h)
		return
	}
	if rr.ok {
		if msg, err := Decode(rr.buf); err == nil {
			if _, err := f.Write([]byte("OK\n")); err == nil {
				_ = f.Sync() // FlushFileBuffers: the client has read the reply before we disconnect
				s.sinkMu.Lock()
				if !s.isClosed() && sink != nil {
					sink(msg)
				}
				s.sinkMu.Unlock()
			}
		}
	}
	_ = windows.DisconnectNamedPipe(h)
}

func (s *winServer) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	started := s.started
	s.mu.Unlock()
	if started {
		// Wake the blocking ConnectNamedPipe with a throw-away client, then wait for the loop to end.
		if f, err := os.OpenFile(s.name, os.O_RDWR, 0); err == nil {
			f.Close()
		}
		<-s.done
	} else if s.first != 0 {
		_ = windows.CloseHandle(s.first)
	}
	return windows.CloseHandle(s.mutex)
}

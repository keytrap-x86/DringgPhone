//go:build unix

package instance

import (
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// Unix-domain socket transport (Linux, macOS). Executed by the tests on the build host.
//
// Stale sockets: when bind reports the address in use but nobody accepts (connect refused or the file is gone), the file is
// a leftover of a crashed primary and is removed (only if it IS a socket owned by this user; anything else is never
// deleted) and bind is retried once. Two launches racing to take over the same stale socket can still remove each other's
// fresh socket (as in Rust); the loser then sees ErrSetupFailed or forwards, never corrupts data.

const ioTimeout = 2 * time.Second

// maxConns bounds the connections served at once (Rust served one at a time; a slow client blocked the others for 2 s).
const maxConns = 8

// NewManager returns the Unix socket manager of ep.
func NewManager(ep Endpoint) Manager { return &unixManager{ep: ep} }

type unixManager struct{ ep Endpoint }

func isSocketOwnedByUs(path string) (isSocket, ours bool, err error) {
	st, err := os.Lstat(path)
	if err != nil {
		return false, false, err
	}
	if st.Mode()&os.ModeSocket == 0 {
		return false, false, nil
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	return true, !ok || int(sys.Uid) == os.Getuid(), nil
}

func forward(path string, msg Forwarded) error {
	c, err := net.DialTimeout("unix", path, ioTimeout)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(ioTimeout))
	if _, err := c.Write(Encode(msg)); err != nil {
		return err
	}
	var reply [3]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return err
	}
	if string(reply[:]) != "OK\n" {
		return errors.New("unexpected reply")
	}
	return nil
}

func (m *unixManager) Acquire(msg Forwarded) (Result, error) {
	path := m.ep.Address
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Result{}, setupError(err, "cannot create %s", dir)
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		srv, err := listen(path)
		if err == nil {
			return Result{Role: RolePrimary, Server: srv}, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return Result{}, setupError(err, "cannot listen on %s", path)
		}
		// In use: something is at the path. Never touch what is not a socket of ours.
		isSock, ours, serr := isSocketOwnedByUs(path)
		switch {
		case serr != nil && !errors.Is(serr, fs.ErrNotExist):
			return Result{}, setupError(serr, "cannot inspect %s", path)
		case serr == nil && !isSock:
			return Result{}, setupError(nil, "%s exists and is not a socket", path)
		case serr == nil && !ours:
			return Result{}, setupError(nil, "%s belongs to another user", path)
		}
		ferr := forward(path, msg)
		if ferr == nil {
			return Result{Role: RoleForwarded}, nil
		}
		stale := errors.Is(ferr, syscall.ECONNREFUSED) || errors.Is(ferr, fs.ErrNotExist)
		if attempt == 0 && stale {
			if serr == nil {
				if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return Result{}, setupError(err, "cannot remove the stale socket %s", path)
				}
			}
			continue
		}
		return Result{}, unresponsive(ferr, "%s", path)
	}
	return Result{}, setupError(nil, "the instance socket %s could not be taken over", path)
}

type unixServer struct {
	path string
	ln   *net.UnixListener
	st   os.FileInfo // our socket file, taken right after bind

	mu      sync.Mutex
	started bool
	closed  bool
	wg      sync.WaitGroup
	sinkMu  sync.Mutex
}

func listen(path string) (*unixServer, error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	ul := ln.(*net.UnixListener)
	// Go would unlink the path on Close even when a newer primary has replaced the file: we check SameFile ourselves.
	ul.SetUnlinkOnClose(false)
	// The runtime dir is private (0700); the socket is made owner-only as well.
	if err := os.Chmod(path, 0o600); err != nil {
		ul.Close()
		_ = os.Remove(path)
		return nil, err
	}
	st, _ := os.Lstat(path)
	return &unixServer{path: path, ln: ul, st: st}, nil
}

func (s *unixServer) Serve(sink func(Forwarded)) {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()
	sem := make(chan struct{}, maxConns)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			c, err := s.ln.AcceptUnix()
			if err != nil {
				return
			}
			select {
			case sem <- struct{}{}:
			default:
				c.Close() // too many at once: dropped
				continue
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				defer func() { <-sem }()
				defer c.Close()
				s.handle(c, sink)
			}()
		}
	}()
}

// readMessage reads one bounded, self-delimited message (PLAT-015).
func readMessage(c net.Conn) ([]byte, bool) {
	_ = c.SetReadDeadline(time.Now().Add(ioTimeout))
	buf := make([]byte, 0, 256)
	chunk := make([]byte, 1024)
	for {
		n, err := c.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > MaxMessage {
			return nil, false
		}
		if IsComplete(buf) {
			return buf, true
		}
		if err != nil {
			// EOF before the END line: handed to Decode like Rust (it answers Incomplete); a timeout drops it
			return buf, errors.Is(err, io.EOF)
		}
	}
}

func (s *unixServer) handle(c net.Conn, sink func(Forwarded)) {
	raw, ok := readMessage(c)
	if !ok {
		return
	}
	msg, err := Decode(raw)
	if err != nil {
		return // no reply, no delivery (PLAT-016)
	}
	_ = c.SetWriteDeadline(time.Now().Add(ioTimeout))
	if _, err := c.Write([]byte("OK\n")); err != nil {
		return
	}
	s.sinkMu.Lock()
	defer s.sinkMu.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if !closed && sink != nil {
		sink(msg)
	}
}

func (s *unixServer) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	err := s.ln.Close()
	s.wg.Wait()
	// Remove the file only if it is still OURS: a successor primary may have replaced it.
	if cur, e := os.Lstat(s.path); e == nil && s.st != nil && os.SameFile(cur, s.st) {
		_ = os.Remove(s.path)
	}
	return err
}

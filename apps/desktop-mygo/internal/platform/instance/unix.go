//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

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

// Unix-domain socket transport (Linux, macOS, BSDs). Executed by the tests on the build host.
//
// ELECTION (F1/F2). The primary is decided by an exclusive advisory lock, flock(LOCK_EX|LOCK_NB), on a SIDECAR LOCK FILE next
// to the socket (same private directory; the name comes from the same identity: see EndpointFor). The lock is held for the
// life of the primary (until Server.Close or the process ends: the kernel releases it on any death, so a killed primary
// leaves a stale socket and a stale lock FILE but no lock). The lock file is opened with O_NOFOLLOW|O_CLOEXEC, mode 0600, and
// is NEVER unlinked (unlinking a lock file lets two processes lock two different inodes).
//
//   - The lock holder is the only process that may inspect, unlink and bind the socket. Between bind and listen the socket
//     exists but refuses connections; nobody else judges it stale, because nobody else holds the lock. The old design
//     (bind; on EADDRINUSE judge a refusing socket stale and unlink it) elected several primaries in about a quarter of the
//     measured rounds, and on macOS two simultaneous first launches got EEXIST and ran "anyway" without single instance.
//   - A process that cannot get the lock is a secondary. It forwards, and while the primary is still binding (no socket yet:
//     ENOENT; bound but not listening: ECONNREFUSED) or its connection was dropped, it retries, trying the lock again at every
//     round (so a primary that exits meanwhile is replaced instead of reported unresponsive). It returns
//     ErrPrimaryUnresponsive only after AcquireTimeout.
//   - EEXIST can no longer mean "run anyway": a lock holder never races another binder. The one process that is not
//     lock-aware (the Rust app of the same identity, sharing the endpoint during the migration) is handled by probing: a lock
//     holder that finds a socket first tries to forward to it; only a refused/missing connection counts as stale.
//
// The directory is verified before anything is created in it (prepareDir): a symlink, a foreign owner, or group/world access
// is refused, so no other user can pre-create or swap the socket or lock file.
//
// The socket is created inside that 0700 directory and then chmod'ed 0600. Between bind and chmod the socket has the
// umask-dependent mode (0755/0777 minus umask), but no other user can reach it: the directory is closed to them. That makes the
// window harmless without changing the process-wide umask (which would race with other goroutines creating files).

// NewManager returns the Unix socket manager of ep.
func NewManager(ep Endpoint) Manager { return &unixManager{ep: ep} }

type unixManager struct{ ep Endpoint }

// currentUID is the owner every directory, lock and socket must have (a seam for the foreign-owner tests).
var currentUID = os.Geteuid

func ownerOf(st os.FileInfo) (uid int, ok bool) {
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(sys.Uid), true
}

// prepareDir makes sure dir exists and is private to us: created 0700 when missing; an existing one must be a real directory
// (not a symlink: only the LAST component is checked, the user's home may legitimately sit behind links), owned by us, with no
// group or world access. When tighten is set (the identity data folder, or the hashed private folder: both are ours) a
// loose mode is repaired to 0700; otherwise (the runtime directory, which the system created) it is refused. A directory we
// did not create and do not own by identity is never chmod'ed.
func prepareDir(dir string, tighten bool) error {
	if dir == "" {
		dir = "."
	}
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		if err := mkdirAllPrivate(dir); err != nil {
			return setupError(err, "cannot create %s", dir)
		}
		st, err = os.Lstat(dir)
	}
	if err != nil {
		return setupError(err, "cannot inspect %s", dir)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return setupError(nil, "%s is a symbolic link", dir)
	}
	if !st.IsDir() {
		return setupError(nil, "%s is not a directory", dir)
	}
	if uid, ok := ownerOf(st); ok && uid != currentUID() {
		return setupError(nil, "%s belongs to another user", dir)
	}
	if st.Mode().Perm()&0o077 == 0 {
		return nil
	}
	if !tighten {
		return setupError(nil, "%s is accessible to other users (mode %04o)", dir, st.Mode().Perm())
	}
	// Repair through a descriptor, so the directory checked is the directory changed.
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return setupError(err, "cannot open %s", dir)
	}
	defer f.Close()
	fst, err := f.Stat()
	if err != nil || !os.SameFile(fst, st) {
		return setupError(err, "%s changed while it was checked", dir)
	}
	if err := f.Chmod(0o700); err != nil {
		return setupError(err, "cannot restrict %s", dir)
	}
	return nil
}

// mkdirAllPrivate is MkdirAll with 0700 where every folder IT creates is chmod'ed to 0700 right away (a restrictive umask
// would otherwise leave a folder we could not write into). Folders that exist are not touched.
func mkdirAllPrivate(dir string) error {
	if _, err := os.Lstat(dir); err == nil {
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := mkdirAllPrivate(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o700); errors.Is(err, fs.ErrExist) {
		return nil // somebody else created it meanwhile: not ours to chmod (chmod would also follow a symlink)
	} else if err != nil {
		return err
	}
	return os.Chmod(dir, 0o700) // only a folder WE just created
}

// openLock opens (creating it with mode 0600) the lock file. A symlink (O_NOFOLLOW), a file that is not regular, one owned by
// someone else, or one that cannot be opened is a setup error; nothing is unlinked or changed.
func openLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, setupError(err, "cannot open the lock file %s", path)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, setupError(err, "cannot inspect the lock file %s", path)
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, setupError(nil, "the lock file %s is not a regular file", path)
	}
	if uid, ok := ownerOf(st); ok && uid != currentUID() {
		f.Close()
		return nil, setupError(nil, "the lock file %s belongs to another user", path)
	}
	return f, nil
}

// tryLock takes the exclusive lock without waiting: (true, nil) when we hold it now, (false, nil) when another open file
// description holds it (another process, or another Acquire in this one: flock, unlike fcntl locks, conflicts within a process).
func tryLock(f *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		}
		return false, err
	}
}

func isSocketOwnedByUs(path string) (isSocket, ours bool, err error) {
	st, err := os.Lstat(path)
	if err != nil {
		return false, false, err
	}
	if st.Mode()&os.ModeSocket == 0 {
		return false, false, nil
	}
	uid, ok := ownerOf(st)
	return true, !ok || uid == currentUID(), nil
}

// forwardWire sends the encoded message and requires "OK\n" within min(ioTimeout, timeout).
func forwardWire(path string, wire []byte, timeout time.Duration) error {
	if timeout > ioTimeout {
		timeout = ioTimeout
	}
	if timeout <= 0 {
		return errors.New("no time left")
	}
	c, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write(wire); err != nil {
		return err
	}
	var reply [3]byte
	if _, err := io.ReadFull(c, reply[:]); err != nil {
		return err
	}
	if string(reply[:]) != "OK\n" {
		return errUnexpectedReply
	}
	return nil
}

// forward is forwardWire for tests and the old call sites.
func forward(path string, msg Forwarded) error {
	wire, _ := Encode(msg) // links that do not fit are dropped (ErrLinksDropped); the message itself is valid
	return forwardWire(path, wire, ioTimeout)
}

// Acquire decides the role (see the election above). It blocks for at most AcquireTimeout (4 s), normally for a few
// milliseconds: the lock decision is immediate, a forward is one local round trip, and only a primary that is still binding or
// busy costs retries. A primary that accepts but never answers costs up to ioTimeout per attempt inside the same bound.
// Every round (forwardUntil) tries the lock first, then forwards: so a primary that disappears while we wait is replaced.
func (m *unixManager) Acquire(msg Forwarded) (Result, error) {
	sock, lockPath, dir := m.ep.paths()
	if err := prepareDir(dir, m.ep.TightenDir); err != nil {
		return Result{}, err
	}
	wire, encErr := Encode(msg)
	lock, err := openLock(lockPath)
	if err != nil {
		return Result{}, err
	}
	deadline := time.Now().Add(AcquireTimeout)
	var out Result
	var outErr error
	decided := false
	ferr := forwardUntil(deadline, time.Now, time.Sleep, func(left time.Duration) error {
		got, err := tryLock(lock)
		switch {
		case err != nil:
			lock.Close()
			out, outErr, decided = Result{}, setupError(err, "cannot lock %s", lockPath), true
			return nil
		case got: // primary() closes the lock again unless it returns the primary
			out, outErr = m.primary(lock, sock, wire, deadline)
			decided = true
			return nil
		}
		return forwardWire(sock, wire, left) // somebody else is (or is becoming) the primary
	})
	if decided {
		out.Dropped = droppedOf(encErr)
		return out, outErr
	}
	lock.Close()
	if ferr != nil {
		return Result{}, unresponsive(ferr, "%s: no acknowledgement (waited at most %v)", sock, AcquireTimeout)
	}
	return Result{Role: RoleForwarded, Dropped: droppedOf(encErr)}, nil
}

// primary runs with the lock held: only now may the socket be inspected, unlinked and bound. It returns the lock to the
// kernel (closes it) unless it returns the primary.
func (m *unixManager) primary(lock *os.File, sock string, wire []byte, deadline time.Time) (Result, error) {
	fail := func(err error) (Result, error) { lock.Close(); return Result{}, err }
	isSock, ours, serr := isSocketOwnedByUs(sock)
	switch {
	case serr != nil && !errors.Is(serr, fs.ErrNotExist):
		return fail(setupError(serr, "cannot inspect %s", sock))
	case serr == nil && !isSock:
		return fail(setupError(nil, "%s exists and is not a socket", sock)) // never deleted
	case serr == nil && !ours:
		return fail(setupError(nil, "%s belongs to another user", sock))
	case serr == nil:
		// A socket is left over. We hold the lock, so it is not a lock-aware primary's. Either a dead primary's file, or a
		// live listener that does not know the lock (the Rust app): forward to it first; only a refused or vanished
		// connection proves it stale.
		ferr := forwardWire(sock, wire, time.Until(deadline))
		if ferr == nil {
			lock.Close()
			return Result{Role: RoleForwarded}, nil
		}
		if !errors.Is(ferr, syscall.ECONNREFUSED) && !errors.Is(ferr, fs.ErrNotExist) {
			return fail(unresponsive(ferr, "%s", sock))
		}
		if err := os.Remove(sock); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fail(setupError(err, "cannot remove the stale socket %s", sock))
		}
	}
	srv, err := listen(sock, lock)
	if err != nil {
		return fail(setupError(err, "cannot listen on %s", sock))
	}
	return Result{Role: RolePrimary, Server: srv}, nil
}

type unixServer struct {
	path string
	ln   *net.UnixListener
	st   os.FileInfo // our socket file, taken right after bind
	lock *os.File    // the election lock, held until Close

	d *deliverer

	mu      sync.Mutex
	started bool
	closed  bool
	conns   map[net.Conn]struct{}
	wg      sync.WaitGroup
}

func listen(path string, lock *os.File) (*unixServer, error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	ul := ln.(*net.UnixListener)
	// Go would unlink the path on Close even when the file is no longer ours: we check SameFile ourselves.
	ul.SetUnlinkOnClose(false)
	if err := os.Chmod(path, 0o600); err != nil {
		ul.Close()
		_ = os.Remove(path)
		return nil, err
	}
	st, _ := os.Lstat(path)
	return &unixServer{path: path, ln: ul, st: st, lock: lock, d: newDeliverer(), conns: map[net.Conn]struct{}{}}, nil
}

// Serve starts receiving. The listener never calls the sink: acknowledged messages go through a bounded queue to ONE delivery
// goroutine, so a slow sink cannot block the listener or Close.
func (s *unixServer) Serve(sink func(Forwarded)) {
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.d.start(sink)
	s.wg.Add(1)
	s.mu.Unlock()
	sem := make(chan struct{}, maxConns)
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
				c.Close() // too many at once: dropped; the client retries within its own bound
				continue
			}
			if !s.track(c) {
				c.Close()
				<-sem
				return
			}
			go func() {
				defer s.wg.Done()
				defer func() { <-sem }()
				defer s.untrack(c)
				s.handle(c)
			}()
		}
	}()
}

func (s *unixServer) track(c net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.conns[c] = struct{}{}
	s.wg.Add(1)
	return true
}

func (s *unixServer) untrack(c net.Conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
	c.Close()
}

func (s *unixServer) handle(c net.Conn) {
	// The deadline is set before the first byte is read: an idle client holds its slot for ioTimeout at most.
	_ = c.SetReadDeadline(time.Now().Add(ioTimeout))
	raw, ok := readMessage(c)
	if !ok {
		return
	}
	msg, err := Decode(raw)
	if err != nil {
		return // no reply, no delivery (PLAT-016)
	}
	// OK only AFTER the message is queued; nothing is acknowledged while closing or when the queue is full.
	if !s.d.enqueue(msg) {
		return
	}
	_ = c.SetWriteDeadline(time.Now().Add(ioTimeout))
	_, _ = c.Write([]byte("OK\n"))
}

// Close stops listening, refuses further messages (no OK), cuts the open connections, waits up to CloseTimeout for the
// already acknowledged messages to reach the sink, removes the socket file if it is still ours and finally releases the
// election lock (the lock FILE stays). It may be called from any goroutine, including one the sink is waiting for; it never
// blocks longer than CloseTimeout plus the cost of a few system calls. Idempotent. ErrCloseTimeout: the sink was still busy.
func (s *unixServer) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()

	s.d.refuse()
	_ = s.ln.Close()
	for _, c := range conns {
		c.Close()
	}
	s.wg.Wait()
	drained := s.d.wait(CloseTimeout)
	// Remove the file only if it is still OURS.
	if cur, e := os.Lstat(s.path); e == nil && s.st != nil && os.SameFile(cur, s.st) {
		_ = os.Remove(s.path)
	}
	s.lock.Close() // the election lock goes last; the lock file is never unlinked
	if !drained {
		return ErrCloseTimeout
	}
	return nil
}

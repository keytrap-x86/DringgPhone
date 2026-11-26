//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package instance

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Unix socket paths are limited to 103 bytes and the test temp folder of this module is already 76 bytes long, so every
// test works in its own temp folder as the current directory and uses a RELATIVE socket name (the child process of the
// two-process tests inherits the folder). Tests that change the directory cannot run in parallel.
func inTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	os.Chmod(dir, 0o700) // the framework's folder may be 0755; the endpoint folder must be private
	t.Chdir(dir)
	return "i.sock"
}

func ep(path string) Endpoint { return Endpoint{Address: path} }

type collector struct {
	mu  sync.Mutex
	got []Forwarded
	ch  chan Forwarded
}

func newCollector() *collector { return &collector{ch: make(chan Forwarded, 64)} }
func (c *collector) sink(f Forwarded) {
	c.mu.Lock()
	c.got = append(c.got, f)
	c.mu.Unlock()
	c.ch <- f
}

func acquirePrimary(t *testing.T, path string) (Server, *collector) {
	t.Helper()
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil || r.Role != RolePrimary {
		t.Fatalf("primary: %+v %v", r, err)
	}
	c := newCollector()
	r.Server.Serve(c.sink)
	t.Cleanup(func() { r.Server.Close() })
	return r.Server, c
}

func recv(t *testing.T, c *collector) Forwarded {
	t.Helper()
	select {
	case f := <-c.ch:
		return f
	case <-time.After(5 * time.Second):
		t.Fatal("nothing delivered")
	}
	return Forwarded{}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// Rust: instance/unix.rs::primary_then_forward_then_cleanup
// Parity rows: PLAT-008, PLAT-010, PLAT-018.
func TestPrimaryThenForwardThenCleanup(t *testing.T) {
	path := inTemp(t)
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil || r.Role != RolePrimary {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v %v", st.Mode(), err)
	}
	if st, err := os.Stat(path + ".lock"); err != nil || st.Mode().Perm() != 0o600 || !st.Mode().IsRegular() {
		t.Fatalf("lock file %v %v", st, err)
	}
	c := newCollector()
	r.Server.Serve(c.sink)
	msg := Forwarded{Links: []string{"tel:600"}}
	r2, err := NewManager(ep(path)).Acquire(msg)
	if err != nil || r2.Role != RoleForwarded || r2.Server != nil {
		t.Fatalf("%+v %v", r2, err)
	}
	if got := recv(t, c); len(got.Links) != 1 || got.Links[0] != "tel:600" {
		t.Errorf("%v", got)
	}
	r.Server.Close()
	if exists(path) {
		t.Error("socket removed on close")
	}
	if !exists(path + ".lock") {
		t.Error("the lock file must never be unlinked")
	}
	if err := r.Server.Close(); err != nil {
		t.Error("second Close")
	}
	// the lock is free again: the next launch is the primary
	acquirePrimary(t, path)
}

// Rust: instance/unix.rs::drop_does_not_hang_when_the_socket_file_was_removed
// Parity rows: PLAT-018.
func TestCloseDoesNotHangWhenTheSocketFileWasRemoved(t *testing.T) {
	path := inTemp(t)
	srv, _ := acquirePrimary(t, path)
	os.Remove(path)
	done := make(chan struct{})
	go func() { srv.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs")
	}
}

// Rust: instance/unix.rs::stale_socket_is_taken_over
// Parity rows: PLAT-011.
func TestStaleSocketIsTakenOver(t *testing.T) {
	path := inTemp(t)
	// a socket file whose listener is gone (as after a crash): bind, then close without unlinking
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSocket == 0 {
		t.Fatal("no stale socket")
	}
	_, c := acquirePrimary(t, path)
	if err := forward(path, Forwarded{Links: []string{"tel:5"}}); err != nil {
		t.Fatal(err)
	}
	recv(t, c)
}

// new (F1): a primary that is KILLED leaves its socket file and its lock FILE behind, but the kernel released the lock: the
// next launch becomes the primary at once (not after a timeout), takes over the socket, and the one after forwards to it.
// Parity rows: PLAT-011.
func TestStaleSocketAndLockFileLeftByAKilledProcess(t *testing.T) {
	path := inTemp(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestChildHoldPrimary$", "-test.count=1")
	cmd.Env = append(os.Environ(), "DRINGG_TEST_HOLD_SOCK="+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(out)
	ready := false
	for sc.Scan() {
		if sc.Text() == "HOLDING" {
			ready = true
			break
		}
	}
	if !ready {
		t.Fatal("the helper did not become primary")
	}
	// while it lives, a launch forwards to it... (it acknowledges but its sink drops the message)
	if r, err := NewManager(ep(path)).Acquire(Forwarded{}); err != nil || r.Role != RoleForwarded {
		t.Fatalf("while alive: %+v %v", r, err)
	}
	cmd.Process.Kill() // our own child
	cmd.Wait()
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSocket == 0 {
		t.Fatal("expected a stale socket file")
	}
	if !exists(path + ".lock") {
		t.Fatal("expected a stale lock file")
	}
	start := time.Now()
	_, c := acquirePrimary(t, path)
	if d := time.Since(start); d > time.Second {
		t.Errorf("took over after %v", d)
	}
	if err := forward(path, Forwarded{Links: []string{"tel:6"}}); err != nil {
		t.Fatal(err)
	}
	recv(t, c)
}

// Does nothing unless the parent test started this process: becomes primary and waits to be killed.
func TestChildHoldPrimary(t *testing.T) {
	path := os.Getenv("DRINGG_TEST_HOLD_SOCK")
	if path == "" {
		return
	}
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil || r.Role != RolePrimary {
		t.Fatalf("%v", err)
	}
	r.Server.Serve(func(Forwarded) {})
	os.Stdout.WriteString("HOLDING\n")
	time.Sleep(time.Minute)
}

// Rust: instance/unix.rs::regular_file_is_never_deleted
// Parity rows: PLAT-012.
func TestRegularFileIsNeverDeleted(t *testing.T) {
	path := inTemp(t)
	os.WriteFile(path, []byte("not a socket"), 0o644)
	_, err := NewManager(ep(path)).Acquire(Forwarded{})
	if !errors.Is(err, ErrSetupFailed) {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "not a socket" {
		t.Error("file changed")
	}
	// the failed launch released the lock again
	if ok, _ := tryLockFile(t, path+".lock"); !ok {
		t.Error("the lock stayed held")
	}
	// a symlink at the path (even to a socket) is not a socket either
	p2 := "link.sock"
	os.Symlink(path, p2)
	if _, err := NewManager(ep(p2)).Acquire(Forwarded{}); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("symlink: %v", err)
	}
	if _, err := os.Lstat(p2); err != nil {
		t.Error("symlink removed")
	}
}

func tryLockFile(t *testing.T, path string) (bool, *os.File) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := tryLock(f)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		f.Close()
		return false, nil
	}
	t.Cleanup(func() { f.Close() })
	return true, f
}

// Rust: instance/unix.rs::garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working
// Parity rows: PLAT-016.
func TestGarbageAndOversizedClientsAreIgnoredAndTheServerKeepsWorking(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	g, _ := net.Dial("unix", path)
	g.Write([]byte("GET / HTTP/1.1\r\n\r\nEND\n"))
	buf := make([]byte, 8)
	g.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, _ := g.Read(buf); n != 0 {
		t.Errorf("garbage got a reply %q", buf[:n])
	}
	g.Close()
	big, _ := net.Dial("unix", path)
	big.Write(make([]byte, MaxMessage*2))
	big.Close()
	net.Dial("unix", path) // connects and hangs up
	select {
	case f := <-c.ch:
		t.Fatalf("delivered %v", f)
	case <-time.After(300 * time.Millisecond):
	}
	msg := Forwarded{Links: []string{"sip:a@b"}}
	if err := forward(path, msg); err != nil {
		t.Fatal(err)
	}
	if got := recv(t, c); got.Links[0] != "sip:a@b" {
		t.Error(got)
	}
}

// Rust: tests/instance_processes.rs::second_process_forwards_its_links_and_a_later_one_takes_over (+ child_second_launch)
// Parity rows: PLAT-010.
func TestSecondProcessForwardsItsLinksAndALaterOneTakesOver(t *testing.T) {
	path := inTemp(t)
	srv, c := acquirePrimary(t, path)
	runChild := func(expect string) bool {
		cmd := exec.Command(os.Args[0], "-test.run=^TestChildSecondLaunch$", "-test.count=1")
		cmd.Env = append(os.Environ(), "DRINGG_TEST_INSTANCE_SOCK="+path, "DRINGG_TEST_INSTANCE_EXPECT="+expect)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("child: %s", out)
		}
		return err == nil
	}
	if !runChild("forwarded") {
		t.Fatal("the second process forwarded and exited 0")
	}
	got := recv(t, c)
	if len(got.Links) != 2 || got.Links[0] != "tel:+1 555 0100" || got.Links[1] != "sip:alice@example.com" {
		t.Errorf("%v", got)
	}
	srv.Close() // F5/relaunch rule: the old primary closes BEFORE the replacement starts
	if !runChild("primary") {
		t.Fatal("the next launch must become primary")
	}
}

// Rust: tests/instance_processes.rs::child_second_launch (does nothing unless the parent test started this process)
func TestChildSecondLaunch(t *testing.T) {
	sock, expect := os.Getenv("DRINGG_TEST_INSTANCE_SOCK"), os.Getenv("DRINGG_TEST_INSTANCE_EXPECT")
	if sock == "" || expect == "" {
		return
	}
	msg := Forwarded{Links: []string{"tel:+1 555 0100", "sip:alice@example.com"}}
	r, err := NewManager(ep(sock)).Acquire(msg)
	switch {
	case err != nil:
		t.Fatalf("unavailable: %v", err)
	case r.Role == RoleForwarded && expect == "forwarded":
	case r.Role == RolePrimary && expect == "primary":
		r.Server.Close()
	default:
		t.Fatalf("unexpected role %v, expected %s", r.Role, expect)
	}
}

// new (no Rust test): concurrent senders are all delivered, in whole messages, never more than MaxLinks each.
func TestConcurrentSenders(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var lastErr error
			for try := 0; try < 5; try++ { // the primary serves at most maxConns clients at once and drops the rest
				if lastErr = forward(path, Forwarded{Links: []string{"tel:" + strings.Repeat("1", i+1)}}); lastErr == nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			errs <- lastErr
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("sender: %v", err)
	}
	seen := map[int]bool{}
	for i := 0; i < n; i++ {
		f := recv(t, c)
		if len(f.Links) != 1 {
			t.Fatalf("torn message %v", f)
		}
		seen[len(f.Links[0])] = true
	}
	if len(seen) != n {
		t.Errorf("%d distinct messages", len(seen))
	}
}

// new (no Rust test): a slow client cannot block the others (Rust served one at a time with a 2 s timeout).
func TestSlowClientDoesNotBlockOthers(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	slow, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	slow.Write([]byte("DRINGG-INSTANCE/1\nACTIVATE\n")) // never finishes
	start := time.Now()
	if err := forward(path, Forwarded{Links: []string{"tel:1"}}); err != nil {
		t.Fatal(err)
	}
	recv(t, c)
	if time.Since(start) > time.Second {
		t.Errorf("blocked for %v", time.Since(start))
	}
}

// new (F5): the per-connection read deadline applies BEFORE the first byte: a client that connects and says nothing is
// disconnected after about ioTimeout, and 8 of them (all the slots) do not make a legitimate launch fail: the launch retries
// and gets through within AcquireTimeout.
func TestIdleClientsDoNotStarveALegitimateLaunch(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	idle := make([]net.Conn, maxConns)
	for i := range idle {
		var err error
		if idle[i], err = net.Dial("unix", path); err != nil {
			t.Fatal(err)
		}
		defer idle[i].Close()
	}
	start := time.Now()
	r, err := NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:77"}})
	took := time.Since(start)
	if err != nil || r.Role != RoleForwarded {
		t.Fatalf("legitimate launch after %v: %+v %v", took, r, err)
	}
	if got := recv(t, c); got.Links[0] != "tel:77" {
		t.Error(got)
	}
	if took > AcquireTimeout {
		t.Errorf("took %v, beyond the bound", took)
	}
	// the idle clients were cut by the read deadline (the server closed them): reading ends in EOF, not in our timeout
	for i, cn := range idle {
		cn.SetReadDeadline(time.Now().Add(ioTimeout + time.Second))
		if _, err := cn.Read(make([]byte, 1)); err != io.EOF {
			t.Errorf("idle client %d: %v (want EOF from the server's deadline)", i, err)
		}
	}
	t.Logf("launch with all %d slots held by idle clients took %v", maxConns, took)
}

// new (F1): the unresponsive error comes only after the bound. The "primary" holds the lock but never binds.
func TestLockHolderThatNeverListensIsUnresponsiveAfterTheBound(t *testing.T) {
	path := inTemp(t)
	if ok, _ := tryLockFile(t, path+".lock"); !ok {
		t.Fatal("setup")
	}
	start := time.Now()
	_, err := NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:1"}})
	d := time.Since(start)
	if !errors.Is(err, ErrPrimaryUnresponsive) || errors.Is(err, ErrSetupFailed) {
		t.Fatalf("%v", err)
	}
	if d < AcquireTimeout-100*time.Millisecond || d > AcquireTimeout+500*time.Millisecond {
		t.Errorf("took %v, the bound is %v", d, AcquireTimeout)
	}
	t.Logf("unresponsive after %v", d)
}

// new (no Rust test): a lock-unaware listener that accepts and stays silent / answers something else is
// ErrPrimaryUnresponsive, not Unavailable and not "forwarded" (the Rust app of the same identity during the migration).
func TestPrimaryThatDoesNotAnswer(t *testing.T) {
	path := inTemp(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // accepts and stays silent
		}
	}()
	start := time.Now()
	_, err = NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:1"}})
	if !errors.Is(err, ErrPrimaryUnresponsive) || errors.Is(err, ErrSetupFailed) {
		t.Fatalf("%v", err)
	}
	if d := time.Since(start); d > AcquireTimeout+500*time.Millisecond {
		t.Errorf("took %v", d)
	}
	if !exists(path) {
		t.Error("a live listener's socket was unlinked")
	}
	// a primary that answers something else
	path2 := "wrong.sock"
	ln2, _ := net.Listen("unix", path2)
	defer ln2.Close()
	go func() {
		c, err := ln2.Accept()
		if err == nil {
			c.Write([]byte("NO\n"))
			c.Close()
		}
	}()
	start = time.Now()
	if _, err := NewManager(ep(path2)).Acquire(Forwarded{}); !errors.Is(err, ErrPrimaryUnresponsive) {
		t.Errorf("wrong reply: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Error("a wrong reply is final: no retries")
	}
}

// new (F1 compatibility): a lock-unaware live primary (the Rust app) is forwarded to, never replaced.
func TestLockUnawarePrimaryIsForwardedTo(t *testing.T) {
	path := inTemp(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan Forwarded, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		raw, _ := readMessage(c)
		if m, err := Decode(raw); err == nil {
			got <- m
			c.Write([]byte("OK\n"))
		}
	}()
	r, err := NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:9"}})
	if err != nil || r.Role != RoleForwarded {
		t.Fatalf("%+v %v", r, err)
	}
	if m := <-got; m.Links[0] != "tel:9" {
		t.Error(m)
	}
}

// new (F1/F2): the bind -> listen window, deterministically. The lock holder has bound the socket but is not listening yet (a
// connect would be refused): the old code judged that stale, unlinked it and became a SECOND primary. Now the secondary
// waits, never unlinks and never becomes primary, and forwards as soon as the primary listens.
func TestBindListenWindowIsNotMistakenForAStaleSocket(t *testing.T) {
	path := inTemp(t)
	if err := prepareDir(".", false); err != nil {
		t.Fatal(err)
	}
	ok, _ := tryLockFile(t, path+".lock") // we are "the primary"; the lock is held for the whole test
	if !ok {
		t.Fatal("setup")
	}
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	syscall.CloseOnExec(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: path}); err != nil { // bound, NOT listening
		t.Fatal(err)
	}
	bound, _ := os.Lstat(path)

	type res struct {
		r   Result
		err error
	}
	done := make(chan res, 1)
	go func() {
		r, err := NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:4"}})
		done <- res{r, err}
	}()
	select {
	case r := <-done:
		t.Fatalf("returned during the window: %+v %v (a second primary / failure)", r.r, r.err)
	case <-time.After(400 * time.Millisecond): // several retry rounds happen in here
	}
	if cur, err := os.Lstat(path); err != nil || !os.SameFile(cur, bound) {
		t.Fatal("the socket in the window was unlinked or replaced")
	}
	// the primary finishes: listen, and serve one message
	if err := syscall.Listen(fd, 8); err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(fd), "listener")
	ln, err := net.FileListener(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan Forwarded, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			raw, _ := readMessage(c)
			if m, err := Decode(raw); err == nil {
				got <- m
				c.Write([]byte("OK\n"))
			}
			c.Close()
		}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.r.Role != RoleForwarded {
			t.Fatalf("%+v %v", r.r, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the secondary did not forward after the primary started listening")
	}
	if m := <-got; m.Links[0] != "tel:4" {
		t.Error(m)
	}
}

// new (F1): the socket does not exist yet (the holder is between taking the lock and bind): ENOENT is transient too; and when
// the holder dies in the window the waiting launch becomes the primary (it retries the lock) and removes the dead socket.
func TestSecondaryWaitsForTheBindAndTakesOverWhenTheHolderDies(t *testing.T) {
	path := inTemp(t)
	if err := prepareDir(".", false); err != nil {
		t.Fatal(err)
	}
	_, lockf := tryLockFile(t, path+".lock")
	done := make(chan Result, 1)
	go func() {
		r, err := NewManager(ep(path)).Acquire(Forwarded{})
		if err != nil {
			t.Error(err)
		}
		done <- r
	}()
	time.Sleep(150 * time.Millisecond) // no socket at all: ENOENT rounds
	fd, _ := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	syscall.CloseOnExec(fd)
	syscall.Bind(fd, &syscall.SockaddrUnix{Name: path})
	time.Sleep(150 * time.Millisecond) // bound, not listening: ECONNREFUSED rounds
	select {
	case r := <-done:
		t.Fatalf("returned too early: %+v", r)
	default:
	}
	syscall.Close(fd) // the holder dies: socket FILE stays (stale), the lock is released
	lockf.Close()
	select {
	case r := <-done:
		if r.Role != RolePrimary {
			t.Fatalf("%+v", r)
		}
		r.Server.Close()
	case <-time.After(3 * time.Second):
		t.Fatal("the waiting launch did not take over")
	}
}

// new (F1): lock file problems are typed setup errors and nothing is unlinked or changed.
func TestLockFileProblemsAreSetupErrorsAndNothingIsUnlinked(t *testing.T) {
	cases := []struct {
		name string
		prep func(t *testing.T, lock string) (check func(t *testing.T))
	}{
		{"symlink to a file", func(t *testing.T, lock string) func(*testing.T) {
			os.WriteFile("target", []byte("data"), 0o600)
			os.Symlink("target", lock)
			return func(t *testing.T) {
				if b, _ := os.ReadFile("target"); string(b) != "data" {
					t.Error("target changed")
				}
				if st, err := os.Lstat(lock); err != nil || st.Mode()&os.ModeSymlink == 0 {
					t.Error("symlink removed")
				}
			}
		}},
		{"dangling symlink", func(t *testing.T, lock string) func(*testing.T) {
			os.Symlink("nowhere", lock)
			return func(t *testing.T) {
				if st, err := os.Lstat(lock); err != nil || st.Mode()&os.ModeSymlink == 0 {
					t.Error("symlink removed")
				}
				if exists("nowhere") {
					t.Error("the dangling target was created")
				}
			}
		}},
		{"directory", func(t *testing.T, lock string) func(*testing.T) {
			os.Mkdir(lock, 0o700)
			return func(t *testing.T) {
				if st, err := os.Lstat(lock); err != nil || !st.IsDir() {
					t.Error("directory removed")
				}
			}
		}},
		{"unreadable", func(t *testing.T, lock string) func(*testing.T) {
			if os.Geteuid() == 0 {
				t.Skip("root reads everything")
			}
			os.WriteFile(lock, nil, 0o000)
			return func(t *testing.T) {
				if st, err := os.Lstat(lock); err != nil || st.Mode().Perm() != 0 {
					t.Error("lock file changed")
				}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := inTemp(t)
			// a stale socket next to it must survive too
			ln, _ := net.Listen("unix", path)
			ln.(*net.UnixListener).SetUnlinkOnClose(false)
			ln.Close()
			stale, _ := os.Lstat(path)
			check := c.prep(t, path+".lock")
			_, err := NewManager(ep(path)).Acquire(Forwarded{})
			if !errors.Is(err, ErrSetupFailed) || errors.Is(err, ErrPrimaryUnresponsive) {
				t.Fatalf("%v", err)
			}
			if cur, err := os.Lstat(path); err != nil || !os.SameFile(cur, stale) {
				t.Error("the socket was unlinked")
			}
			check(t)
		})
	}
	t.Run("foreign owner", func(t *testing.T) {
		path := inTemp(t)
		ln, _ := net.Listen("unix", path)
		ln.(*net.UnixListener).SetUnlinkOnClose(false)
		ln.Close()
		stale, _ := os.Lstat(path)
		os.WriteFile(path+".lock", nil, 0o600)
		real := currentUID
		currentUID = func() int { return real() + 4242 } // the files now look foreign-owned
		defer func() { currentUID = real }()
		_, err := NewManager(ep(path)).Acquire(Forwarded{})
		if !errors.Is(err, ErrSetupFailed) {
			t.Fatalf("%v", err)
		}
		if cur, err := os.Lstat(path); err != nil || !os.SameFile(cur, stale) || !exists(path+".lock") {
			t.Error("something was unlinked")
		}
	})
}

// new (F4): the directory holding socket and lock is verified: symlink, foreign owner and group/world access are refused; a
// loose identity folder is tightened (it is ours), a loose runtime dir is refused (never chmod'ed); a missing one is created 0700.
func TestEndpointDirectoryIsVerified(t *testing.T) {
	_ = inTemp(t)
	mode := func(p string) os.FileMode { st, _ := os.Stat(p); return st.Mode().Perm() }

	// created 0700 whatever the umask (a umask that masks owner bits would leave 0500)
	old := syscall.Umask(0o277)
	err := prepareDir("created/sub", true)
	syscall.Umask(old)
	if err != nil || mode("created/sub") != 0o700 {
		t.Errorf("created: %v %v", err, mode("created/sub"))
	}

	// loose + tighten: repaired to 0700
	os.Mkdir("ours", 0o755)
	os.Chmod("ours", 0o755)
	if err := prepareDir("ours", true); err != nil || mode("ours") != 0o700 {
		t.Errorf("ours: %v %v", err, mode("ours"))
	}
	// loose + verify only: refused, mode untouched
	os.Mkdir("theirs", 0o755)
	os.Chmod("theirs", 0o750)
	if err := prepareDir("theirs", false); !errors.Is(err, ErrSetupFailed) || mode("theirs") != 0o750 {
		t.Errorf("theirs: %v %v", err, mode("theirs"))
	}
	for _, m := range []os.FileMode{0o770, 0o701, 0o777} {
		os.Chmod("theirs", m)
		if err := prepareDir("theirs", false); !errors.Is(err, ErrSetupFailed) {
			t.Errorf("%v accepted", m)
		}
	}
	os.Chmod("theirs", 0o700)
	if err := prepareDir("theirs", false); err != nil {
		t.Errorf("0700 refused: %v", err)
	}
	// symlinks are refused, to a good directory too; a file is refused
	os.Symlink("theirs", "link")
	if err := prepareDir("link", true); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("symlink: %v", err)
	}
	os.WriteFile("afile", nil, 0o600)
	if err := prepareDir("afile", true); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("file: %v", err)
	}
	// foreign owner
	real := currentUID
	currentUID = func() int { return real() + 4242 }
	err = prepareDir("theirs", true)
	currentUID = real
	if !errors.Is(err, ErrSetupFailed) || !strings.Contains(err.Error(), "another user") {
		t.Errorf("foreign: %v", err)
	}
	// through Acquire: a loose non-tightened dir means nothing is created in it
	os.Mkdir("loose", 0o755)
	os.Chmod("loose", 0o755)
	e := Endpoint{Address: "loose/i.sock", LockPath: "loose/i.lock", Dir: "loose"}
	if _, err := NewManager(e).Acquire(Forwarded{}); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("acquire: %v", err)
	}
	if ents, _ := os.ReadDir("loose"); len(ents) != 0 {
		t.Errorf("files created in a refused folder: %v", ents)
	}
	e.TightenDir = true
	r, err := NewManager(e).Acquire(Forwarded{})
	if err != nil || r.Role != RolePrimary || mode("loose") != 0o700 {
		t.Errorf("tightened: %v %v", err, mode("loose"))
	}
	if r.Server != nil {
		r.Server.Close()
	}
}

// new (F4): the socket is owner-only (inside the private folder), and Close never removes a file that is no longer ours.
func TestPermissionsAndClosedPrimaryDoesNotRemoveAReplacement(t *testing.T) {
	_ = inTemp(t)
	path := "sub/dir/i.sock"
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat("sub/dir"); st.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v", st.Mode().Perm())
	}
	r.Server.Serve(func(Forwarded) {})
	// somebody replaced the file by another socket (the file is not ours any more)
	os.Remove(path)
	other, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	other.(*net.UnixListener).SetUnlinkOnClose(false)
	defer other.Close()
	r.Server.Close()
	if !exists(path) {
		t.Fatal("the old primary removed a file that is not its own")
	}
}

// new (no Rust test): a socket owned by another user is never forwarded to or removed (checked with the owner test helper).
func TestOwnerCheck(t *testing.T) {
	path := inTemp(t)
	srv, _ := acquirePrimary(t, path)
	_ = srv
	isSock, ours, err := isSocketOwnedByUs(path)
	if err != nil || !isSock || !ours {
		t.Errorf("%v %v %v", isSock, ours, err)
	}
	if _, _, err := isSocketOwnedByUs("missing.sock"); !errors.Is(err, syscall.ENOENT) {
		t.Error(err)
	}
	// a foreign-owned socket makes Acquire fail without touching it (the lock is ours, the file is not)
	srv.Close()
	ln, _ := net.Listen("unix", path)
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	real := currentUID
	currentUID = func() int { return real() + 1 }
	_, err = NewManager(ep(path)).Acquire(Forwarded{})
	currentUID = real
	if !errors.Is(err, ErrSetupFailed) || !exists(path) {
		t.Errorf("%v", err)
	}
	filepath.Join("x") // keep the import used on every platform
}

// new (no Rust test): a path that cannot be bound (missing and uncreatable folder) is a setup failure, not a panic.
func TestUnbindablePath(t *testing.T) {
	_ = inTemp(t)
	os.WriteFile("file", nil, 0o644)
	if _, err := NewManager(ep("file/sub/i.sock")).Acquire(Forwarded{}); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("%v", err)
	}
	long := strings.Repeat("a", 200) + ".sock"
	if _, err := NewManager(ep(long)).Acquire(Forwarded{}); !errors.Is(err, ErrSetupFailed) {
		t.Errorf("too long for sockaddr_un: %v", err)
	}
}

// new (F5): a blocked sink blocks neither the listener nor Close; Close is bounded and safe from the goroutine the sink waits on;
// nothing is acknowledged that will not be delivered (the queue is bounded: the surplus gets no OK), and everything that was
// acknowledged is delivered once the sink runs again.
func TestSlowSinkNeverBlocksTheListenerOrClose(t *testing.T) {
	path := inTemp(t)
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var delivered atomic.Int64
	entered := make(chan struct{}, 1)
	r.Server.Serve(func(Forwarded) {
		select {
		case entered <- struct{}{}:
		default:
		}
		<-release
		delivered.Add(1)
	})
	acked := 0
	start := time.Now()
	for i := 0; i < queueSize+8; i++ {
		if forward(path, Forwarded{Links: []string{"tel:1"}}) == nil {
			acked++
		}
		if i == 0 {
			<-entered
		}
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("the listener was blocked for %v by the sink", time.Since(start))
	}
	if acked != queueSize+1 {
		t.Errorf("acknowledged %d messages; a blocked sink holds 1 and the queue %d", acked, queueSize)
	}
	// Close: bounded, ErrCloseTimeout, from a goroutine the sink "waits for" (the sink resumes only after Close returned)
	closed := make(chan error, 1)
	t0 := time.Now()
	go func() { closed <- r.Server.Close() }()
	select {
	case err := <-closed:
		if !errors.Is(err, ErrCloseTimeout) {
			t.Errorf("close: %v", err)
		}
		if d := time.Since(t0); d > CloseTimeout+time.Second {
			t.Errorf("Close took %v", d)
		}
	case <-time.After(CloseTimeout + 3*time.Second):
		t.Fatal("Close blocked on the sink")
	}
	// no launch is acknowledged any more, and the lock is free (a new primary can start at once)
	if err := forward(path, Forwarded{}); err == nil {
		t.Error("acknowledged after Close")
	}
	close(release) // the sink resumes: what was acknowledged is delivered even after Close
	deadline := time.Now().Add(3 * time.Second)
	for delivered.Load() != int64(acked) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := delivered.Load(); got != int64(acked) {
		t.Errorf("acknowledged %d, delivered %d", acked, got)
	}
	acquirePrimary(t, path)
}

// new (F5): Close is idempotent and safe to call from many goroutines at once; a sink that calls Close itself does not deadlock.
func TestCloseFromAnyGoroutine(t *testing.T) {
	path := inTemp(t)
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil {
		t.Fatal(err)
	}
	inSink := make(chan error, 1)
	r.Server.Serve(func(Forwarded) { inSink <- r.Server.Close() })
	if err := forward(path, Forwarded{Links: []string{"tel:1"}}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-inSink:
		// the sink waited for its own Close: the bounded wait gives up (the queue holds nothing else, so it is quick)
		if err != nil && !errors.Is(err, ErrCloseTimeout) {
			t.Error(err)
		}
	case <-time.After(CloseTimeout + 3*time.Second):
		t.Fatal("Close from the sink deadlocked")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r.Server.Close() }()
	}
	wg.Wait()
	if exists(path) {
		t.Error("socket left")
	}
}

// new (F5): a message that is queued when Close starts is still delivered, and one that arrives after is not acknowledged.
func TestDelivererRefusesAfterClosing(t *testing.T) {
	d := newDeliverer()
	if d.enqueue(Forwarded{}) {
		t.Error("enqueue before start must fail: nothing would deliver it")
	}
	got := make(chan Forwarded, 4)
	d.start(func(f Forwarded) { got <- f })
	if d.start(nil) {
		t.Error("second start")
	}
	if !d.enqueue(Forwarded{Links: []string{"a"}}) {
		t.Fatal("enqueue")
	}
	d.refuse()
	if d.enqueue(Forwarded{Links: []string{"b"}}) {
		t.Error("accepted while closing")
	}
	if !d.wait(time.Second) {
		t.Error("not drained")
	}
	if f := <-got; f.Links[0] != "a" || len(got) != 0 {
		t.Errorf("%v", f)
	}
	d.refuse() // idempotent
	if newDeliverer().wait(10 * time.Millisecond) {
		t.Error("a deliverer that was never closed reported itself drained")
	}
}

// new (relaunch rule): a launch while the old primary is still open forwards to it (and the replacement would exit); only
// after Close does the replacement become the primary.
func TestRelaunchNeedsCloseBeforeSpawn(t *testing.T) {
	path := inTemp(t)
	r, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil {
		t.Fatal(err)
	}
	c := newCollector()
	r.Server.Serve(c.sink)
	if r2, err := NewManager(ep(path)).Acquire(Forwarded{}); err != nil || r2.Role != RoleForwarded {
		t.Fatalf("before Close: %+v %v", r2, err)
	}
	r.Server.Close()
	r3, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil || r3.Role != RolePrimary {
		t.Fatalf("after Close: %+v %v", r3, err)
	}
	r3.Server.Close()
}

// new (F3): the largest legal message crosses the real transport: the primary reads it whole, acknowledges and delivers it.
func TestMaxLegalMessageThroughTheTransport(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	var m Forwarded
	for i := 0; i < MaxLinks; i++ {
		m.Links = append(m.Links, strings.Repeat("\x01", 512))
	}
	r, err := NewManager(ep(path)).Acquire(m)
	if err != nil || r.Role != RoleForwarded {
		t.Fatalf("%+v %v", r, err)
	}
	if got := recv(t, c); len(got.Links) != MaxLinks || got.Links[7] != m.Links[7] {
		t.Errorf("%d links", len(got.Links))
	}
}

// new (F3): links that do not fit are reported by Acquire, not silently lost.
func TestAcquireReportsDroppedLinks(t *testing.T) {
	path := inTemp(t)
	_, c := acquirePrimary(t, path)
	var m Forwarded
	for i := 0; i < MaxLinks+1; i++ {
		m.Links = append(m.Links, "tel:1")
	}
	r, err := NewManager(ep(path)).Acquire(m)
	if err != nil || r.Role != RoleForwarded || r.Dropped != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if got := recv(t, c); len(got.Links) != MaxLinks {
		t.Errorf("%d links", len(got.Links))
	}
}

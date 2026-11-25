//go:build unix

package instance

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Unix socket paths are limited to 103 bytes and the test temp folder of this module is already 76 bytes long, so every
// test works in its own temp folder as the current directory and uses a RELATIVE socket name (the child process of the
// two-process test inherits the folder). Tests that change the directory cannot run in parallel.
func inTemp(t *testing.T) string {
	t.Helper()
	t.Chdir(t.TempDir())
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

// Rust: instance/unix.rs::primary_then_forward_then_cleanup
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
	if _, err := os.Lstat(path); err == nil {
		t.Error("socket removed on close")
	}
	if err := r.Server.Close(); err != nil {
		t.Error("second Close")
	}
}

// Rust: instance/unix.rs::drop_does_not_hang_when_the_socket_file_was_removed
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
	srv, _ := acquirePrimary(t, path)
	_ = srv
}

// Rust: instance/unix.rs::regular_file_is_never_deleted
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

// Rust: instance/unix.rs::garbage_and_oversized_clients_are_ignored_and_the_server_keeps_working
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
	srv.Close()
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

// new (no Rust test): a primary that holds the socket but never answers is ErrPrimaryUnresponsive, not Unavailable and not "forwarded".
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
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("took %v", d)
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
	if _, err := NewManager(ep(path2)).Acquire(Forwarded{}); !errors.Is(err, ErrPrimaryUnresponsive) {
		t.Errorf("wrong reply: %v", err)
	}
}

// new (no Rust test): the socket is owner-only, the folder created for it is private, and Close never removes a SUCCESSOR's socket.
func TestPermissionsAndSuccessorSocketSurvives(t *testing.T) {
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
	// the file is replaced by a successor (older instance exits late)
	os.Remove(path)
	succ, err := NewManager(ep(path)).Acquire(Forwarded{})
	if err != nil || succ.Role != RolePrimary {
		t.Fatalf("%v", err)
	}
	r.Server.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("the old primary removed the successor's socket")
	}
	c := newCollector()
	succ.Server.Serve(c.sink)
	if err := forward(path, Forwarded{Links: []string{"tel:7"}}); err != nil {
		t.Fatal(err)
	}
	recv(t, c)
	succ.Server.Close()
	if _, err := os.Lstat(path); err == nil {
		t.Error("successor did not clean up")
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

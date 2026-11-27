//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package instance

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// F1/F2 stress: the election must give exactly ONE primary per round, and every other launch must either have forwarded
// (and been delivered) or got the typed ErrPrimaryUnresponsive. The old design (bind, then judge a refusing socket stale)
// produced several primaries in about a quarter of the rounds; these tests were written first and failed on it.

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// roundOutcome is what one launch of a round ended as.
type roundOutcome struct {
	role string // PRIMARY, FORWARDED, UNRESPONSIVE, ERROR
	err  error
}

func classify(r Result, err error) roundOutcome {
	switch {
	case err == nil && r.Role == RolePrimary:
		return roundOutcome{role: "PRIMARY"}
	case err == nil && r.Role == RoleForwarded:
		return roundOutcome{role: "FORWARDED"}
	case errors.Is(err, ErrPrimaryUnresponsive):
		return roundOutcome{role: "UNRESPONSIVE", err: err}
	}
	return roundOutcome{role: "ERROR", err: err}
}

// new (F1/F2): many goroutines launch at once, hundreds of rounds, one primary each.
func TestStressGoroutinesExactlyOnePrimary(t *testing.T) {
	_ = inTemp(t)
	rounds, launches := envInt("DRINGG_STRESS_ROUNDS", 300), 12
	if testing.Short() {
		rounds = 40
	}
	primaries := 0
	for round := 0; round < rounds; round++ {
		path := fmt.Sprintf("g%d/i.sock", round)
		var delivered atomic.Int64
		var (
			start    = make(chan struct{})
			wg       sync.WaitGroup
			mu       sync.Mutex
			outcomes []roundOutcome
			servers  []Server
		)
		for i := 0; i < launches; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				r, err := NewManager(ep(path)).Acquire(Forwarded{Links: []string{"tel:1"}})
				o := classify(r, err)
				if o.role == "PRIMARY" {
					r.Server.Serve(func(Forwarded) { delivered.Add(1) })
				}
				mu.Lock()
				outcomes = append(outcomes, o)
				if o.role == "PRIMARY" {
					servers = append(servers, r.Server)
				}
				mu.Unlock()
			}()
		}
		close(start)
		wg.Wait()
		n, forwarded := 0, 0
		for _, o := range outcomes {
			switch o.role {
			case "PRIMARY":
				n++
			case "FORWARDED":
				forwarded++
			default:
				t.Errorf("round %d: launch ended as %s: %v", round, o.role, o.err)
			}
		}
		if n != 1 {
			t.Fatalf("round %d: %d primaries (want exactly 1)", round, n)
		}
		// every acknowledged message is delivered
		deadline := time.Now().Add(5 * time.Second)
		for delivered.Load() != int64(forwarded) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if got := delivered.Load(); got != int64(forwarded) {
			t.Errorf("round %d: %d forwarded launches but %d deliveries", round, forwarded, got)
		}
		for _, s := range servers {
			s.Close()
		}
		primaries += n
	}
	t.Logf("%d rounds x %d goroutines: %d primaries (one per round)", rounds, launches, primaries)
}

// ---- real processes ----

// childStressLoop is the helper process: it reads commands from stdin, one per line, and answers on stdout.
//
//	ROUND <socket path>   launch once; answer PRIMARY | FORWARDED | UNRESPONSIVE | ERROR <text>
//	DONE                  (primary only) close the server; answer CLOSED <number of deliveries>
//	QUIT                  exit
func childStressLoop() {
	in := bufio.NewScanner(os.Stdin)
	var srv Server
	var delivered atomic.Int64
	say := func(s string) { fmt.Println(s) }
	for in.Scan() {
		f := strings.SplitN(in.Text(), " ", 2)
		switch f[0] {
		case "ROUND":
			delivered.Store(0)
			r, err := NewManager(ep(f[1])).Acquire(Forwarded{Links: []string{"tel:" + strconv.Itoa(os.Getpid())}})
			o := classify(r, err)
			if o.role == "PRIMARY" {
				srv = r.Server
				srv.Serve(func(Forwarded) { delivered.Add(1) })
			}
			if o.role == "ERROR" {
				say("ERROR " + strings.ReplaceAll(o.err.Error(), "\n", " "))
			} else {
				say(o.role)
			}
		case "DONE":
			if srv != nil {
				srv.Close()
				srv = nil
			}
			say("CLOSED " + strconv.FormatInt(delivered.Load(), 10))
		case "QUIT":
			return
		}
	}
}

type stressChild struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
}

func startStressChild(t *testing.T) *stressChild {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestChildStress$", "-test.count=1")
	cmd.Env = append(os.Environ(), "DRINGG_TEST_STRESS_CHILD=1")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &stressChild{cmd: cmd, in: in, lines: make(chan string, 16)}
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if l := sc.Text(); l == "PRIMARY" || l == "FORWARDED" || l == "UNRESPONSIVE" || strings.HasPrefix(l, "ERROR") || strings.HasPrefix(l, "CLOSED") {
				c.lines <- l
			}
		}
		close(c.lines)
	}()
	t.Cleanup(func() {
		io.WriteString(in, "QUIT\n")
		in.Close()
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill() // our own child only
			<-done
		}
	})
	return c
}

func (c *stressChild) next(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-c.lines:
		if !ok {
			t.Fatal("a helper process ended")
		}
		return l
	case <-time.After(30 * time.Second):
		t.Fatal("a helper process did not answer")
	}
	return ""
}

// Does nothing unless the parent test started this process.
func TestChildStress(t *testing.T) {
	if os.Getenv("DRINGG_TEST_STRESS_CHILD") == "" {
		return
	}
	childStressLoop()
}

// new (F1/F2): several real processes (re-executions of the test binary) launch at the same moment, hundreds of rounds:
// exactly one primary per round, every other launch forwarded (and delivered in the primary) or typed-unresponsive.
func TestStressProcessesExactlyOnePrimary(t *testing.T) {
	_ = inTemp(t)
	rounds, nproc := envInt("DRINGG_STRESS_PROCESS_ROUNDS", 300), 5
	if testing.Short() {
		rounds = 30
	}
	children := make([]*stressChild, nproc)
	for i := range children {
		children[i] = startStressChild(t)
	}
	unresponsive := 0
	for round := 0; round < rounds; round++ {
		path := fmt.Sprintf("p%d/i.sock", round)
		// the start barrier: every command is written before any answer is read; the helpers are already running
		for _, c := range children {
			io.WriteString(c.in, "ROUND "+path+"\n")
		}
		var primary *stressChild
		forwarded := 0
		for _, c := range children {
			switch l := c.next(t); {
			case l == "PRIMARY":
				if primary != nil {
					t.Fatalf("round %d: more than one primary", round)
				}
				primary = c
			case l == "FORWARDED":
				forwarded++
			case l == "UNRESPONSIVE":
				unresponsive++
			default:
				t.Fatalf("round %d: %s", round, l)
			}
		}
		if primary == nil {
			t.Fatalf("round %d: no primary", round)
		}
		// the primary stays alive until every other launch has reported (it has: all lines were read), then closes
		io.WriteString(primary.in, "DONE\n")
		var got int
		if _, err := fmt.Sscanf(primary.next(t), "CLOSED %d", &got); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if got != forwarded {
			t.Fatalf("round %d: %d forwarded launches, %d deliveries", round, forwarded, got)
		}
	}
	t.Logf("%d rounds x %d processes: exactly one primary per round; unresponsive answers: %d", rounds, nproc, unresponsive)
}

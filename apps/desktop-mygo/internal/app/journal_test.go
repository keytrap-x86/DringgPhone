package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
)

func testLogger(stderr *bytes.Buffer) *logger {
	start := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	return &logger{w: stderr, now: func() time.Time { return start.Add(1500 * time.Millisecond) }, started: start, tag: "dringg", j: &journal{}}
}

// The stderr line keeps its form; the journal gets the same text, cleaned.
func TestLoggerFeedsTheJournal(t *testing.T) {
	var stderr bytes.Buffer
	l := testLogger(&stderr)
	l.printf("engine: %s", "running")
	if got := stderr.String(); got != "[ 1.500s dringg] engine: running\n" {
		t.Fatalf("stderr = %q", got)
	}
	lines, rev := l.j.snapshot()
	if len(lines) != 1 || lines[0].Text != "engine: running" || rev != 1 {
		t.Fatalf("journal = %+v, revision %d", lines, rev)
	}
}

func TestCleanLogLine(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                                 "plain",
		"two\nlines\r\nforged":                  "two lines  forged",
		`call from "Bob" <sip:bob@example.com>`: `call from "Bob" <sip:<redacted>>`,
		"SIPS:alice@host:5061;transport=tls x":  "SIPS:<redacted>;transport=tls x",
		"dial tel:+33123456789, then":           "dial tel:<redacted>, then",
		"engine: 2024-user@centrex.example.org": "engine: <redacted>",
		"shutdown: step did not finish in 6s":   "shutdown: step did not finish in 6s",
	} {
		if got := cleanLogLine(in); got != want {
			t.Errorf("cleanLogLine(%q) = %q, want %q", in, got, want)
		}
	}
	if got := []rune(cleanLogLine(strings.Repeat("é", 1000))); len(got) != journalLineMax+1 {
		t.Errorf("a long line keeps %d characters, want %d and an ellipsis", len(got), journalLineMax)
	}
}

func TestJournalKeepsTheNewestLines(t *testing.T) {
	j := &journal{}
	woken := 0
	wake := func() { woken++ }
	j.wake.Store(&wake)
	for i := range journalLines + 25 {
		j.add(time.Time{}, fmt.Sprint(i))
	}
	lines, rev := j.snapshot()
	if len(lines) != journalLines || lines[0].Text != "25" || lines[len(lines)-1].Text != fmt.Sprint(journalLines+24) {
		t.Fatalf("%d lines, first %q, last %q", len(lines), lines[0].Text, lines[len(lines)-1].Text)
	}
	if rev != journalLines+25 || woken != journalLines+25 {
		t.Fatalf("revision %d, %d wake-ups", rev, woken)
	}
}

// The file gets the lines logged before it was opened and those after, and what waits is written by the close.
func TestJournalFileIsWrittenAndFlushedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", LogFileName)
	j := &journal{}
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	j.add(at, "before the file")
	if err := j.openFile(path); err != nil {
		t.Fatal(err)
	}
	j.add(at.Add(time.Second), "after the file")
	j.closeFile(5 * time.Second)
	j.add(at, "after the close") // memory only, no panic
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "---- start ----\n2026-12-02 10:00:00.000 before the file\n2026-12-02 10:00:01.000 after the file\n"
	if string(raw) != want {
		t.Fatalf("file = %q, want %q", raw, want)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", info.Mode().Perm())
	}
}

func TestJournalFileRotatesAtItsBound(t *testing.T) {
	path := filepath.Join(t.TempDir(), LogFileName)
	j := &journal{}
	if err := j.openFile(path); err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 300)
	total := 0
	for total < 2*journalFileMax+journalFileMax/2 {
		// slower than the writer on purpose: a full queue drops lines, which is another test
		for len(j.file.Load().queue) > journalQueue/2 {
			time.Sleep(time.Millisecond)
		}
		j.add(time.Time{}, line)
		total += len(line) + 25
	}
	j.closeFile(10 * time.Second)
	for _, name := range []string{path, path + ".1"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() == 0 || info.Size() > journalFileMax {
			t.Errorf("%s holds %d bytes, want 1..%d", filepath.Base(name), info.Size(), journalFileMax)
		}
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 2 {
		t.Errorf("%d files in the log folder, want the file and one older file", len(entries))
	}
}

// A disk that does not keep up never blocks the logger: lines are dropped and counted.
func TestJournalFileDropsWhenFull(t *testing.T) {
	f := &journalFile{queue: make(chan string, 2), done: make(chan struct{})} // nobody reads the queue
	done := make(chan struct{})
	go func() {
		for range 10 {
			f.write(time.Time{}, "line")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("write blocked on a full queue")
	}
	if got := f.dropped.Load(); got != 8 {
		t.Fatalf("%d lines dropped, want 8", got)
	}
}

func TestJournalFileThatCannotOpenIsAnError(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-folder")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	j := &journal{}
	if err := j.openFile(filepath.Join(blocker, LogFileName)); err == nil {
		t.Fatal("no error for a log folder that is a file")
	}
	j.add(time.Time{}, "still kept in memory")
	if lines, _ := j.snapshot(); len(lines) != 1 {
		t.Fatalf("%d lines", len(lines))
	}
}

func account(n uint64, user string) domain.StoredAccount {
	a := domain.NewStoredAccount(domain.UUIDFromUint64(n), user, "secret-domain.example")
	a.DisplayName = domain.Some("Secret Name")
	return a
}

// What the transitions write: the engine, the network, each account by its position, each call by its number, with the SIP
// status and the server's reason. Never an address, a name or a number, even when a server puts one in its reason.
func TestLogTransitionsSayWhatChangedWithoutAnyAddress(t *testing.T) {
	var stderr bytes.Buffer
	c := &Core{log: testLogger(&stderr)}

	old := state.NewAppState()
	cur := state.NewAppState()
	cur.Engine = state.EngineRunningStatus()
	cur.Network = platform.NetworkOffline
	cur.Profiles = []state.AccountProfile{
		state.AccountProfileWithEngine(account(1, "alice-secret"), 7),
		state.AccountProfileWithEngine(account(2, "bob-secret"), 8),
	}
	cur.Accounts[7] = state.AccountState{ID: 7, Registration: domain.RegistrationRegistered}
	cur.Accounts[8] = state.AccountState{ID: 8, Registration: domain.RegistrationFailed, LastSipStatus: 403,
		LastReason: "Forbidden for sip:bob-secret@secret-domain.example\r\nforged: line"}
	cur.Calls[3] = domain.CallInfo{ID: 3, Sequence: 1, Direction: domain.DirectionIncoming, State: domain.CallIncoming,
		RemoteURI: `"Carol Secret" <sip:+33123456789@secret-domain.example>`}
	c.logTransitions(old, cur)

	next := state.NewAppState()
	*next = *cur
	next.Network = platform.NetworkOnline
	next.Accounts = map[domain.AccountID]state.AccountState{7: cur.Accounts[7], 8: {ID: 8, Registration: domain.RegistrationRegistered}}
	ended := cur.Calls[3]
	ended.State, ended.SipStatus, ended.Reason = domain.CallEnded, 486, "Busy Here"
	next.Calls = map[domain.CallID]domain.CallInfo{3: ended}
	c.logTransitions(cur, next)
	c.logTransitions(next, next) // nothing changed: nothing logged

	lines, _ := c.log.j.snapshot()
	var got []string
	for _, l := range lines {
		got = append(got, l.Text)
	}
	want := []string{
		"engine: running",
		"network: offline",
		"accounts: 2 saved",
		"account 1: registered",
		"account 2: registration failed (403 Forbidden for sip:<redacted> forged: line)",
		"call 1: incoming, ringing here",
		"network: online",
		"account 2: registered",
		"call 1: ended (486 Busy Here)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("journal:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	all := strings.Join(got, "\n") + stderr.String()
	for _, secret := range []string{"alice-secret", "bob-secret", "secret-domain", "Secret Name", "Carol", "33123456789"} {
		if strings.Contains(all, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
}

// From the engine's events to the file: a real start, a registration that fails then succeeds, an incoming call that ends, a
// quit. The file holds the lines; it never holds the account, the caller or the password. A new line wakes the screens only
// while the Logs pane is shown.
func TestJournalEndToEnd(t *testing.T) {
	h := newHarness(t)
	h.deps.LogFile = filepath.Join(h.tmp, "logs", LogFileName)
	c := h.up()
	h.waitRunning()
	h.saveAccount("alice-secret")
	var acc domain.AccountID
	for _, p := range c.Snapshot().State.Profiles {
		acc, _ = p.EngineID.Get()
	}
	has := func(text string) func() bool {
		return func() bool {
			lines, _ := c.LogLines()
			for _, l := range lines {
				if l.Text == text {
					return true
				}
			}
			return false
		}
	}
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationFailed, 403, "Forbidden"))
	waitFor(t, "the failed registration in the journal", 5*time.Second, has("account 1: registration failed (403 Forbidden)"))
	h.pump.emit(domain.NewRegistrationEvent(acc, domain.RegistrationRegistered, 200, "OK"))
	waitFor(t, "the registration in the journal", 5*time.Second, has("account 1: registered"))

	var wakes atomic.Int32
	off := c.Subscribe(func() { wakes.Add(1) })
	defer off()
	quiet := func() int32 { // the wake-ups of what is already under way have ended
		last := wakes.Load()
		for range 50 {
			time.Sleep(20 * time.Millisecond)
			if now := wakes.Load(); now == last {
				return now
			} else {
				last = now
			}
		}
		return last
	}
	before := quiet()
	c.Logf("a line nobody watches")
	if after := quiet(); after != before {
		t.Errorf("a line woke the screens %d time(s) while the Logs pane is not shown", after-before)
	}
	c.SettingsPaneShown(domain.Some(present.SettingsPaneLogs))
	before = quiet()
	c.Logf("a line the pane shows")
	waitFor(t, "a wake-up for a line while the Logs pane is shown", 5*time.Second, func() bool { return wakes.Load() > before })
	c.SettingsPaneShown(domain.None[present.SettingsPane]())

	h.pump.emit(domain.NewCallStateEvent(5, acc, domain.CallIncoming, domain.DirectionIncoming, `"Carol Secret" <sip:+33123456789@127.0.0.1>`, 0, ""))
	h.pump.emit(domain.NewCallStateEvent(5, acc, domain.CallEnded, domain.DirectionIncoming, `"Carol Secret" <sip:+33123456789@127.0.0.1>`, 487, "Request Terminated"))
	waitFor(t, "the end of the call in the journal", 5*time.Second, func() bool {
		lines, _ := c.LogLines()
		for _, l := range lines {
			if strings.HasPrefix(l.Text, "call ") && strings.HasSuffix(l.Text, ": ended (487 Request Terminated)") {
				return true
			}
		}
		return false
	})
	if c.LogFile() != h.deps.LogFile {
		t.Fatalf("LogFile = %q", c.LogFile())
	}
	h.quit()

	raw, err := os.ReadFile(h.deps.LogFile)
	if err != nil {
		t.Fatal(err)
	}
	file := string(raw)
	for _, want := range []string{"---- start ----", " engine: running\n", " account 1: registration failed (403 Forbidden)\n", " account 1: registered\n",
		": incoming, ringing here\n", ": ended (487 Request Terminated)\n", " quitting\n", " quit: engine stopped"} {
		if !strings.Contains(file, want) {
			t.Errorf("the file lacks %q", want)
		}
	}
	for _, secret := range []string{"alice-secret", "Carol", "33123456789", "pw\n", "sip:+"} {
		if strings.Contains(file, secret) {
			t.Errorf("the file holds %q", secret)
		}
	}
	if t.Failed() {
		t.Log(file)
	}
}

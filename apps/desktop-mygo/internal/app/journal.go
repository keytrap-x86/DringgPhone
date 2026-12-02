package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// The journal keeps what the app logs so that the user can read it afterwards (Settings > Logs) and after a restart (a file in
// the app's log folder). It receives every line of the logger, in order.
//
// A line never holds a secret, a caller's name or number, or an account's address: the lines are written from named fields by
// the code that logs them, and as a second guard every line goes through cleanLogLine (one line, bounded, call addresses
// replaced) before it is kept or written. A line may hold a folder path of this computer (the data folder, a file that could not
// be written).

const (
	// journalLines is how many lines the screen can show (the newest ones).
	journalLines = 500
	// journalLineMax bounds one line, in characters.
	journalLineMax = 400
	// journalFileMax is the size at which the file is rotated: the app keeps the file and one older file.
	journalFileMax = 1 << 20
	// journalQueue is how many lines may wait for the file; more are dropped and counted.
	journalQueue = 256
)

// LogFileName is the journal's file in the log folder; LogFileName+".1" is the older file kept beside it.
const LogFileName = "dringg.log"

// LogLine is one line of the journal.
type LogLine struct {
	At   time.Time
	Text string
}

type journal struct {
	mu    sync.Mutex
	lines []LogLine
	rev   atomic.Uint64
	// wake is called after a line was added (no lock held). It must not block.
	wake atomic.Pointer[func()]
	file atomic.Pointer[journalFile]
}

var (
	callAddress = regexp.MustCompile(`(?i)\b(sips?|tel):[^\s"'<>,;)]+`)
	// bareAddress is user@host written without a scheme.
	bareAddress = regexp.MustCompile(`[^\s"'<>:,;()=/\\]+@[A-Za-z0-9.\-]+`)
)

// cleanLogLine makes one bounded line of s and hides call addresses (a text that reached a log by mistake).
func cleanLogLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return ' '
		}
		return r
	}, s)
	s = callAddress.ReplaceAllString(s, "$1:<redacted>")
	s = bareAddress.ReplaceAllString(s, "<redacted>")
	if r := []rune(s); len(r) > journalLineMax {
		s = string(r[:journalLineMax]) + "…"
	}
	return s
}

// add keeps a line (already cleaned). Never blocks on the file.
func (j *journal) add(at time.Time, text string) {
	j.mu.Lock()
	if len(j.lines) == journalLines {
		copy(j.lines, j.lines[1:])
		j.lines = j.lines[:journalLines-1]
	}
	j.lines = append(j.lines, LogLine{At: at, Text: text})
	j.mu.Unlock()
	j.rev.Add(1)
	if f := j.file.Load(); f != nil {
		f.write(at, text)
	}
	if w := j.wake.Load(); w != nil {
		(*w)()
	}
}

// snapshot copies the lines, oldest first, with the revision they belong to.
func (j *journal) snapshot() ([]LogLine, uint64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]LogLine(nil), j.lines...), j.rev.Load()
}

// openFile starts writing to path (the lines kept so far first). A file that cannot be opened is reported as an error and the
// journal stays in memory only.
func (j *journal) openFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f := &journalFile{path: path, queue: make(chan string, journalQueue), done: make(chan struct{})}
	if err := f.open(); err != nil {
		return err
	}
	go f.run()
	f.queue <- "---- start ----"
	j.mu.Lock()
	for _, l := range j.lines {
		f.write(l.At, l.Text)
	}
	j.file.Store(f)
	j.mu.Unlock()
	return nil
}

// closeFile writes what waits and closes the file, waiting at most timeout.
func (j *journal) closeFile(timeout time.Duration) {
	f := j.file.Swap(nil)
	if f == nil {
		return
	}
	f.close(timeout)
}

// journalFile appends lines to a file from its own goroutine, so that logging never waits for the disk.
type journalFile struct {
	path    string
	queue   chan string
	done    chan struct{}
	dropped atomic.Uint64
	closing sync.Once
	// mu guards closed against a write racing the close.
	mu     sync.RWMutex
	closed bool

	// the goroutine's own
	f    *os.File
	size int64
}

func (f *journalFile) open() error {
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	f.f, f.size = file, info.Size()
	return nil
}

func (f *journalFile) write(at time.Time, text string) {
	line := at.Format("2006-01-02 15:04:05.000") + " " + text
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.closed {
		return
	}
	select {
	case f.queue <- line:
	default:
		f.dropped.Add(1)
	}
}

func (f *journalFile) run() {
	defer close(f.done)
	for line := range f.queue {
		if n := f.dropped.Swap(0); n > 0 {
			f.put(fmt.Sprintf("(%d lines were not written: the disk was too slow)", n))
		}
		f.put(line)
	}
	if f.f != nil {
		_ = f.f.Close()
	}
}

// put appends one line, rotating first when the file would pass its bound. After a failure the file is given up.
func (f *journalFile) put(line string) {
	if f.f == nil {
		return
	}
	if f.size > 0 && f.size+int64(len(line))+1 > journalFileMax {
		_ = f.f.Close() // closed before the rename: Windows refuses to rename an open file
		f.f = nil
		_ = os.Remove(f.path + ".1")
		_ = os.Rename(f.path, f.path+".1")
		if err := f.open(); err != nil {
			return
		}
	}
	n, err := f.f.WriteString(line + "\n")
	f.size += int64(n)
	if err != nil {
		_ = f.f.Close()
		f.f = nil
	}
}

func (f *journalFile) close(timeout time.Duration) {
	f.closing.Do(func() {
		f.mu.Lock()
		f.closed = true
		close(f.queue)
		f.mu.Unlock()
	})
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-f.done:
	case <-t.C:
	}
}

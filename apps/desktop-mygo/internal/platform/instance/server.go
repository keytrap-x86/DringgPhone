package instance

import (
	"errors"
	"io"
	"sync"
	"time"
)

// The bounds of this package (the final numbers; every transport and every doc refers to these constants).
const (
	// ioTimeout bounds one connection's I/O: connecting, writing the message, reading the reply (client), and reading the
	// message (server: the deadline is set BEFORE the first byte is read, so an idle client holds its slot for at most this).
	ioTimeout = 2 * time.Second

	// AcquireTimeout bounds Acquire in total, on every OS: waiting for a primary that is still binding, retries, and the
	// last attempt. Each attempt is clipped to the time left, so the bound is real (it was 20 x 2.1 s on Windows).
	AcquireTimeout = 4 * time.Second

	// CloseTimeout bounds Server.Close: the wait for the delivery goroutine to hand over what was already acknowledged.
	CloseTimeout = 2 * time.Second

	// maxConns bounds the connections served at once; further ones are dropped (the client retries within AcquireTimeout).
	maxConns = 8

	// queueSize is the number of acknowledged messages that may wait for the sink.
	queueSize = 16

	retryPauseMin = 5 * time.Millisecond
	retryPauseMax = 50 * time.Millisecond
)

// ErrCloseTimeout: Close gave up waiting for the sink (it was still busy after CloseTimeout). The listener is closed and
// the resources are released; messages still queued are delivered when the sink returns.
var ErrCloseTimeout = errors.New("the sink was still busy when the server was closed")

// readMessage reads one bounded, self-delimited message (PLAT-015) from r; the caller has set the deadline. Reaching the end
// of input before the END line is handed to Decode like Rust (it answers Incomplete); a timeout or more than MaxMessage
// bytes drops the message.
func readMessage(r io.Reader) ([]byte, bool) {
	buf := make([]byte, 0, 256)
	chunk := make([]byte, 1024)
	for {
		n, err := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > MaxMessage {
			return nil, false
		}
		if IsComplete(buf) {
			return buf, true
		}
		if err != nil {
			return buf, errors.Is(err, io.EOF)
		}
	}
}

// deliverer hands acknowledged messages to the sink from ONE goroutine through a bounded queue, so the listener never waits
// for the sink (F5). The rule that makes an acknowledgement truthful: a message is acknowledged only after enqueue returned
// true, and enqueue returns false once the deliverer is closing. Both the check and the queue operation happen under one lock.
type deliverer struct {
	mu      sync.Mutex
	queue   chan Forwarded
	started bool
	closed  bool
	done    chan struct{} // closed when the delivery goroutine ended (or there was none)
}

func newDeliverer() *deliverer {
	return &deliverer{queue: make(chan Forwarded, queueSize), done: make(chan struct{})}
}

// start runs the delivery goroutine; false when it was started or closed already.
func (d *deliverer) start(sink func(Forwarded)) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.started || d.closed {
		return false
	}
	d.started = true
	go func() {
		defer close(d.done)
		for m := range d.queue {
			if sink != nil {
				sink(m)
			}
		}
	}()
	return true
}

// enqueue queues m; false when closing or when the queue is full (the caller must then NOT acknowledge).
func (d *deliverer) enqueue(m Forwarded) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || !d.started {
		return false
	}
	select {
	case d.queue <- m:
		return true
	default:
		return false
	}
}

// refuse stops accepting messages (enqueue returns false from now on). Idempotent.
func (d *deliverer) refuse() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	d.closed = true
	if d.started {
		close(d.queue)
	} else {
		close(d.done)
	}
}

// wait waits at most timeout for the queued messages to be delivered; false on timeout. Safe from any goroutine, the sink's
// own included: the wait is bounded, so a sink that is waiting for the caller costs the timeout, never a deadlock.
func (d *deliverer) wait(timeout time.Duration) bool {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-d.done:
		return true
	case <-t.C:
		return false
	}
}

// forwardUntil calls try until it succeeds or the deadline has passed. Every attempt gets the time that is left (try must
// not use more), so the TOTAL is bounded by deadline whatever one attempt costs. An errUnexpectedReply stops at once
// (something answered, retrying cannot help). The last error is returned. BOTH transports run their whole Acquire through it
// (their `try` first elects, by lock or mutex, and only then forwards), so the bound tested on it is the bound of Acquire.
func forwardUntil(deadline time.Time, now func() time.Time, sleep func(time.Duration), try func(left time.Duration) error) error {
	pause := retryPauseMin
	for {
		left := deadline.Sub(now())
		err := try(max(left, 0))
		if err == nil {
			return nil
		}
		left = deadline.Sub(now())
		if left <= 0 || errors.Is(err, errUnexpectedReply) {
			return err
		}
		sleep(min(pause, left))
		pause = min(pause*2, retryPauseMax)
	}
}

// errUnexpectedReply: something answered, but not with our acknowledgement. Not transient: retrying cannot help.
var errUnexpectedReply = errors.New("unexpected reply")

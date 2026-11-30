// Package plugin is the payment contract logic of the ZVT plugin: the
// authorize, refund, reversal and readers hooks over package zvt and a small
// host port. It is untagged and has no wasm imports, so `go test` covers it;
// wasm/main.go wires the real host functions to the ports below, and tests
// wire fakes (and, in harness/, the real wazero host).
package plugin

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// Host return codes of the tcp_* functions (universal-till wasm_hostfns.go).
const (
	CodeNotFound int32 = -1
	CodeDenied   int32 = -2
	CodeInternal int32 = -3
	CodeInvalid  int32 = -4
)

// HostError is a negative host return code.
type HostError struct {
	Op   string
	Code int32
}

func (e *HostError) Error() string { return fmt.Sprintf("%s: host code %d", e.Op, e.Code) }

// KV is plugin storage (storage_get / storage_set). Put reports the host's
// refusal; callers log it and never ignore it.
type KV interface {
	Get(key string) string
	Put(key string, v []byte) error
}

// TCP is the host's tcp_open / tcp_write / tcp_read / tcp_close. Handles
// outlive the event (the host holds them), which the resume path relies on.
type TCP interface {
	Open(host string, port int, timeout time.Duration) (int32, error)
	Write(h int32, p []byte) error
	Read(h int32, buf []byte, timeout time.Duration) (int, error)
	Close(h int32)
}

// Host is everything the hooks need from the outside.
type Host struct {
	KV      KV
	Setting func(key string) string // settings_get; "" when unset
	TCP     TCP
	Now     func() time.Time
	Logf    func(format string, args ...any)

	// Gate is the host's payment gate (30 s for a TCP plugin without the
	// terminal gate seam, design 5.1); Margin is how long before it the
	// plugin stops reading and answers outcome_unknown. Zero = defaults.
	Gate   time.Duration
	Margin time.Duration
}

const (
	defaultGate   = 30 * time.Second
	defaultMargin = 5 * time.Second
	dialTimeout   = 3 * time.Second
	probeT3       = 2 * time.Second
	probeDial     = 1500 * time.Millisecond
	probeTTL      = 10 * time.Second
)

func (h Host) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h Host) logf(format string, args ...any) {
	if h.Logf != nil {
		h.Logf(format, args...)
	}
}

func (h Host) gate() (gate, margin time.Duration) {
	gate, margin = h.Gate, h.Margin
	if gate <= 0 {
		gate = defaultGate
	}
	if margin <= 0 {
		margin = defaultMargin
	}
	return
}

type clock struct{ h Host }

func (c clock) Now() time.Time { return c.h.now() }

// handleConn adapts a host handle to zvt.Conn. tcp_read reports a timeout and
// a closed peer with the same code (-3), so they are told apart by elapsed
// time: a read that returned well before its deadline hit a closed or broken
// connection. A read cut short by the event deadline therefore looks like a
// broken connection, which is why the plugin ends its own reads Margin before
// the gate.
type handleConn struct {
	h      Host
	handle int32
}

func (c handleConn) Write(p []byte) error { return c.h.TCP.Write(c.handle, p) }

func (c handleConn) Read(buf []byte, timeout time.Duration) (int, error) {
	start := c.h.now()
	n, err := c.h.TCP.Read(c.handle, buf, timeout)
	if err == nil {
		return n, nil
	}
	var he *HostError
	if errors.As(err, &he) {
		switch he.Code {
		case CodeInternal:
			if c.h.now().Sub(start) >= timeout-timeout/5 {
				return 0, zvt.ErrTimeout
			}
			return 0, io.EOF
		case CodeNotFound:
			return 0, io.EOF
		}
	}
	return 0, err
}

func (c handleConn) Close() error { c.h.TCP.Close(c.handle); return nil }

// clockCtx is a context whose deadline is checked against the injected clock
// on every Err call. Go's own deadline contexts rely on a timer firing, and
// under wasip1 a guest blocked in host calls never lets the scheduler run it.
type clockCtx struct {
	deadline time.Time
	now      func() time.Time
}

func (c clockCtx) Deadline() (time.Time, bool) { return c.deadline, true }
func (c clockCtx) Done() <-chan struct{}       { return nil }
func (c clockCtx) Value(any) any               { return nil }
func (c clockCtx) Err() error {
	if !c.now().Before(c.deadline) {
		return errDeadline
	}
	return nil
}

var errDeadline = errors.New("context deadline exceeded")

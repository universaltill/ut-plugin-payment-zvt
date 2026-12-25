package zvt

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

// Simulator test of 2026-12-25, finding 1: once an approving 04 0F was
// acknowledged, 06 B0 is never sent. Whether a stop then undoes a payment on a
// real terminal is unknown (2.24 leaves it to the implementation), so it is
// not tried. The answer stays unknown without the completion (2.2.9: 06 1E may
// still follow and says the transaction failed).
func TestNoStopAfterAnAcknowledgedApproval(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk, steps: []step{b(ack), b(si00)}}
	var abortErr error
	tried := false
	cfg := Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}
	cfg.OnTick = func(c *Client) {
		if !tried && c.Pending04F() != nil {
			tried, abortErr = true, c.Abort()
		}
	}
	c := NewClient(fc, cfg)
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("want unknown, got %v", err)
	}
	if !tried || !errors.Is(abortErr, ErrApproved) {
		t.Fatalf("Abort after the approval: tried %v, %v", tried, abortErr)
	}
	for _, w := range fc.writes {
		if bytes.HasPrefix(w, []byte{0x06, 0xB0}) {
			t.Fatal("06 B0 sent after an acknowledged approval")
		}
	}
}

// The same on a resumed connection whose approval was acknowledged before.
func TestNoStopOnAResumedApproval(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk}
	si, err := DecodeStatusInfo(h("2700 04000000001999"))
	if err != nil {
		t.Fatal(err)
	}
	c := Resume(fc, Config{Password: "123456", Clock: clk}, si, false)
	if err := c.Abort(); !errors.Is(err, ErrApproved) || len(fc.writes) != 0 {
		t.Fatalf("%v, %d writes", err, len(fc.writes))
	}
	// A declined 04 0F does not block a stop.
	si.ResultCode = 0x05
	c = Resume(fc, Config{Password: "123456", Clock: clk}, si, false)
	if err := c.Abort(); err != nil || len(fc.writes) != 1 {
		t.Fatalf("%v, %d writes", err, len(fc.writes))
	}
}

// Finding 2: T3 bounds only the wait for 80 00 (PA00P016 5.2.5). The wait from
// the terminal's 80 00 to its completion is T4 (5.2.6), also for a login.
func TestALoginThatTakesLongerThanT3Completes(t *testing.T) {
	c, _, _ := newFake(b(ack), step{silence: 8 * time.Second}, b(cmp))
	if err := c.Register(context.Background(), true, false); err != nil {
		t.Fatalf("a login completed after 8 s was refused: %v", err)
	}
}

// T3 still bounds the wait for the 80 00 itself.
func TestALoginWithoutAnAcknowledgementStillEndsAtT3(t *testing.T) {
	c, _, clk := newFake()
	start := clk.Now()
	if err := c.Register(context.Background(), true, false); !errors.Is(err, ErrNoAck) {
		t.Fatalf("want no ack, got %v", err)
	}
	if d := clk.Now().Sub(start); d > 6*time.Second {
		t.Fatalf("waited %v", d)
	}
}

// Finding 5: a failed payment ends in one of three forms seen in the
// simulators and the spec; each is a refusal, none is unknown or approved.
func TestEveryFormOfAFailedPaymentIsARefusal(t *testing.T) {
	for name, steps := range map[string][]step{
		"04 0F result 05, then 06 0F (simulators)":        {b(ack), b("040F02 2705"), b(cmp)},
		"04 0F result 05, then 06 1E 05 (2.2.9)":          {b(ack), b("040F02 2705"), b("061E01 05")},
		"06 1E 6C without 04 0F (2.2.9, abort on the PT)": {b(ack), b("061E01 6C")},
	} {
		c, _, _ := newFake(steps...)
		r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
		var ae *AbortError
		switch {
		case errors.Is(err, ErrOutcomeUnknown):
			t.Errorf("%s: unknown: %v", name, err)
		case err == nil && r.Approved:
			t.Errorf("%s: approved", name)
		case err == nil && !r.Approved, errors.As(err, &ae):
		default:
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A declined 04 0F does not block a stop on a live link either.
func TestAStopAfterADeclineIsStillSent(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk, steps: []step{b(ack), b("040F02 2705")}}
	var abortErr error
	tried := false
	cfg := Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}
	cfg.OnTick = func(c *Client) {
		if !tried && c.Pending04F() != nil {
			tried, abortErr = true, c.Abort()
		}
	}
	_, _ = NewClient(fc, cfg).Authorise(context.Background(), AuthOpts{Amount: 1999})
	sent := false
	for _, w := range fc.writes {
		sent = sent || bytes.HasPrefix(w, []byte{0x06, 0xB0})
	}
	if !tried || abortErr != nil || !sent {
		t.Fatalf("tried %v, %v, 06 B0 sent %v", tried, abortErr, sent)
	}
}

// After the 80 00 every message of a login restarts T4, not T3: an
// intermediate status, then 8 s of quiet, then the completion.
func TestALoginWithAStatusThenAPauseCompletes(t *testing.T) {
	c, _, _ := newFake(b(ack), b("04FF01 0A"), step{silence: 8 * time.Second}, b(cmp))
	if err := c.Register(context.Background(), true, false); err != nil {
		t.Fatalf("refused: %v", err)
	}
}

// Round 5, item 3: an approval read late from a resumed link (it waited longer
// than the terminal waits for our acknowledgement) still blocks a stop.
func TestALateApprovalBlocksAStop(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk, steps: []step{b(si00)}}
	var abortErr error
	tried := false
	cfg := Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}
	cfg.OnTick = func(c *Client) {
		if !tried && c.Pending04F() != nil {
			tried, abortErr = true, c.Abort()
		}
	}
	c := Resume(fc, cfg, nil, true)
	_, _ = c.Await(context.Background())
	if !tried || !errors.Is(abortErr, ErrApproved) {
		t.Fatalf("tried %v, %v", tried, abortErr)
	}
	for _, w := range fc.writes {
		if bytes.HasPrefix(w, []byte{0x06, 0xB0}) {
			t.Fatal("06 B0 sent after a late approval")
		}
	}
}

// NoStop on a resumed link with no stored answer blocks a stop too.
func TestNoStopOnAResumedLink(t *testing.T) {
	clk := &fakeClock{time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk}
	c := Resume(fc, Config{Password: "123456", Clock: clk}, nil, false)
	c.NoStop()
	if err := c.Abort(); !errors.Is(err, ErrApproved) || len(fc.writes) != 0 {
		t.Fatalf("%v, %d writes", err, len(fc.writes))
	}
}

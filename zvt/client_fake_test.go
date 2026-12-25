package zvt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"
)

// fakeClock only moves when a fake read times out: no test sleeps.
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

type step struct {
	data    []byte        // bytes delivered by this read (split via chunk)
	chunk   int           // deliver at most this many bytes per read (0 = all)
	silence time.Duration // instead of data: advance the clock, return ErrTimeout
	eof     bool
}

type fakeConn struct {
	clk    *fakeClock
	steps  []step
	writes [][]byte
	// failFrom > 0: the write with this index (0 = the command) and every
	// later one fails, as on a link that died mid-sequence.
	failFrom int
	writeErr error // every write fails with it
}

func (f *fakeConn) Write(p []byte) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	if f.failFrom > 0 && len(f.writes) >= f.failFrom {
		return io.ErrClosedPipe
	}
	f.writes = append(f.writes, append([]byte(nil), p...))
	return nil
}
func (f *fakeConn) Close() error { return nil }
func (f *fakeConn) Read(buf []byte, timeout time.Duration) (int, error) {
	if len(f.steps) == 0 {
		f.clk.t = f.clk.t.Add(timeout)
		return 0, ErrTimeout
	}
	s := &f.steps[0]
	switch {
	case s.eof:
		return 0, io.EOF
	case s.silence > 0:
		d := min(s.silence, timeout)
		f.clk.t = f.clk.t.Add(d)
		s.silence -= d
		if s.silence <= 0 {
			f.steps = f.steps[1:]
		}
		return 0, ErrTimeout
	}
	n := len(s.data)
	if s.chunk > 0 {
		n = min(n, s.chunk)
	}
	n = copy(buf, s.data[:n])
	s.data = s.data[n:]
	if len(s.data) == 0 {
		f.steps = f.steps[1:]
	}
	return n, nil
}

func newFake(steps ...step) (*Client, *fakeConn, *fakeClock) {
	clk := &fakeClock{time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
	fc := &fakeConn{clk: clk, steps: steps}
	return NewClient(fc, Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}), fc, clk
}

func b(s string) step { return step{data: h(s)} }

const (
	ack = "800000"
	cmp = "060F00"
	// 04 0F with result 00, amount 19.99
	si00 = "040F09 2700 04000000001999"
)

func TestFragmentedOneByteAtATime(t *testing.T) {
	c, _, _ := newFake(step{data: h(ack + si00 + cmp), chunk: 1})
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if err != nil || !r.Approved || r.Info.Amount != 1999 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestPTMessagesAreAckedAndUnknownOnesIgnored(t *testing.T) {
	// 06 D1 print line between 80 00 and 04 0F: acked, content ignored.
	c, fc, _ := newFake(b(ack), b("06D1 03 414243"), b(si00), b(cmp))
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if err != nil || !r.Approved {
		t.Fatalf("%+v %v", r, err)
	}
	acks := 0
	for _, w := range fc.writes[1:] { // writes[0] is the command
		if bytes.Equal(w, h(ack)) {
			acks++
		}
	}
	if acks != 3 {
		t.Errorf("acks = %d, want 3 (06 D1, 04 0F and the completion 06 0F)", acks)
	}
}

// Design: "ack every PT message 80 00 00" (FR-4). The completion and the abort
// are PT messages too; the last write of a sequence is their acknowledgement.
func TestCompletionAndAbortAreAcked(t *testing.T) {
	c, fc, _ := newFake(b(ack), b(si00), b(cmp))
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || !r.Approved {
		t.Fatalf("%+v %v", r, err)
	}
	if n := len(fc.writes); n != 3 || !bytes.Equal(fc.writes[2], h(ack)) {
		t.Fatalf("writes after 06 0F = %x, want command, ack of 04 0F, ack of 06 0F", fc.writes)
	}
	c, fc, _ = newFake(b(ack), b("061E016C"))
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || !r.Aborted {
		t.Fatalf("%+v %v", r, err)
	}
	if n := len(fc.writes); n != 2 || !bytes.Equal(fc.writes[1], h(ack)) {
		t.Fatalf("writes after 06 1E = %x, want command, ack of 06 1E", fc.writes)
	}
}

// Tester survivor (2026-11-30): the acknowledgement of 04 0F could not be
// written. The terminal may reverse a payment whose status it could not
// deliver, or keep it: never approved, never a plain decline, nothing left to
// resume.
func TestAckWriteFailureAfterStatusInfoIsUnknown(t *testing.T) {
	c, fc, _ := newFake(b(ack), b(si00), b(cmp))
	fc.failFrom = 1 // the command goes out, the ack of 04 0F does not
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if r != nil || !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("result %+v err %v, want ErrOutcomeUnknown", r, err)
	}
	if c.Pending() {
		t.Error("pending after a dead link: nothing can be resumed on it")
	}
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); !errors.Is(err, ErrStaleConn) {
		t.Errorf("second command on the dead link: %v, want ErrStaleConn", err)
	}
	// Same for an intermediate status and a print line before 04 0F.
	for _, pt := range []string{"04FF0100", "06D1 03 414243"} {
		c, fc, _ = newFake(b(ack), b(pt), b(si00), b(cmp))
		fc.failFrom = 1
		if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); r != nil || !errors.Is(err, ErrOutcomeUnknown) {
			t.Fatalf("%s: result %+v err %v, want ErrOutcomeUnknown", pt, r, err)
		}
	}
}

// The decision is in the acknowledged 04 0F: a completion whose own
// acknowledgement cannot be written does not undo it, but the link is dead.
func TestCompletionAckWriteFailureKeepsTheDecision(t *testing.T) {
	c, fc, _ := newFake(b(ack), b(si00), b(cmp))
	fc.failFrom = 2
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if err != nil || !r.Approved {
		t.Fatalf("%+v %v", r, err)
	}
	if _, _, err := c.Status(context.Background()); !errors.Is(err, ErrStaleConn) {
		t.Errorf("next command on the dead link: %v, want ErrStaleConn", err)
	}
}

func TestT3ExpiryUsesFakeClock(t *testing.T) {
	c, _, clk := newFake() // nothing ever arrives
	start := clk.Now()
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1})
	if !errors.Is(err, ErrNoAck) {
		t.Fatalf("err = %v", err)
	}
	if got := clk.Now().Sub(start); got < 5*time.Second || got > 5*time.Second+10*time.Millisecond {
		t.Errorf("clock advanced %v, want T3 = 5s (+ one 1ms last-chance read)", got)
	}
}

func TestIntermediateStatusResetsT4AndPTCanSetT4(t *testing.T) {
	// 80 00, then 170 s silence, 04 FF (resets T4), 170 s silence, 04 0F.
	// Each gap is below T4 = 180 s but the sum is above it: only a reset lets it pass.
	c, _, _ := newFake(b(ack), step{silence: 170 * time.Second}, b("04FF01 0A"),
		step{silence: 170 * time.Second}, b(si00), b(cmp))
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if err != nil || !r.Approved {
		t.Fatalf("T4 reset failed: %+v %v", r, err)
	}
	// PT lengthens T4 to 3 minutes via the timeout byte (minutes).
	c, _, _ = newFake(b(ack), b("04FF02 04 03"), step{silence: 170 * time.Second}, b(si00), b(cmp))
	if r, err = c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || !r.Approved {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestT4ExpiryWithoutStatusInfoIsUnknown(t *testing.T) {
	c, _, clk := newFake(b(ack))
	start := clk.Now()
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
	if got := clk.Now().Sub(start); got < 180*time.Second || got > 180*time.Second+10*time.Millisecond {
		t.Errorf("waited %v, want T4 = 180s", got)
	}
	if c.Pending() {
		t.Error("pending after T4 expiry: the PT gave up, nothing to resume")
	}
}

func TestAckThenEOFIsUnknown(t *testing.T) {
	c, _, _ := newFake(b(ack), step{eof: true})
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v", err)
	}
}

// 04 0F is not the end: another one can follow, or a 06 1E. Without the end the
// caller has to ask the terminal (Repeat Receipt).
func TestStatusInfoWithoutCompletionIsUnknown(t *testing.T) {
	c, _, _ := newFake(b(ack), b(si00))
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if r != nil || !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestLastStatusInfoCounts(t *testing.T) {
	// result 55 decimal (wrong PIN), 100 s later approved
	c, _, _ := newFake(b(ack), b("040F02 2737"), step{silence: 100 * time.Second}, b(si00), b(cmp))
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || !r.Approved {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestAbortAfterApprovalIsUnknown(t *testing.T) {
	c, _, _ := newFake(b(ack), b(si00), b("061E0166"))
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); r != nil || !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("%+v %v", r, err)
	}
	// after a refused card it is a plain refusal
	c, _, _ = newFake(b(ack), b("040F02 2737"), b("061E0166"))
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || r.Approved || !r.Aborted {
		t.Fatalf("%+v %v", r, err)
	}
}

// The caller can store the result before the acknowledgement makes it final.
func TestOnInfoRunsBeforeAndAfterTheAcknowledgement(t *testing.T) {
	c, fc, _ := newFake(b(ack), b(si00), b(cmp))
	var seen []string
	c.cfg.OnInfo = func(si *StatusInfo, sent bool) { seen = append(seen, fmt.Sprint(sent, len(fc.writes))) }
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(seen) != "[false 1 true 2]" {
		t.Fatalf("%v", seen)
	}
}

func TestCompletionWithoutResultIsUnknown(t *testing.T) {
	c, _, _ := newFake(b(ack), b(cmp))
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("err = %v", err)
	}
}

func TestNegativeAckIsNegativeError(t *testing.T) {
	c, _, _ := newFake(b("849C00"))
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1})
	var ne *NegativeError
	if !errors.As(err, &ne) || ne.Code != 0x9C {
		t.Fatalf("err = %v", err)
	}
	if c.Pending() {
		t.Error("pending after refusal")
	}
}

func TestEndOfDayAbortIsAbortError(t *testing.T) {
	c, _, _ := newFake(b(ack), b("061E016C"))
	_, err := c.EndOfDay(context.Background())
	var ae *AbortError
	if !errors.As(err, &ae) || ae.Code != 0x6C {
		t.Fatalf("err = %v", err)
	}
}

func TestEndOfDayNonZeroResultIsAbortErrorNotPartialSuccess(t *testing.T) {
	c, _, _ := newFake(b(ack), b("040F09 276F 04000000000100"), b(cmp))
	rep, err := c.EndOfDay(context.Background())
	var ae *AbortError
	if rep != nil || !errors.As(err, &ae) {
		t.Fatalf("rep=%+v err=%v", rep, err)
	}
}

func TestOversizeFrameSkippedNotAllocated(t *testing.T) {
	big := append(h("06D3FF 20 4E"), bytes.Repeat([]byte{1}, 20000)...) // 20000-byte text block
	c, _, _ := newFake(b(ack), step{data: big, chunk: 700}, b(si00), b(cmp))
	r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if err != nil || !r.Approved || r.SkippedOversize != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestBadAmountSendsNothing(t *testing.T) {
	c, fc, _ := newFake()
	for _, a := range []int64{-5, 1000000000000} {
		if _, err := c.Authorise(context.Background(), AuthOpts{Amount: a}); !errors.Is(err, ErrAmountRange) {
			t.Errorf("%d: %v", a, err)
		}
	}
	if len(fc.writes) != 0 {
		t.Errorf("%d bytes frames written for invalid amounts", len(fc.writes))
	}
}

func TestTransactionRef(t *testing.T) {
	si := &StatusInfo{TerminalID: "12345678", Date: "1130", Trace: 42, Receipt: 123, HasReceipt: true}
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	ref, err := BuildTransactionRef(si, now)
	if err != nil || ref != "zvt1:12345678:20261130:000042:0123" {
		t.Fatalf("ref = %q, %v", ref, err)
	}
	// Receipt wraps at 9999: the same receipt on another day is a different ref.
	other, _ := BuildTransactionRef(&StatusInfo{TerminalID: "12345678", Date: "1201", Trace: 42, Receipt: 123, HasReceipt: true}, now.AddDate(0, 0, 1))
	if other == ref || len(ref) > 128 {
		t.Errorf("collision or too long: %q %q", ref, other)
	}
	// 31 Dec result handled on 1 Jan keeps the old year.
	ny, _ := BuildTransactionRef(&StatusInfo{TerminalID: "12345678", Date: "1231", Trace: 1, Receipt: 1, HasReceipt: true}, time.Date(2027, 1, 1, 0, 5, 0, 0, time.UTC))
	if ny != "zvt1:12345678:20261231:000001:0001" {
		t.Errorf("year rollover: %q", ny)
	}
	// No buildable ref without a terminal id or a receipt number.
	for _, bad := range []*StatusInfo{{Date: "1130", Receipt: 1, HasReceipt: true}, {TerminalID: "12345678", Date: "1130"}} {
		if r, err := BuildTransactionRef(bad, now); err == nil {
			t.Errorf("built %q from %+v", r, bad)
		}
	}
	got, ok := ParseTransactionRef(ref)
	if !ok || got.Receipt != 123 || got.Trace != 42 || got.TerminalID != "12345678" {
		t.Errorf("%+v %v", got, ok)
	}
	for _, bad := range []string{"", "x", "zvt1:1:2:3:4", "zvt1:12345678:20261130:000042:12345", "ch_3Abc", "zvt1:1234567a:20261130:000042:0123", "zvt1::20261130:000042:0123"} {
		if _, ok := ParseTransactionRef(bad); ok {
			t.Errorf("ParseTransactionRef(%q) accepted", bad)
		}
	}
}

// A transaction that ended without the terminal's final message leaves the
// connection stale: a late reply must never be read as the next command's answer.
func TestStaleConnectionRefusesNextCommand(t *testing.T) {
	c, fc, _ := newFake(b(ack)) // T4 expires without 04 0F
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	fc.steps = []step{b(ack + "040F09 2700 04000000099999" + cmp)}
	n := len(fc.writes)
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 500}); !errors.Is(err, ErrStaleConn) {
		t.Fatalf("err = %v, want ErrStaleConn (must not approve 5.00 from the old 999.99 result)", err)
	}
	if len(fc.writes) != n {
		t.Error("a command was written on a stale connection")
	}
}

func TestStaleAfterNoAckAndAfterMissingCompletion(t *testing.T) {
	c, _, _ := newFake()
	c.Authorise(context.Background(), AuthOpts{Amount: 1})
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1}); !errors.Is(err, ErrStaleConn) {
		t.Errorf("after ErrNoAck: %v", err)
	}
	c, _, _ = newFake(b(ack), b(si00)) // 04 0F but the completion never comes
	c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	if _, err := c.Refund(context.Background(), 100); !errors.Is(err, ErrStaleConn) {
		t.Errorf("after missing completion: %v", err)
	}
}

func TestCleanEndsLeaveConnectionUsable(t *testing.T) {
	c, _, _ := newFake(b(ack+si00+cmp), b(ack+"061E016C"))
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil {
		t.Fatal(err)
	}
	if r, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); err != nil || !r.Aborted {
		t.Fatalf("second on same conn: %+v %v", r, err)
	}
}

func TestAbortWithNothingPendingSendsNothing(t *testing.T) {
	c, fc, _ := newFake()
	if err := c.Abort(); !errors.Is(err, ErrNoPending) || len(fc.writes) != 0 {
		t.Fatalf("err=%v writes=%d", err, len(fc.writes))
	}
}

func TestNegativeAfterAbortRequestIsNotARefusalOfThePayment(t *testing.T) {
	// Abort was requested before the 80 00; the PT answers 84 1E (refusing the
	// abort), then accepts the payment and completes it. Must stay approved,
	// never turn into a refusal while the card may be charged.
	c, _, clk := newFake(b("841E00"), b(ack), b(si00), b(cmp))
	tx := &txn{kind: kindPayment, abortRq: true, driving: true, t4: c.cfg.T4, deadline: clk.Now().Add(c.cfg.T3)}
	c.cur = tx
	res, err := c.drive(context.Background(), tx)
	if err != nil || !res.Approved || !res.AbortRequested {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestAfterAckNegativeWithoutAbortIsUnknownNotRefusal(t *testing.T) {
	c, _, _ := newFake(b(ack), b("849C00"))
	_, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999})
	var ne *NegativeError
	if !errors.Is(err, ErrOutcomeUnknown) || errors.As(err, &ne) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown, not NegativeError", err)
	}
}

func TestContextExpiryBeforeAckKeepsHandleAndBlocksSecondAuthorise(t *testing.T) {
	c, _, _ := newFake() // nothing arrives
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.Authorise(ctx, AuthOpts{Amount: 1999})
	if !errors.Is(err, ErrOutcomeUnknown) || !c.Pending() {
		t.Fatalf("err=%v pending=%v: the command was written, so the outcome is unknown", err, c.Pending())
	}
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 1999}); !errors.Is(err, ErrBusy) {
		t.Errorf("second authorise: %v, want ErrBusy", err)
	}
}

func TestAwaitRefusesConcurrentDrive(t *testing.T) {
	c, _, _ := newFake(b(ack))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Authorise(ctx, AuthOpts{Amount: 1999}) // leaves a pending, not-driven txn
	c.mu.Lock()
	c.cur.driving = true
	c.mu.Unlock()
	if _, err := c.Await(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("Await while driven: %v", err)
	}
}

// A write that broke may have reached the terminal. Only "nothing was written"
// is a proof that no payment runs.
func TestABrokenWriteIsUnknown(t *testing.T) {
	c, fc, _ := newFake()
	fc.writeErr = io.ErrClosedPipe
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 100}); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("broken write: %v", err)
	}
	c, fc, _ = newFake()
	fc.writeErr = ErrNotWritten
	if _, err := c.Authorise(context.Background(), AuthOpts{Amount: 100}); err == nil || errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("nothing written: %v", err)
	}
}

// An approval that waited in the socket longer than the terminal waits for our
// acknowledgement may already be reversed (2.2.8).
func TestALateApprovalIsUnknown(t *testing.T) {
	_, fc, clk := newFake(step{data: []byte{0x04, 0x0F, 0x09, 0x27, 0x00, 0x04, 0, 0, 0, 0, 0x10, 0x00, 0x06, 0x0F, 0x00}})
	c := Resume(fc, Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}, nil, true)
	if _, err := c.Await(context.Background()); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("late approval: %v", err)
	}
	_, fc, clk = newFake(step{data: []byte{0x04, 0x0F, 0x09, 0x27, 0x00, 0x04, 0, 0, 0, 0, 0x10, 0x00, 0x06, 0x0F, 0x00}})
	c = Resume(fc, Config{Password: "123456", Clock: clk, T3: 5 * time.Second, T4: 180 * time.Second}, nil, false)
	if res, err := c.Await(context.Background()); err != nil || !res.Approved {
		t.Fatalf("approval read in time: %v %+v", err, res)
	}
}

package zvt

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Conn is the only transport the codec/client needs. There is deliberately no
// net import in this package: a native test wraps a net.Conn (zvt/tcpconn),
// the wasip1 build wraps plugin.TCPOpen.
type Conn interface {
	Write(p []byte) error
	// Read blocks for at most timeout and returns ErrTimeout when nothing
	// arrived. A closed peer returns io.EOF.
	Read(buf []byte, timeout time.Duration) (int, error)
	Close() error
}

// Clock is injected so no test sleeps in real time.
type Clock interface{ Now() time.Time }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Config for a Client.
type Config struct {
	Password string // 6 digits; never logged
	Currency uint16 // ISO 4217 numeric, 0 = omit
	Clock    Clock
	T3       time.Duration // command -> 80 00 (default 5 s)
	T4       time.Duration // PT 80 00 -> completion (default 180 s)
	MaxData  int           // decoder cap (default DefaultMaxData)
}

const pollSlice = 250 * time.Millisecond

// Result is the outcome of an authorisation, reversal or refund that the
// terminal answered.
type Result struct {
	Approved        bool
	Info            *StatusInfo // nil if the terminal aborted before 04 0F
	Statuses        []IntermediateStatus
	Aborted         bool // terminal sent 06 1E
	AbortCode       byte
	AbortRequested  bool // we sent 06 B0 during this transaction
	NoCompletion    bool // 04 0F seen but 06 0F never arrived
	SkippedOversize int
}

type txnKind int

const (
	kindSimple txnKind = iota // registration, status: 80 00 then 06 0F within T3
	kindPayment
	kindEoD
)

type txn struct {
	kind     txnKind
	acked    bool
	deadline time.Time
	t4       time.Duration
	info     *StatusInfo
	statuses []IntermediateStatus
	aborted  bool
	abortRq  bool
	abortCd  byte
	driving  bool
	skipBase int
}

// Client speaks ZVT as the ECR over a Conn. One transaction at a time.
type Client struct {
	conn  Conn
	cfg   Config
	clk   Clock
	dec   *Decoder
	queue []APDU
	buf   [2048]byte
	wmu   sync.Mutex
	mu    sync.Mutex
	cur   *txn
	stale bool // a transaction ended without its final PT message: late bytes may poison the next one
}

func NewClient(conn Conn, cfg Config) *Client {
	c := &Client{conn: conn, cfg: cfg, clk: cfg.Clock}
	if c.clk == nil {
		c.clk = realClock{}
	}
	if c.cfg.T3 <= 0 {
		c.cfg.T3 = 5 * time.Second
	}
	if c.cfg.T4 <= 0 {
		c.cfg.T4 = 180 * time.Second
	}
	c.dec = NewDecoder(cfg.MaxData)
	return c
}

// Pending reports a transaction accepted by the terminal and not yet resolved.
func (c *Client) Pending() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur != nil
}

func (c *Client) send(a APDU) error {
	b, err := a.Marshal()
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.conn.Write(b)
}

func (c *Client) next(ctx context.Context, deadline time.Time) (APDU, error) {
	lastTried := false
	for {
		if len(c.queue) > 0 {
			a := c.queue[0]
			c.queue = c.queue[1:]
			return a, nil
		}
		if err := ctx.Err(); err != nil {
			return APDU{}, err
		}
		rem := deadline.Sub(c.clk.Now())
		if rem <= 0 {
			// One last short read: a reply already waiting in the socket
			// must not be thrown away as a timeout.
			if lastTried {
				return APDU{}, ErrTimeout
			}
			lastTried = true
			rem = time.Millisecond
		}
		slice := min(rem, pollSlice)
		if d, ok := ctx.Deadline(); ok {
			slice = max(min(slice, time.Until(d)), time.Millisecond)
		}
		n, err := c.conn.Read(c.buf[:], slice)
		if n > 0 {
			c.queue = append(c.queue, c.dec.Feed(c.buf[:n])...)
			continue
		}
		if err != nil && !errors.Is(err, ErrTimeout) {
			return APDU{}, err
		}
	}
}

// Register sends 06 00. Failure is non-fatal to the caller by design
// (registration is optional, PA00P015 section 2.1).
func (c *Client) Register(ctx context.Context, intermediate bool) error {
	var cfg byte // no print bits: the PT prints its own receipts
	if intermediate {
		cfg |= RegIntermediateStatus
	}
	a, err := BuildRegistration(RegistrationOpts{Password: c.cfg.Password, Config: cfg, Currency: c.cfg.Currency})
	if err != nil {
		return err
	}
	_, err = c.run(ctx, a, kindSimple)
	return err
}

// Status sends 05 01 and succeeds if the terminal acknowledges and completes.
func (c *Client) Status(ctx context.Context) error {
	_, err := c.run(ctx, BuildStatusEnquiry(), kindSimple)
	return err
}

// Authorise sends 06 01. On ErrOutcomeUnknown the transaction stays pending
// when the connection is still usable; call Await to keep reading it.
func (c *Client) Authorise(ctx context.Context, o AuthOpts) (*Result, error) {
	if o.Currency == 0 {
		o.Currency = c.cfg.Currency
	}
	a, err := BuildAuthorisation(o)
	if err != nil {
		return nil, err
	}
	return c.run(ctx, a, kindPayment)
}

// Reverse sends 06 30.
func (c *Client) Reverse(ctx context.Context, o ReversalOpts) (*Result, error) {
	o.Password = c.cfg.Password
	a, err := BuildReversal(o)
	if err != nil {
		return nil, err
	}
	return c.run(ctx, a, kindPayment)
}

// Refund sends 06 31.
func (c *Client) Refund(ctx context.Context, amount int64) (*Result, error) {
	a, err := BuildRefund(RefundOpts{Password: c.cfg.Password, Amount: amount, Currency: c.cfg.Currency})
	if err != nil {
		return nil, err
	}
	return c.run(ctx, a, kindPayment)
}

// EndOfDay sends 06 50 and returns the terminal's per-brand report. A
// terminal abort is an *AbortError; no partial brand data is returned as
// success.
func (c *Client) EndOfDay(ctx context.Context) (*EoDReport, error) {
	return c.report(ctx, BuildEndOfDay)
}

// TurnoverTotals sends 06 10 (totals without closing the batch).
func (c *Client) TurnoverTotals(ctx context.Context) (*EoDReport, error) {
	return c.report(ctx, BuildTurnoverTotals)
}

func (c *Client) report(ctx context.Context, build func(string) (APDU, error)) (*EoDReport, error) {
	a, err := build(c.cfg.Password)
	if err != nil {
		return nil, err
	}
	res, err := c.run(ctx, a, kindEoD)
	if err != nil {
		return nil, err
	}
	if res.Aborted {
		return nil, &AbortError{Code: res.AbortCode}
	}
	si := res.Info
	rep := &EoDReport{ResultCode: si.ResultCode, Total: si.Amount, Brands: si.Brands, Trace: si.Trace,
		Time: si.Time, Date: si.Date, Partial: si.Unparsed}
	if si.ResultCode != 0 {
		return nil, &AbortError{Code: si.ResultCode}
	}
	return rep, nil
}

// Abort sends 06 B0. It returns once written: the outcome is whatever the
// pending transaction then reports. UNVERIFIED: terminals may ignore it.
func (c *Client) Abort() error {
	c.mu.Lock()
	if c.cur == nil {
		c.mu.Unlock()
		return ErrNoPending // never send 06 B0 outside a transaction: its answer would poison the next one
	}
	c.cur.abortRq = true
	c.mu.Unlock()
	return c.send(BuildAbort())
}

func (c *Client) abortRequested(t *txn) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return t.abortRq
}

// Await keeps reading a transaction left pending by ErrOutcomeUnknown.
func (c *Client) Await(ctx context.Context) (*Result, error) {
	c.mu.Lock()
	t := c.cur
	if t == nil {
		c.mu.Unlock()
		return nil, ErrNoPending
	}
	if t.driving {
		c.mu.Unlock()
		return nil, ErrBusy
	}
	t.driving = true
	c.mu.Unlock()
	// Fresh wait window for the resumed read.
	if t.acked && t.kind != kindSimple {
		t.deadline = c.clk.Now().Add(t.t4)
	} else {
		t.deadline = c.clk.Now().Add(c.cfg.T3)
	}
	return c.drive(ctx, t)
}

func (c *Client) run(ctx context.Context, a APDU, kind txnKind) (*Result, error) {
	c.mu.Lock()
	if c.cur != nil {
		c.mu.Unlock()
		return nil, ErrBusy
	}
	if c.stale {
		c.mu.Unlock()
		return nil, ErrStaleConn
	}
	t := &txn{kind: kind, t4: c.cfg.T4, driving: true, skipBase: c.dec.Skipped()}
	c.cur = t
	c.mu.Unlock()
	if err := c.send(a); err != nil {
		c.finish()
		c.markStale()
		return nil, err
	}
	t.deadline = c.clk.Now().Add(c.cfg.T3)
	return c.drive(ctx, t)
}

func (c *Client) finish() {
	c.mu.Lock()
	c.cur = nil
	c.mu.Unlock()
}

func (c *Client) markStale() {
	c.mu.Lock()
	c.stale = true
	c.mu.Unlock()
}

func (c *Client) unknown(t *txn, cause error, keep bool) (*Result, error) {
	if !keep {
		c.finish()
		c.markStale()
	} else {
		c.mu.Lock()
		t.driving = false
		c.mu.Unlock()
	}
	return nil, fmt.Errorf("%w: %w", ErrOutcomeUnknown, cause)
}

func (c *Client) drive(ctx context.Context, t *txn) (*Result, error) {
	for {
		f, err := c.next(ctx, t.deadline)
		if err != nil {
			return c.readFailed(ctx, t, err)
		}
		done, err := c.step(t, f)
		if err != nil {
			c.finish()
			if errors.Is(err, ErrOutcomeUnknown) {
				c.markStale()
			}
			return nil, err
		}
		if done {
			c.finish()
			return c.result(t, false)
		}
	}
}

// readFailed maps a read error to the right answer for the transaction state.
// Every path that ends without the terminal's final message marks the
// connection stale: the caller must close it and dial again, because a late
// reply would otherwise be read as the answer to the next command.
func (c *Client) readFailed(ctx context.Context, t *txn, err error) (*Result, error) {
	ctxDone := ctx.Err() != nil
	abortRq := c.abortRequested(t)
	switch {
	case !t.acked && ctxDone:
		// The command was written; the terminal may have accepted it.
		return c.unknown(t, ctx.Err(), true)
	case !t.acked && abortRq:
		return c.unknown(t, fmt.Errorf("no acknowledgement after abort request: %w", err), false)
	case !t.acked && t.kind != kindSimple && !errors.Is(err, ErrTimeout):
		// The command was written and the link died before any acknowledgement:
		// the terminal may have read it and started the transaction. Only a
		// clean T3 silence is evidence that nothing was accepted.
		return c.unknown(t, fmt.Errorf("link lost before the acknowledgement: %w", err), false)
	case !t.acked:
		c.finish()
		c.markStale()
		if errors.Is(err, ErrTimeout) {
			return nil, ErrNoAck
		}
		return nil, err
	case t.kind == kindSimple:
		c.finish()
		c.markStale()
		return nil, fmt.Errorf("%w: %w", ErrNoCompletion, err)
	case t.info != nil && t.info.HasResult:
		// 04 0F is the decision data; only the completion was lost.
		c.finish()
		c.markStale()
		return c.result(t, true)
	case ctxDone:
		// Gate expired: keep the handle so Await can resume this transaction.
		return c.unknown(t, ctx.Err(), true)
	case errors.Is(err, ErrTimeout):
		return c.unknown(t, errors.New("T4 expired without 04 0F"), false)
	default:
		return c.unknown(t, err, false)
	}
}

// step handles one PT frame. done = the final frame was seen.
func (c *Client) step(t *txn, f APDU) (done bool, err error) {
	now := c.clk.Now()
	switch {
	case f.Class == 0x80 || f.Class == 0x84:
		if f.IsNegative() {
			switch {
			case c.abortRequested(t):
				// Ambiguous: refusal of the abort or of the command. Keep
				// waiting; the transaction's own messages decide.
				return false, nil
			case t.acked:
				return false, fmt.Errorf("%w: 84 %02X after the terminal accepted the command", ErrOutcomeUnknown, f.Instr)
			}
			return false, &NegativeError{Code: f.Instr}
		}
		if !t.acked {
			t.acked = true
			if t.kind == kindSimple {
				t.deadline = now.Add(c.cfg.T3)
			} else {
				t.deadline = now.Add(t.t4)
			}
		}
		return false, nil
	case f.Class == 0x04 && f.Instr == 0xFF:
		st, derr := DecodeIntermediate(f.Data)
		if derr == nil {
			t.statuses = append(t.statuses, st)
			if st.T4Minutes > 0 {
				t.t4 = time.Duration(st.T4Minutes) * time.Minute
			}
		}
		t.acked = true
		t.deadline = now.Add(t.t4)
		return false, c.ackPT(t)
	case f.Class == 0x04 && f.Instr == 0x0F:
		si, derr := DecodeStatusInfo(f.Data)
		if derr != nil {
			return false, fmt.Errorf("%w: %v", ErrOutcomeUnknown, derr)
		}
		t.acked, t.info = true, si
		t.deadline = now.Add(c.cfg.T3) // only the completion is left to wait for
		return false, c.ackPT(t)
	case f.Class == 0x06 && f.Instr == 0x0F:
		t.acked = true
		c.ackFinal()
		return true, nil
	case f.Class == 0x06 && f.Instr == 0x1E:
		t.acked, t.aborted = true, true
		if len(f.Data) > 0 {
			t.abortCd = f.Data[0]
		}
		c.ackFinal()
		return true, nil
	default:
		// Print lines, text blocks and anything else the PT sends inside the
		// sequence: acknowledge, keep the connection alive, ignore content.
		t.acked = true
		t.deadline = now.Add(t.t4)
		return false, c.ackPT(t)
	}
}

func (c *Client) ackPT(t *txn) error {
	if err := c.send(Ack()); err != nil {
		return fmt.Errorf("%w: ack write failed: %v", ErrOutcomeUnknown, err)
	}
	return nil
}

// ackFinal acknowledges the PT's completion (06 0F) or abort (06 1E): every
// PT message is acknowledged with 80 00 00 (design FR-4). The outcome is
// already decided by then, so a failed write does not change it; it only
// marks the connection unusable for a further command.
func (c *Client) ackFinal() {
	if err := c.send(Ack()); err != nil {
		c.markStale()
	}
}

func (c *Client) result(t *txn, noCompletion bool) (*Result, error) {
	r := &Result{Info: t.info, Statuses: t.statuses, Aborted: t.aborted, AbortCode: t.abortCd,
		AbortRequested: c.abortRequested(t), NoCompletion: noCompletion, SkippedOversize: c.dec.Skipped() - t.skipBase}
	if t.kind == kindSimple {
		return r, nil
	}
	switch {
	case t.aborted:
		// terminal-side cancel or error: declined, nothing charged
	case t.info == nil || !t.info.HasResult:
		return nil, fmt.Errorf("%w: completion without a result code", ErrOutcomeUnknown)
	default:
		r.Approved = t.info.ResultCode == 0 && t.kind == kindPayment
	}
	return r, nil
}

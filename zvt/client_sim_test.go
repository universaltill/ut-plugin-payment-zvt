package zvt_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt/tcpconn"
)

const (
	testPAN = "4111111111111111"
	pw      = "123456"
)

type logBuf struct {
	mu    sync.Mutex
	lines []string
}

func (l *logBuf) add(dir string, f []byte) {
	l.mu.Lock()
	l.lines = append(l.lines, fmt.Sprintf("%s % X", dir, f))
	l.mu.Unlock()
}

func (l *logBuf) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// start runs a simulated terminal on loopback and returns it with a dialer.
func start(t *testing.T, cfg sim.Config) (*sim.Terminal, *logBuf, func(zvt.Config) *zvt.Client) {
	t.Helper()
	lg := &logBuf{}
	cfg.Log = lg.add
	term := sim.New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go term.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	var conns []zvt.Conn
	t.Cleanup(func() {
		for _, c := range conns {
			c.Close()
		}
	})
	dial := func(c zvt.Config) *zvt.Client {
		conn, err := tcpconn.Dial(ln.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, conn)
		if c.Password == "" {
			c.Password = pw
		}
		return zvt.NewClient(conn, c)
	}
	return term, lg, dial
}

func bg() context.Context { return context.Background() }

func TestApprovedAgainstSimulator(t *testing.T) {
	term, lg, dial := start(t, sim.Config{Outcome: sim.Approved})
	c := dial(zvt.Config{Currency: 978})
	if err := c.Register(bg(), true, false); err != nil {
		t.Fatal(err)
	}
	res, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1999})
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"approved", res.Approved, true},
		{"amount", res.Info.Amount, int64(1999)},
		{"terminal id", res.Info.TerminalID, "12345678"},
		{"receipt (sim starts at 100, first sale 101)", res.Info.Receipt, int64(101)},
		{"trace", res.Info.Trace, int64(41)},
		{"last4", res.Info.PANLast4, "1111"},
		{"currency", res.Info.Currency, int64(978)},
		{"status slugs", fmt.Sprint(slugs(res)), "[insert_card waiting_host]"},
		{"sim open count", func() int { n, _ := term.OpenTotal(); return n }(), 1},
	}
	for _, ck := range checks {
		if ck.got != ck.want {
			t.Errorf("%s = %v, want %v", ck.name, ck.got, ck.want)
		}
	}
	// AC-2.4 / FR-4: every PT message is acked with 80 00 00, the completion
	// 06 0F included (ackFinal): register's 06 0F (1) + authorise's 2 x 04 FF,
	// 04 0F and 06 0F (4) = 5. The sim logs each ack from its own reader
	// goroutine, so wait for the full count; stopping at the first >= 3 made
	// the observed count (3, 4 or 5) depend on scheduling.
	const wantAcks = 5
	acks := 0
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		acks = 0
		for _, l := range lg.all() {
			if l == "ECR->PT 80 00 00" {
				acks++
			}
		}
		if acks >= wantAcks {
			break
		}
	}
	if acks != wantAcks {
		t.Errorf("ECR acks = %d, want %d; log: %v", acks, wantAcks, lg.all())
	}
}

func slugs(r *zvt.Result) []string {
	var s []string
	for _, x := range r.Statuses {
		s = append(s, x.Slug)
	}
	return s
}

func TestScenarioTable(t *testing.T) {
	cases := []struct {
		name     string
		outcome  sim.Outcome
		amount   int64
		opts     func(*zvt.AuthOpts)
		wantAppr bool
		wantAmt  int64
		check    func(t *testing.T, r *zvt.Result)
	}{
		{name: "approved", outcome: sim.Approved, amount: 1000, wantAppr: true, wantAmt: 1000},
		{name: "declined: terminal result code 6F, no error", outcome: sim.Declined, amount: 1000, check: func(t *testing.T, r *zvt.Result) {
			if r.Info.ResultCode != 0x6F || r.Aborted {
				t.Errorf("result code = %02X aborted=%v", r.Info.ResultCode, r.Aborted)
			}
		}},
		{name: "abort on the PT (06 1E 6C)", outcome: sim.Abort, amount: 1000, check: func(t *testing.T, r *zvt.Result) {
			if !r.Aborted || r.AbortCode != 0x6C || r.Info != nil {
				t.Errorf("aborted=%v code=%02X info=%v", r.Aborted, r.AbortCode, r.Info)
			}
		}},
		{name: "partial approval when 1F70 sent: half of 1000", outcome: sim.Partial, amount: 1000,
			opts: func(o *zvt.AuthOpts) { o.PartialApproval = true }, wantAppr: true, wantAmt: 500},
		{name: "partial scripted but 1F70 not sent: full amount", outcome: sim.Partial, amount: 1000, wantAppr: true, wantAmt: 1000},
		{name: "tip 100 on top of 1000", outcome: sim.Tip, amount: 1000, wantAppr: true, wantAmt: 1100, check: func(t *testing.T, r *zvt.Result) {
			if !r.Info.HasTip || r.Info.Tip != 100 || !r.Info.Tippable {
				t.Errorf("tip=%d has=%v tippable=%v", r.Info.Tip, r.Info.HasTip, r.Info.Tippable)
			}
		}},
		{name: "amount rule .13 declines", outcome: sim.Auto, amount: 1013, check: func(t *testing.T, r *zvt.Result) {
			if r.Approved {
				t.Error("approved")
			}
		}},
		{name: "amount rule .55 tips", outcome: sim.Auto, amount: 1055, wantAppr: true, wantAmt: 1155},
		{name: "amount rule other approves", outcome: sim.Auto, amount: 1001, wantAppr: true, wantAmt: 1001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, dial := start(t, sim.Config{Outcome: tc.outcome})
			c := dial(zvt.Config{})
			o := zvt.AuthOpts{Amount: tc.amount}
			if tc.opts != nil {
				tc.opts(&o)
			}
			r, err := c.Authorise(bg(), o)
			if err != nil {
				t.Fatal(err)
			}
			if r.Approved != tc.wantAppr {
				t.Errorf("approved = %v, want %v", r.Approved, tc.wantAppr)
			}
			if tc.wantAppr && r.Info.Amount != tc.wantAmt {
				t.Errorf("approved amount = %d, want %d", r.Info.Amount, tc.wantAmt)
			}
			if tc.check != nil {
				tc.check(t, r)
			}
		})
	}
}

func TestOfflineSocketClosedBeforeAck(t *testing.T) {
	_, _, dial := start(t, sim.Config{Outcome: sim.Offline})
	c := dial(zvt.Config{})
	_, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	// The command was written; a link that dies before the acknowledgement does
	// not prove the terminal ignored it, so it is unknown (review 2026-11-30),
	// and the connection is stale.
	if !errors.Is(err, zvt.ErrOutcomeUnknown) || !errors.Is(err, io.EOF) || c.Pending() {
		t.Fatalf("err = %v pending=%v, want outcome unknown wrapping EOF", err, c.Pending())
	}
}

func TestNoAckWithinT3(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(io.Discard, c) }() // accepts, never answers
		}
	}()
	conn, err := tcpconn.Dial(ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c := zvt.NewClient(conn, zvt.Config{Password: pw, T3: 150 * time.Millisecond})
	_, err = c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	if !errors.Is(err, zvt.ErrNoAck) || !errors.Is(err, zvt.ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrNoAck inside ErrOutcomeUnknown", err)
	}
	// a command that moves no money: plain silence
	conn2, err := tcpconn.Dial(ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Close()
	c = zvt.NewClient(conn2, zvt.Config{Password: pw, T3: 150 * time.Millisecond})
	if err := c.Register(bg(), false, false); !errors.Is(err, zvt.ErrNoAck) || errors.Is(err, zvt.ErrOutcomeUnknown) {
		t.Fatalf("registration: %v, want a plain ErrNoAck", err)
	}
}

func TestTimeoutIsOutcomeUnknownNeverDecline(t *testing.T) {
	term, _, dial := start(t, sim.Config{Outcome: sim.Timeout})
	c := dial(zvt.Config{T4: 200 * time.Millisecond})
	res, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	if !errors.Is(err, zvt.ErrOutcomeUnknown) || res != nil {
		t.Fatalf("res=%v err=%v, want ErrOutcomeUnknown", res, err)
	}
	if n, _ := term.OpenTotal(); n != 0 {
		t.Errorf("sim booked %d sales", n)
	}
}

func TestGateExpiryKeepsHandleAndResumeDoesNotDoubleCharge(t *testing.T) {
	// Terminal answers after 300 ms; the gate (ctx) is 100 ms. Stands in for
	// "terminal answers after 40 s, gate is 24 s" without sleeping that long.
	term, _, dial := start(t, sim.Config{Outcome: sim.Approved, Delay: 300 * time.Millisecond})
	c := dial(zvt.Config{})
	ctx, cancel := context.WithTimeout(bg(), 100*time.Millisecond)
	defer cancel()
	_, err := c.Authorise(ctx, zvt.AuthOpts{Amount: 2500})
	if !errors.Is(err, zvt.ErrOutcomeUnknown) {
		t.Fatalf("err = %v, want ErrOutcomeUnknown", err)
	}
	if !c.Pending() {
		t.Fatal("handle not kept pending after gate expiry")
	}
	if _, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 2500}); !errors.Is(err, zvt.ErrBusy) {
		t.Fatalf("second authorise while pending: %v, want ErrBusy (never double-charge)", err)
	}
	res, err := c.Await(bg())
	if err != nil || !res.Approved || res.Info.Amount != 2500 {
		t.Fatalf("resume: %+v %v", res, err)
	}
	if term.AuthRequests() != 1 {
		t.Errorf("auth requests = %d, want exactly 1", term.AuthRequests())
	}
	if n, a := term.OpenTotal(); n != 1 || a != 2500 {
		t.Errorf("sim open = %d sales %d, want 1 / 2500", n, a)
	}
	if _, err := c.Await(bg()); !errors.Is(err, zvt.ErrNoPending) {
		t.Errorf("Await after resolution: %v", err)
	}
}

func TestLastTransaction(t *testing.T) {
	term, _, dial := start(t, sim.Config{Outcome: sim.Approved})
	if si, err := dial(zvt.Config{}).LastTransaction(bg()); err != nil || si != nil {
		t.Fatalf("empty terminal: %+v %v", si, err)
	}
	c := dial(zvt.Config{})
	r, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	if err != nil {
		t.Fatal(err)
	}
	si, err := c.LastTransaction(bg())
	if err != nil || si.Receipt != r.Info.Receipt || si.Trace != r.Info.Trace || si.Amount != 1000 || si.OrigTrace != 0 {
		t.Fatalf("%+v %v", si, err)
	}
	if _, err := c.Reverse(bg(), zvt.ReversalOpts{Receipt: r.Info.Receipt}); err != nil {
		t.Fatal(err)
	}
	if si, err = c.LastTransaction(bg()); err != nil || si.OrigTrace != r.Info.Trace {
		t.Fatalf("a reversal names the trace it reversed: %+v %v", si, err)
	}
	if n := term.AuthRequests(); n != 1 {
		t.Fatalf("%d payments", n)
	}
	term.Set(func(c *sim.Config) { c.NoRepeat = true })
	var neg *zvt.NegativeError
	if _, err := c.LastTransaction(bg()); !errors.As(err, &neg) {
		t.Fatalf("refused: %v", err)
	}
}

func TestReceiptsArePrintedHereWhenAsked(t *testing.T) {
	_, _, dial := start(t, sim.Config{Outcome: sim.Approved})
	c := dial(zvt.Config{})
	if err := c.Register(bg(), true, true); err != nil {
		t.Fatal(err)
	}
	r, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	if err != nil || !r.Approved || len(r.Receipts) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if tx := r.Receipts[0].Text() + r.Receipts[1].Text(); !strings.Contains(tx, "HÄNDLERBELEG") || !strings.Contains(tx, "KUNDENBELEG") || strings.Contains(tx, testPAN) {
		t.Fatalf("%s", tx)
	}
}

func TestAbortRequestedDuringSlowTransaction(t *testing.T) {
	run := func(t *testing.T, honour bool, steps int) *zvt.Result {
		_, _, dial := start(t, sim.Config{Outcome: sim.Slow, HonourAbort: honour, SlowSteps: steps, SlowDelay: 20 * time.Millisecond})
		c := dial(zvt.Config{})
		if err := c.Register(bg(), true, false); err != nil {
			t.Fatal(err)
		}
		type out struct {
			r   *zvt.Result
			err error
		}
		ch := make(chan out, 1)
		go func() {
			r, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
			ch <- out{r, err}
		}()
		for !c.Pending() {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(30 * time.Millisecond)
		if err := c.Abort(); err != nil {
			t.Fatal(err)
		}
		o := <-ch
		if o.err != nil {
			t.Fatal(o.err)
		}
		return o.r
	}
	t.Run("honoured: abort reported, never approved", func(t *testing.T) {
		r := run(t, true, 100)
		if !r.Aborted || !r.AbortRequested || r.Approved {
			t.Errorf("%+v", r)
		}
	})
	t.Run("ignored: approved after abort request is surfaced (reversal path)", func(t *testing.T) {
		r := run(t, false, 40)
		if !r.Approved || !r.AbortRequested {
			t.Errorf("%+v", r)
		}
	})
}

func TestReversalAndRefund(t *testing.T) {
	term, _, dial := start(t, sim.Config{Outcome: sim.Approved})
	c := dial(zvt.Config{})
	sale, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1999})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := c.Reverse(bg(), zvt.ReversalOpts{Receipt: sale.Info.Receipt})
	if err != nil || !rev.Approved {
		t.Fatalf("reversal: %+v %v", rev, err)
	}
	if n, a := term.OpenTotal(); n != 0 || a != 0 {
		t.Errorf("open after reversal = %d / %d", n, a)
	}
	again, err := c.Reverse(bg(), zvt.ReversalOpts{Receipt: sale.Info.Receipt})
	if err != nil || again.Approved || !again.Aborted {
		t.Errorf("second reversal of the same receipt must fail: %+v %v", again, err)
	}
	rf, err := c.Refund(bg(), 500)
	if err != nil || !rf.Approved || rf.Info.Amount != 500 {
		t.Fatalf("refund: %+v %v", rf, err)
	}
	if got := term.Refunds(); len(got) != 1 || got[0] != 500 {
		t.Errorf("sim refunds = %v", got)
	}
}

func TestRegistrationAndStatus(t *testing.T) {
	_, _, dial := start(t, sim.Config{})
	if err := dial(zvt.Config{}).Register(bg(), false, false); err != nil {
		t.Errorf("register: %v", err)
	}
	if code, ok, err := dial(zvt.Config{}).Status(bg()); err != nil || !ok || code != 0 {
		t.Errorf("status: %02X %v %v", code, ok, err)
	}
	err := dial(zvt.Config{Password: "654321"}).Register(bg(), false, false)
	var ne *zvt.NegativeError
	if !errors.As(err, &ne) || ne.Code != 0x6C {
		t.Errorf("wrong password: %v, want NegativeError 6C", err)
	}
}

// Reconciliation golden from ut-docs#1011: the terminal's brand split must
// add up to its total: 426.30 + 119.00 + 259.80 + 12.40 = 817.50.
func TestEndOfDayReconciliationGolden(t *testing.T) {
	term, _, dial := start(t, sim.Config{})
	term.Seed(sim.BrandGirocard, 20, 42630)
	term.Seed(sim.BrandMastercard, 6, 11900) // Mastercard row on the pilot receipt; count not on the card (illustrative)
	term.Seed(sim.BrandVisa, 10, 25980)
	term.Seed(sim.BrandRemaining, 2, 1240)
	c := dial(zvt.Config{})
	rep, err := c.EndOfDay(bg())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 81750 {
		t.Errorf("total = %d, want 81750", rep.Total)
	}
	want := []struct {
		b      zvt.Brand
		n, amt int64
	}{
		{zvt.BrandGirocard, 20, 42630},
		{zvt.BrandMastercard, 6, 11900},
		{zvt.BrandVisa, 10, 25980},
		{zvt.BrandRemaining, 2, 1240},
	}
	if len(rep.Split.Brands) != len(want) {
		t.Fatalf("brands = %+v", rep.Split.Brands)
	}
	var sum int64
	for i, w := range want {
		g := rep.Split.Brands[i]
		if g.Brand != w.b || g.Count != w.n || g.Amount != w.amt {
			t.Errorf("row %d = %+v, want %v %d x %d", i, g, w.b, w.n, w.amt)
		}
		sum += g.Amount
	}
	if sum != 81750 || rep.Verify() != nil {
		t.Errorf("sum = %d verify = %v", sum, rep.Verify())
	}
	if rep.Split.ReceiptFrom != 101 || rep.Split.ReceiptTo != 138 {
		t.Errorf("receipt range = %d..%d, want 101..138", rep.Split.ReceiptFrom, rep.Split.ReceiptTo)
	}
	// The batch is closed: a second report is an empty split, not an error.
	rep2, err := c.EndOfDay(bg())
	if err != nil || rep2.Total != 0 || len(rep2.Split.Brands) != 0 || rep2.Verify() != nil {
		t.Errorf("zero-turnover day: %+v %v", rep2, err)
	}
}

func TestTurnoverTotalsDoesNotCloseBatch(t *testing.T) {
	term, _, dial := start(t, sim.Config{})
	term.Seed(sim.BrandVisa, 1, 700)
	c := dial(zvt.Config{})
	r, err := c.TurnoverTotals(bg())
	if err != nil || r.Total != 700 {
		t.Fatalf("%+v %v", r, err)
	}
	if n, _ := term.OpenTotal(); n != 1 {
		t.Errorf("batch closed by 06 10")
	}
}

func TestEndOfDayWrongPasswordIsNegative(t *testing.T) {
	_, _, dial := start(t, sim.Config{})
	_, err := dial(zvt.Config{Password: "000001"}).EndOfDay(bg())
	var ne *zvt.NegativeError
	if !errors.As(err, &ne) {
		t.Errorf("err = %v", err)
	}
}

func TestNoPANInResultsErrorsOrStorageSurface(t *testing.T) {
	_, _, dial := start(t, sim.Config{Outcome: sim.Approved, PAN: testPAN})
	c := dial(zvt.Config{})
	res, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1999})
	if err != nil {
		t.Fatal(err)
	}
	surface := fmt.Sprintf("%+v %#v", res, res.Info)
	ref, err := zvt.BuildTransactionRef(res.Info, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	surface += ref
	if strings.Contains(surface, testPAN) || strings.Contains(surface, "41 11 11 11 11") {
		t.Fatalf("full PAN reachable from the client result: %s", surface)
	}
}

func TestResumeAcrossClients(t *testing.T) {
	term := sim.New(sim.Config{Outcome: sim.Approved, Delay: 700 * time.Millisecond})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go term.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	conn, err := tcpconn.Dial(ln.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	// first client: the gate expires after 300 ms, the terminal has accepted.
	c1 := zvt.NewClient(conn, zvt.Config{Password: pw, Currency: 978})
	ctx, cancel := context.WithTimeout(bg(), 300*time.Millisecond)
	defer cancel()
	_, err = c1.Authorise(ctx, zvt.AuthOpts{Amount: 1000, Currency: 978})
	if !errors.Is(err, zvt.ErrOutcomeUnknown) || !c1.Pending() {
		t.Fatalf("want pending unknown, got %v pending=%v", err, c1.Pending())
	}
	// a fresh client (the next host event) resumes the same socket.
	c2 := zvt.Resume(conn, zvt.Config{Password: pw, Currency: 978}, nil, false)
	res, err := c2.Await(bg())
	if err != nil || !res.Approved {
		t.Fatalf("resume: %v %+v", err, res)
	}
	if n := term.AuthRequests(); n != 1 {
		t.Fatalf("terminal saw %d authorisations, want 1", n)
	}
}

package plugin

// Tests from the independent review of 2026-12-24 (cutTCP, gateKV, truncTCP and
// the two cut-at-every-byte tests are the reviewer's own), with the answers the
// review asks for.

import (
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// cutTCP: the till's 80 00 for the first 04 0F is "written" but never reaches
// the terminal, and the next read on that socket fails at once (a link that
// broke on the till's side). The terminal's end stays open: it sees no FIN.
type cutTCP struct {
	*netTCP
	mu     sync.Mutex
	armed  map[int32]bool
	dead   map[int32]bool
	keep   []net.Conn
	cutOne bool
}

func (c *cutTCP) Read(h int32, buf []byte, timeout time.Duration) (int, error) {
	c.mu.Lock()
	dead := c.dead[h]
	c.mu.Unlock()
	if dead {
		return 0, &HostError{"tcp_read", CodeInternal}
	}
	n, err := c.netTCP.Read(h, buf, timeout)
	if n >= 2 && buf[0] == 0x04 && buf[1] == 0x0F {
		c.mu.Lock()
		if !c.cutOne {
			c.armed[h] = true
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *cutTCP) Write(h int32, p []byte) error {
	c.mu.Lock()
	if c.armed[h] && len(p) == 3 && p[0] == 0x80 {
		c.armed[h], c.dead[h], c.cutOne = false, true, true
		c.mu.Unlock()
		return nil // the host took the bytes; they never arrive
	}
	c.mu.Unlock()
	return c.netTCP.Write(h, p)
}

func (c *cutTCP) Close(h int32) {
	c.mu.Lock()
	dead := c.dead[h]
	c.mu.Unlock()
	if dead { // keep the terminal's end open: no FIN reaches it
		c.netTCP.mu.Lock()
		c.keep = append(c.keep, c.netTCP.conns[h])
		delete(c.netTCP.conns, h)
		c.netTCP.mu.Unlock()
		return
	}
	c.netTCP.Close(h)
}

// H1. The acknowledgement of an approval is lost and the link breaks on the
// till's side. The terminal waits for it (T3, 5 s) and then reverses (2.2.8). By
// default the plugin does not ask the terminal at all: the answer stays unknown.
func TestALostAcknowledgementStaysUnknown(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, AutoReverse: true, AckWait: 1200 * time.Millisecond})
	ct := &cutTCP{netTCP: r.tcp, armed: map[int32]bool{}, dead: map[int32]bool{}}
	r.host.TCP = ct
	r.host.Gate, r.host.Margin = 4*time.Second, 600*time.Millisecond
	r.host.AckGrace = time.Nanosecond // only the setting keeps the terminal from being asked
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	time.Sleep(1600 * time.Millisecond)
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if a, b := r.terms[0].Count(0x06, 0x20), r.terms[0].Count(0x05, 0x01); a+b != 0 {
		t.Fatalf("asked the terminal: 06 20 x%d, 05 01 x%d", a, b)
	}
}

// With deciding from the last transaction on (tests only), the terminal is asked only once its wait
// for our acknowledgement is surely over.
func TestSettlingWaitsUntilTheTerminalCanNoLongerReverse(t *testing.T) {
	for _, reverses := range []bool{true, false} {
		r := newRig(t, sim.Config{Outcome: sim.Approved, AutoReverse: reverses, AckWait: 1200 * time.Millisecond})
		r.host.SettleByLast = true
		r.host.AckGrace = 2 * time.Second
		ct := &cutTCP{netTCP: r.tcp, armed: map[int32]bool{}, dead: map[int32]bool{}}
		r.host.TCP = ct
		r.host.Gate, r.host.Margin = 4*time.Second, 600*time.Millisecond
		wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
		if n := r.terms[0].Count(0x06, 0x20); n != 0 {
			t.Fatalf("asked inside the terminal's wait (%d)", n)
		}
		time.Sleep(2200 * time.Millisecond)
		a := r.authorize("s1", 1000)
		if reverses {
			wantDecline(t, a, "payment_failed")
		} else {
			wantApproved(t, a)
		}
	}
}

// gateKV lets a test order the storage calls of two events.
type gateKV struct {
	KV
	onGet func(key string, n int)
	mu    sync.Mutex
	gets  map[string]int
}

func (g *gateKV) Get(key string) (string, error) {
	v, err := g.KV.Get(key)
	g.mu.Lock()
	g.gets[key]++
	n := g.gets[key]
	g.mu.Unlock()
	if g.onGet != nil {
		g.onGet(key, n)
	}
	return v, err
}

// M1. Two events with the same request id reserve the terminal in the same
// instant: read, read, write, read back, write, read back.
//
// The order of the writes depends on the scheduler, so it runs fifty times.
func TestTwoCallsOfOneRequestChargeOnce(t *testing.T) {
	for i := 0; i < 50; i++ {
		t.Run(fmt.Sprint(i), twoCallsChargeOnce)
	}
}

func twoCallsChargeOnce(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.host.Gate, r.host.Margin = 5*time.Second, 600*time.Millisecond
	aRead, bLeased, aLeased := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var onceA, onceA2, onceB, onceB2 sync.Once
	ka := &gateKV{KV: r.kv, gets: map[string]int{}}
	kb := &gateKV{KV: r.kv, gets: map[string]int{}}
	leaseGetsA, leaseGetsB := 0, 0
	ka.onGet = func(key string, n int) {
		if key != "lease.1" {
			return
		}
		leaseGetsA++
		switch leaseGetsA {
		case 1: // free. Wait until B holds the lease.
			onceA.Do(func() { close(aRead); wait(t, bLeased) })
		case 2: // read back of A's own write
			onceA2.Do(func() { close(aLeased) })
		}
	}
	afterLeaseB := false
	kb.onGet = func(key string, n int) {
		if key == "lease.1" {
			leaseGetsB++
			if leaseGetsB == 2 {
				onceB.Do(func() { afterLeaseB = true; close(bLeased) })
			}
			return
		}
		if afterLeaseB && key == attemptsKey(1, "s1") {
			onceB2.Do(func() { wait(t, aLeased) })
		}
	}
	raw, _ := json.Marshal(map[string]any{"id": "s1", "type": "payment.zvt.authorize", "payload": map[string]any{"amount": 1000, "currency": "eur"}})
	ha, hb := r.host, r.host
	ha.KV, hb.KV = ka, kb
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); Handle(ha, raw) }()
	wait(t, aRead)
	go func() { defer wg.Done(); Handle(hb, raw) }()
	wg.Wait()
	if n := r.terms[0].AuthRequests(); n > 1 {
		t.Fatalf("one request id, %d payment commands on the terminal", n)
	}
	// The sale was booked once: a repeat says approved, or, when the losing call's
	// first write fell between the winner's read and write of the same record
	// (no compare-and-set in storage), unknown. Never declined, never sent again.
	if n, _ := r.terms[0].OpenTotal(); n == 1 {
		if a := r.authorize("s1", 1000); a.str("outcome") != "approved" && a.str("decline_code") != "outcome_unknown" {
			t.Fatalf("the sale was booked, a repeat says %s\n%s", a.Raw, r.logText())
		}
		if n := r.terms[0].AuthRequests(); n != 1 {
			t.Fatalf("a repeat was sent again (%d)", n)
		}
	}
}

// M2. Records are kept by age. 40 later sales do not make the till forget one.
func TestAnApprovedPaymentIsRememberedForADay(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	first := r.authorize("first", 1000)
	wantApproved(t, first)
	for i := 0; i < 60; i++ {
		wantApproved(t, r.authorize(fmt.Sprintf("later-%d", i), 500))
	}
	before := r.terms[0].AuthRequests()
	wantStatus(t, r.status("first", 1000), "approved", "")
	a := r.authorize("first", 1000)
	wantApproved(t, a)
	if n := r.terms[0].AuthRequests(); n != before || a.str("transaction_ref") != first.str("transaction_ref") {
		t.Fatalf("the repeat put a new payment on the terminal (%d -> %d): %s", before, n, a.Raw)
	}
}

// M4. An event that died keeps the terminal only briefly; a clock set back
// does not keep it at all; a manager can free it.
func TestAStoppedEventFreesTheTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	base := time.Unix(1_800_000_000, 0)
	now := base
	r.host.Now = func() time.Time { return now }
	if _, why := r.host.take(1, "crashed", base.Add(285*time.Second)); why != "" {
		t.Fatal(why)
	}
	for after, busy := range map[time.Duration]bool{5 * time.Second: true, leaseStale + time.Second: false} {
		now = base.Add(after)
		if _, on := r.host.running(1); on != busy {
			t.Errorf("%v after the crash: reserved=%v", after, on)
		}
	}
	// The clock was set back (round 2, M7): wall time cannot tell, so the
	// reservation holds until its renewal count stood still for leaseStale.
	now = base.Add(-time.Hour)
	if _, on := r.host.running(1); !on {
		t.Error("a clock set back ended the reservation at once")
	}
	now = base.Add(-time.Hour + leaseStale + time.Second)
	if _, on := r.host.running(1); on {
		t.Error("a reservation nobody renews held on after a clock step back")
	}
	// A manager cannot free a reservation that is renewed (round 2, M6); one
	// whose renewals stopped ends by itself.
	now = base
	if err := r.host.put(leaseKey(1), nil); err != nil {
		t.Fatal(err)
	}
	if _, why := r.host.take(1, "again", base.Add(285*time.Second)); why != "" {
		t.Fatal(why)
	}
	now = base.Add(2 * time.Second)
	a := r.call("payment.zvt.readers", "m", map[string]any{"op": "release", "readers": []string{"terminal1"}})
	if _, on := r.host.running(1); !on || a.Exit != 0 {
		t.Fatalf("a manager freed a renewed reservation: %s", a.Raw)
	}
	now = base.Add(leaseStale + time.Second)
	a = r.call("payment.zvt.readers", "m", map[string]any{"op": "release", "readers": []string{"terminal1"}})
	if _, on := r.host.running(1); on || a.Exit != 0 {
		t.Fatalf("the terminal stayed reserved: %s", a.Raw)
	}
}

// A payment that runs long keeps its reservation: it shows that it is alive.
func TestARunningPaymentKeepsTheTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 2 * time.Second})
	r.fast() // 120 s on the plugin's clock, longer than leaseStale
	done := make(chan answer, 1)
	go func() { done <- r.pay("s1", 1000, 285) }()
	time.Sleep(1500 * time.Millisecond)
	wantDecline(t, r.pay("s2", 700, 285), "terminal_busy")
	wantApproved(t, <-done)
}

// truncTCP delivers only the first limit bytes the terminal sends after the
// payment command, then the link is dead (both ends see it).
type truncTCP struct {
	*netTCP
	mu      sync.Mutex
	h       int32
	on      bool
	got     int
	limit   int
	total   int // bytes seen when limit is -1 (measuring)
	stopped bool
}

func (c *truncTCP) Write(h int32, p []byte) error {
	c.mu.Lock()
	if !c.on && len(p) >= 2 && p[0] == 0x06 && (p[1] == 0x01 || p[1] == 0x31 || p[1] == 0x30) {
		c.on, c.h = true, h
	}
	dead := c.stopped && h == c.h
	c.mu.Unlock()
	if dead {
		return &HostError{"tcp_write", CodeInternal}
	}
	return c.netTCP.Write(h, p)
}

func (c *truncTCP) Read(h int32, buf []byte, timeout time.Duration) (int, error) {
	c.mu.Lock()
	mine := c.on && h == c.h
	if mine && c.limit >= 0 {
		if c.got >= c.limit {
			c.stopped = true
			c.mu.Unlock()
			if cn := c.netTCP.get(h); cn != nil {
				_ = cn.Close()
			}
			return 0, &HostError{"tcp_read", CodeInternal}
		}
		if rem := c.limit - c.got; len(buf) > rem {
			buf = buf[:rem]
		}
	}
	c.mu.Unlock()
	n, err := c.netTCP.Read(h, buf, timeout)
	if mine && n > 0 {
		c.mu.Lock()
		c.got += n
		c.total += n
		c.mu.Unlock()
	}
	return n, err
}

// The link dies after every possible number of bytes of the terminal's
// answer to a payment. Whatever the till then says must agree with the terminal.
func TestCutAtEveryByteOfThePayment(t *testing.T) {
	if testing.Short() {
		t.Skip("about a minute")
	}
	frees := map[string]bool{"declined": true, "card_declined": true, "cancelled": true, "cancelled_on_terminal": true, "payment_failed": true, "reader_timeout": true,
		"terminal_busy": true, "terminal_unreachable": true, "no_reply": true, "printer_not_ready": true, "registration_failed": true}
	// measure the length of the full answer
	m := newRig(t, sim.Config{Outcome: sim.Approved})
	mt := &truncTCP{netTCP: m.tcp, limit: -1}
	m.host.TCP = mt
	wantApproved(t, m.authorize("s1", 1000))
	full := mt.total
	t.Logf("full answer of the terminal: %d bytes", full)
	bad := 0
	tally := map[string]int{}
	for _, auto := range []bool{true, false} {
		for n := 0; n <= full; n++ {
			r := newRig(t, sim.Config{Outcome: sim.Approved, AutoReverse: auto, AckWait: 150 * time.Millisecond})
			r.host.Gate, r.host.Margin = 3*time.Second, 600*time.Millisecond
			tt := &truncTCP{netTCP: r.tcp, limit: n}
			r.host.TCP = tt
			a := r.authorize("s1", 1000)
			time.Sleep(220 * time.Millisecond) // the terminal's own wait for the acknowledgement
			b := r.authorize("s1", 1000)
			paid := false
			for _, s := range r.terms[0].Sales() {
				if !s.Reversed {
					paid = true
				}
			}
			for i, x := range []answer{a, b} {
				code := x.str("decline_code")
				key := fmt.Sprintf("auto-reverse=%v try%d paid=%v -> %s%s", auto, i+1, paid, x.str("outcome"), map[bool]string{true: "/" + code, false: ""}[code != ""])
				tally[key]++
				if x.Exit == 0 && !paid {
					bad++
					t.Errorf("cut after %d bytes (auto-reverse %v), try %d: till APPROVED, terminal holds no payment: %s", n, auto, i+1, x.Raw)
				}
				if x.Exit != 0 && frees[code] && paid {
					bad++
					t.Errorf("cut after %d bytes (auto-reverse %v), try %d: till says %s, terminal TOOK the money", n, auto, i+1, code)
				}
			}
			if k := r.terms[0].AuthRequests(); k != 1 {
				bad++
				t.Errorf("cut after %d bytes: %d payment commands", n, k)
			}
		}
	}
	for k, v := range tally {
		t.Logf("%4d x %s", v, k)
	}
}

// The same for a refund (06 31) and a reversal (06 30).
func TestCutAtEveryByteOfARefund(t *testing.T) {
	if testing.Short() {
		t.Skip("about half a minute")
	}
	for _, reversal := range []bool{false, true} {
		instr := byte(0x31)
		if reversal {
			instr = 0x30
		}
		tally := map[string]int{}
		for _, auto := range []bool{true, false} {
			for n := 0; n <= 64; n++ {
				r := newRig(t, sim.Config{Outcome: sim.Approved, AutoReverse: auto, AckWait: 150 * time.Millisecond})
				r.host.Gate, r.host.Margin = 3*time.Second, 600*time.Millisecond
				ref := sold(t, r, "s1", 1500)
				tt := &truncTCP{netTCP: r.tcp, limit: n}
				r.host.TCP = tt
				a := r.refundCall("r1", 1500, reversal, leg(ref, 1500, nil))
				time.Sleep(220 * time.Millisecond)
				b := r.refundCall("r1", 1500, reversal, leg(ref, 1500, nil))
				back := len(r.terms[0].Refunds()) > 0
				if reversal {
					back = r.terms[0].Sales()[0].Reversed
				}
				for i, x := range []answer{a, b} {
					code := x.str("decline_code")
					tally[fmt.Sprintf("auto-reverse=%v try%d money-back=%v -> %s %s", auto, i+1, back, x.str("outcome"), code)]++
					if x.Exit == 0 && !back {
						t.Errorf("reversal=%v cut after %d (auto %v) try %d: till says REFUNDED, terminal sent nothing back: %s", reversal, n, auto, i+1, x.Raw)
					}
					if x.Exit != 0 && code != "outcome_unknown" && back {
						t.Errorf("reversal=%v cut after %d (auto %v) try %d: till says %s, terminal PAID BACK", reversal, n, auto, i+1, code)
					}
				}
				if k := r.terms[0].Count(0x06, instr); k != 1 {
					t.Errorf("reversal=%v cut after %d: %d commands", reversal, n, k)
				}
				if k := len(r.terms[0].Refunds()); k > 1 {
					t.Errorf("refunded %d times", k)
				}
			}
		}
		for k, v := range tally {
			t.Logf("reversal=%v %4d x %s", reversal, v, k)
		}
	}
}

// Settling the old way would compare the date as well: a terminal's receipt and
// trace numbers repeat.
func TestJudgeComparesTheDate(t *testing.T) {
	ours := attempt{Amount: 1000, Seen: &seenInfo{Amount: 1000, Receipt: 7, HasRcpt: true, Trace: 41, TermID: "12345678", Date: "1224", Acked: true}}
	last := zvtInfo{HasResult: true, Amount: 1000, Receipt: 7, HasReceipt: true, Trace: 41, TerminalID: "12345678", Date: "1224"}
	if e := judge(ours, &last); e.kind != endPaid {
		t.Fatalf("same day: %+v", e)
	}
	for _, d := range []string{"1223", ""} {
		l := last
		l.Date = d
		if e := judge(ours, &l); e.kind != endUnknown {
			t.Errorf("date %q: %+v", d, e)
		}
	}
}

// The terminal refused the login: whatever an earlier login set is still in
// force, so receipt lines may be outstanding and nothing is settled.
func TestARefusedLoginCountsAsPrinting(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion, RefuseRegistration: true})
	r.host.SettleByLast = true
	r.host.AckGrace = time.Nanosecond
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if l := r.attempts(1); len(l) != 1 || !l[0].Print {
		t.Fatalf("record: %+v", l)
	}
}

// Storage that cannot be read is no proof that a payment was never sent.
func TestABrokenRecordIsNotAnEmptyOne(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	if err := r.kv.Put(attemptsKey(1, "s1"), []byte("{broken")); err != nil {
		t.Fatal(err)
	}
	wantDecline(t, r.authorize("s1", 1000), "storage_error")
	if n := r.terms[0].AuthRequests(); n != 0 {
		t.Fatalf("%d payments sent", n)
	}
}

// The terminal approves another amount than the till asked for.
func TestAnApprovalOfAnotherAmountIsUnknown(t *testing.T) {
	r := newRig(t, sim.Config{})
	r.rawTerminal(0x01, []byte{0x80, 0, 0,
		0x04, 0x0F, 0x15, 0x27, 0x00, 0x04, 0, 0, 0, 0, 0x09, 0x99, 0x0B, 0, 0, 0x41, 0x87, 0x01, 0x01, 0x29, 0x12, 0x34, 0x56, 0x78,
		0x06, 0x0F, 0x00})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
}

// A finished refund is remembered for a day too, however many follow.
func TestAFinishedRefundIsRememberedForADay(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	l := leg(sold(t, r, "s1", 90000), 90000, nil)
	wantApproved(t, r.refundCall("first", 100, false, l))
	smallKeysRefund(t)
	for i, n := 0, 0; n < 50; i++ { // fills the key: later ones are refused, the first stays
		id := "r" + fmt.Sprint(i)
		if refundsKey(id) != refundsKey("first") {
			continue
		}
		n++
		if a := r.refundCall(id, 100, false, l); a.Exit != 0 && a.str("decline_code") != "refund_storage_error" {
			t.Fatalf("%s", a.Raw)
		}
	}
	sent := len(r.terms[0].Refunds())
	wantApproved(t, r.refundCall("first", 100, false, l))
	if len(r.terms[0].Refunds()) != sent {
		t.Fatal("a finished refund was paid back again")
	}
}

// M1, the other order: B reserves first, A takes over, sends and finishes (its
// answer lost), and only then B finds that it lost the reservation. B must not
// drop the record: it may be A's, and a repeat would charge again.
func TestACallThatLostTheTerminalKeepsTheRecord(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostStatus})
	r.host.Gate, r.host.Margin = 5*time.Second, 600*time.Millisecond
	aRead, bLeased, aChecked, aDone := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var o1, o2, o3, o4 sync.Once
	key := attemptsKey(1, "s1")
	ka := &gateKV{KV: r.kv, gets: map[string]int{}}
	kb := &gateKV{KV: r.kv, gets: map[string]int{}}
	ka.onGet = func(k string, n int) {
		switch {
		case k == "lease.1" && n == 1:
			o1.Do(func() { close(aRead); wait(t, bLeased) }) // A found it free; B reserves now
		case k == key && n == 2: // A's look for the record after it reserved
			o2.Do(func() { close(aChecked) })
		}
	}
	kb.onGet = func(k string, n int) {
		switch {
		case k == "lease.1" && n == 2: // B read back its reservation
			o3.Do(func() { close(bLeased) })
		case k == key && n == 2:
			wait(t, aChecked)
		case k == "lease.1" && n == 3: // B's look right before sending
			o4.Do(func() { wait(t, aDone) })
		}
	}
	raw, _ := json.Marshal(map[string]any{"id": "s1", "type": "payment.zvt.authorize", "payload": map[string]any{"amount": 1000, "currency": "eur"}})
	ha, hb := r.host, r.host
	ha.KV, hb.KV = ka, kb
	var wg sync.WaitGroup
	wg.Add(2)
	// A starts first and reads the lease before B exists: on a slow runner B
	// could otherwise reserve first, A would be refused and B wait forever.
	go func() { defer wg.Done(); Handle(ha, raw); close(aDone) }()
	wait(t, aRead)
	go func() { defer wg.Done(); Handle(hb, raw) }()
	wg.Wait()
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if n := r.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("one request id, %d payment commands on the terminal", n)
	}
}

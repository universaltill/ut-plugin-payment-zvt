package plugin

// Round 2 of the independent review of 2026-12-24. The attacks are the
// reviewer's (H2, M5, M6, M7 and the full store); the assertions say what the
// plugin must do instead.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// H2. Two calls of one request id reserve in the same instant, and the login on
// the terminal takes longer than one renewal step (3 s). A renewal must never
// write over a reservation that is no longer its own: only one 06 01 is sent.
// The interleaving depends on the scheduler (about one run in three hit it
// before the fix), so it runs eight times.
func TestTwoCallsOfOneRequestChargeOnceThroughARenewal(t *testing.T) {
	for i := 0; i < 8; i++ {
		twoCallsThroughARenewal(t)
	}
}

// wait holds a gate until c is closed. A gate that is never reached fails the
// test: the interleaving it was written for did not happen.
func wait(t *testing.T, c chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(5 * time.Second):
		t.Errorf("a gate waited 5 s for a step that never came: the interleaving under test did not happen")
	}
}

func twoCallsThroughARenewal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.host.Gate, r.host.Margin = 30*time.Second, 600*time.Millisecond
	key := attemptsKey(1, "s1")
	aRead, bLeased, aFound, bChecked := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	var offA, offB atomic.Int64
	var o1, o2, o3, o4, o5, o6 sync.Once
	ka := &gateKV{KV: r.kv, gets: map[string]int{}}
	kb := &gateKV{KV: r.kv, gets: map[string]int{}}
	aAfterFind := false
	ka.onGet = func(k string, n int) {
		switch {
		case k == "lease.1" && n == 1:
			o1.Do(func() { close(aRead); wait(t, bLeased) }) // A found it free; B reserves now
		case k == key && n == 2: // A looks for the record after it reserved: none yet
			o2.Do(func() { aAfterFind = true; close(aFound) })
		case aAfterFind && k == "handle.0": // A is about to connect: wait until B looked again
			o3.Do(func() { wait(t, bChecked); offA.Store(int64(4 * time.Second)) })
		}
	}
	kb.onGet = func(k string, n int) {
		switch {
		case k == "lease.1" && n == 1: // B looks only after A found the terminal free
			o6.Do(func() { wait(t, aRead) })
		case k == "lease.1" && n == 2: // B read back its reservation
			o4.Do(func() { close(bLeased) })
		case k == key && n == 2: // B looks for the record once A reserved and looked too
			wait(t, aFound)
			offB.Store(int64(4 * time.Second)) // B's login takes 4 s: it renews
		case k == "lease.1" && n == 3: // B looks right before sending
			o5.Do(func() { close(bChecked) })
		}
	}
	raw, _ := json.Marshal(map[string]any{"id": "s1", "type": "payment.zvt.authorize", "payload": map[string]any{"amount": 1000, "currency": "eur"}})
	ha, hb := r.host, r.host
	ha.KV, hb.KV = ka, kb
	ha.Now = func() time.Time { return time.Now().Add(time.Duration(offA.Load())) }
	hb.Now = func() time.Time { return time.Now().Add(time.Duration(offB.Load())) }
	var wg sync.WaitGroup
	var ra, rb Result
	wg.Add(2)
	go func() { defer wg.Done(); rb = Handle(hb, raw) }()
	go func() { defer wg.Done(); ra = Handle(ha, raw) }()
	wg.Wait()
	t.Logf("A: exit %d %s", ra.Exit, ra.Body)
	t.Logf("B: exit %d %s", rb.Exit, rb.Body)
	if k := r.terms[0].AuthRequests(); k > 1 {
		n, sum := r.terms[0].OpenTotal()
		t.Fatalf("one request id, %d payment commands: %d sales, %d booked", k, n, sum)
	}
}

// A renewal reads the reservation first and writes nothing once it is another
// call's; it also stops writing for good.
func TestARenewalNeverWritesOverAnotherReservation(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	start := time.Now()
	var off atomic.Int64
	r.host.Now = func() time.Time { return start.Add(time.Duration(off.Load())) }
	mine, why := r.host.take(1, "s1", start.Add(time.Minute))
	if why != "" {
		t.Fatal(why)
	}
	other := lease{ID: "s1", Token: mine.Token + 2, Until: start.Add(time.Minute).Unix(), Beat: start.Unix()}
	if err := r.host.put(leaseKey(1), other); err != nil {
		t.Fatal(err)
	}
	off.Store(int64(4 * time.Second))
	r.host.beat(1, mine)
	r.host.progress(1, mine, phaseOnMachine, "insert_card")
	if cur, _ := r.host.running(1); cur.Token != other.Token || cur.Phase != "" {
		t.Fatalf("the other call's reservation was written over: %+v", cur)
	}
	if err := r.host.put(leaseKey(1), nil); err != nil { // the other call ends
		t.Fatal(err)
	}
	off.Store(int64(8 * time.Second))
	r.host.beat(1, mine)
	if cur, _ := r.host.running(1); cur.Token != 0 {
		t.Fatalf("a call that lost its reservation took it back: %+v", cur)
	}
	if n := strings.Count(r.logText(), "no longer renews it"); n != 1 {
		t.Fatalf("a lost call went on trying to renew (%d times)", n)
	}
}

// M5. The setting that decided a lost end from the terminal's last transaction
// is gone until the real-terminal test is done: no shop can switch it on.
func TestNoShopCanDecideFromTheLastTransaction(t *testing.T) {
	b, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "settle_by_last_transaction") {
		t.Fatalf("manifest.json still offers settle_by_last_transaction")
	}
	l, err := os.ReadFile("../locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(l), "settle_by_last_transaction") {
		t.Fatalf("locales/en.json still labels settle_by_last_transaction")
	}
	// A value that still reaches the plugin (an old setting, a hand-made one)
	// changes nothing: the terminal waits longer than the plugin would.
	r := newRig(t, sim.Config{Outcome: sim.Approved, AutoReverse: true, AckWait: 1500 * time.Millisecond})
	r.settings["settle_by_last_transaction"] = "true"
	r.host.AckGrace = 400 * time.Millisecond
	ct := &cutTCP{netTCP: r.tcp, armed: map[int32]bool{}, dead: map[int32]bool{}}
	r.host.TCP = ct
	r.host.Gate, r.host.Margin = 4*time.Second, 600*time.Millisecond
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	time.Sleep(600 * time.Millisecond)
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	time.Sleep(1500 * time.Millisecond)
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
}

// M6. A manager's "release" while a customer pays frees nothing: the running
// payment keeps its socket and its answer, and the next sale is refused.
func TestReleaseWhileACustomerIsPaying(t *testing.T) {
	for _, exclusive := range []bool{false, true} {
		t.Run(fmt.Sprintf("exclusive=%v", exclusive), func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 1500 * time.Millisecond, Exclusive: exclusive})
			r.host.Gate, r.host.Margin = 8*time.Second, 600*time.Millisecond
			done := make(chan answer, 1)
			go func() { done <- r.authorize("s1", 1000) }()
			time.Sleep(500 * time.Millisecond)
			rel := r.call("payment.zvt.readers", "m", map[string]any{"op": "release", "readers": []string{"terminal1"}})
			if !strings.Contains(rel.Raw, `"busy"`) || !strings.Contains(rel.Raw, declineTerminalBusy) {
				t.Errorf("release while paying: %s", rel.Raw)
			}
			if _, on := r.host.running(1); !on {
				t.Errorf("release freed a terminal a running payment renews")
			}
			wantDecline(t, r.authorize("s2", 700), "terminal_busy")
			wantApproved(t, <-done)
			if n := r.terms[0].AuthRequests(); n != 1 {
				t.Fatalf("%d payment commands", n)
			}
		})
	}
}

// M7. The clock is set back more than 5 s while a customer pays: the payment
// keeps the terminal, and a manager cannot free it either.
func TestAClockSetBackKeepsARunningPaymentsTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 2 * time.Second})
	var off atomic.Int64
	r.host.Now = func() time.Time { return time.Now().Add(time.Duration(off.Load())) }
	r.host.Gate, r.host.Margin = 8*time.Second, 600*time.Millisecond
	done := make(chan answer, 1)
	go func() { done <- r.authorize("s1", 1000) }()
	time.Sleep(500 * time.Millisecond)
	off.Store(int64(-10 * time.Second))
	wantDecline(t, r.authorize("s2", 700), "terminal_busy")
	r.call("payment.zvt.readers", "m", map[string]any{"op": "release", "readers": []string{"terminal1"}})
	wantDecline(t, r.authorize("s3", 700), "terminal_busy")
	if a := <-done; a.str("outcome") != "approved" {
		t.Fatalf("the running payment: %s\n%s", a.Raw, r.logText())
	}
	if n := r.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("%d payment commands", n)
	}
}

// After a clock step back, a reservation whose renewals stopped still ends: by
// its renewal count standing still for leaseStale, not by wall time.
func TestAReservationLeftBehindEndsAfterAClockStepBack(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	start := time.Now()
	var off atomic.Int64
	r.host.Now = func() time.Time { return start.Add(time.Duration(off.Load())) }
	if _, why := r.host.take(1, "dead", start.Add(time.Hour)); why != "" {
		t.Fatal(why)
	}
	off.Store(int64(-time.Hour)) // the clock steps back an hour; the event that reserved is gone
	if _, on := r.host.running(1); !on {
		t.Fatalf("a reservation renewed a moment ago counts as ended")
	}
	off.Store(int64(-time.Hour + leaseStale + time.Second))
	if _, on := r.host.running(1); on {
		t.Fatalf("a reservation nobody renews still holds the terminal after %v", leaseStale)
	}
}

// The full store (reviewer's A3): a refused sale never reaches the terminal and
// a repeat is not sent again.
func TestAFullStoreSendsNothingNew(t *testing.T) {
	old := maxKeyBytes
	maxKeyBytes = 1500
	defer func() { maxKeyBytes = old }()
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	var last answer
	i := 0
	for ; i < 400; i++ {
		if last = r.authorize(fmt.Sprintf("sale-%d", i), 500); last.Exit != 0 {
			break
		}
	}
	if i == 400 || last.str("decline_code") != "storage_error" {
		t.Fatalf("sale %d: %s", i, last.Raw)
	}
	if r.terms[0].AuthRequests() != i {
		t.Fatalf("a refused sale reached the terminal")
	}
	wantApproved(t, r.authorize("sale-0", 500))
	if r.terms[0].AuthRequests() != i {
		t.Fatalf("a repeat was sent again")
	}
}

// Low. A record that is not final is never dropped for its age: a day later the
// status still answers pending, and a full record refuses the next sale.
func TestAnUnclearPaymentIsKeptPastADay(t *testing.T) {
	smallKeys(t)
	r := newRig(t, sim.Config{Outcome: sim.Offline})
	ids := sameKey("u", 20)
	sent := 0
	for _, id := range ids {
		a := r.authorize(id, 100)
		if a.str("decline_code") == "storage_error" {
			break
		}
		wantDecline(t, a, "outcome_unknown")
		sent++
	}
	if sent == 0 || sent == 20 {
		t.Fatalf("%d sent", sent)
	}
	start := time.Now()
	r.host.Now = func() time.Time { return start.Add(keepAge + time.Hour) }
	wantDecline(t, r.authorize(ids[sent], 100), "storage_error")
	if n := r.terms[0].AuthRequests(); n != sent {
		t.Fatalf("%d payment commands for %d sales", n, sent)
	}
	wantStatus(t, r.status(ids[0], 100), "pending", "")
}

// A holder that keeps renewing keeps the terminal through two clock steps
// back: it renews at once when its clock went back, and a renewal count that
// moved on is not taken for one that stood still.
func TestARenewedReservationHoldsThroughClockSteps(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	start := time.Now()
	var off atomic.Int64
	at := func(d time.Duration) { off.Store(int64(d)) }
	r.host.Now = func() time.Time { return start.Add(time.Duration(off.Load())) }
	mine, why := r.host.take(1, "s1", start.Add(time.Hour))
	if why != "" {
		t.Fatal(why)
	}
	alive := func(when string) {
		t.Helper()
		if _, on := r.host.running(1); !on {
			t.Fatalf("%s: a renewed reservation counts as ended", when)
		}
	}
	at(-time.Hour) // first step back
	alive("right after the step")
	r.host.beat(1, mine)
	at(-time.Hour + 21*time.Second)
	r.host.beat(1, mine)
	alive("21 s after the step")
	at(-time.Hour + 40*time.Second)
	r.host.beat(1, mine)
	at(-time.Hour + 30*time.Second) // second step back, 10 s
	alive("after a second step back")
}

// A call whose first write comes after another call of the same request id
// already finished the payment leaves the approval on file, sends nothing and
// answers unknown. (CI of f033764: the losing call's pending record could
// replace the winner's approval, and a repeat said unknown for a paid sale.)
func TestTheFirstWriteNeverReplacesAnApproval(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	wantApproved(t, r.authorize("s1", 1000))
	j := r.host.saleJob(&attempt{ID: "s1", Slot: 1, Amount: 1000}, r.host.terminalAt(1), nil, time.Now().Add(time.Minute))
	j.save = r.host.firstSaveOf(j)
	e := r.host.start(context.Background(), j, zvt.Config{Password: "987654", Currency: 978}, func(*zvt.Client) (*zvt.Result, error) {
		t.Fatal("sent")
		return nil, nil
	})
	if e.kind != endUnknown {
		t.Fatalf("ending %+v", e)
	}
	wantApproved(t, r.authorize("s1", 1000))
	if n := r.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("%d payment commands", n)
	}
}

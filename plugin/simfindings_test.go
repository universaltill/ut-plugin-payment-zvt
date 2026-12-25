package plugin

// Findings of the simulator test of 2026-12-25 (55 rows replayed from three
// open-source ZVT simulators).

import (
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// Finding 1: the terminal approved, the till acknowledged, and the completion
// never comes while the link stays up. The plugin never asks the terminal to
// stop (06 B0), neither when its wait ends nor on Pay again, and the answer
// stays unknown.
func TestNoStopIsSentAfterAnAcknowledgedApproval(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.SilentAfterStatus})
	r.fast()
	wantDecline(t, r.pay("s1", 1000, 285), "outcome_unknown")
	if n := r.terms[0].Count(0x06, 0xB0); n != 0 {
		t.Fatalf("06 B0 sent %d times after the approval was acknowledged", n)
	}
	wantDecline(t, r.pay("s1", 1000, 285), "outcome_unknown")
	if n := r.terms[0].Count(0x06, 0xB0); n != 0 || r.terms[0].AuthRequests() != 1 {
		t.Fatalf("Pay again: 06 B0 x%d, 06 01 x%d", n, r.terms[0].AuthRequests())
	}
}

// A cancel from the till after the approval sends no stop either.
func TestACancelAfterTheApprovalSendsNoStop(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.SilentAfterStatus})
	r.fast()
	done := make(chan answer, 1)
	go func() { done <- r.pay("s1", 1000, 285) }()
	waitFor(t, func() bool { return r.terms[0].AuthRequests() == 1 && len(r.terms[0].Sales()) == 1 })
	r.cancel("s1")
	wantDecline(t, <-done, "outcome_unknown")
	if n := r.terms[0].Count(0x06, 0xB0); n != 0 {
		t.Fatalf("06 B0 sent %d times", n)
	}
}

// Finding 3: the till core's refund page caps a refund at what the leg has left
// (refund.error.payment_exhausted, ut-docs#7591); this event comes straight to
// the plugin, as the simulator test sent it. The plugin refuses a refund that
// would pay back more than the leg took, counting refunds it already sent or
// may have sent.
func TestARefundCannotPayBackMoreThanIsLeft(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	wantApproved(t, r.refundCall("r1", 400, false, leg(ref, 1000, nil)))
	wantDecline(t, r.refundCall("r2", 700, false, leg(ref, 1000, nil)), "invalid_refund_amount")
	wantApproved(t, r.refundCall("r3", 600, false, leg(ref, 1000, nil)))
	wantDecline(t, r.refundCall("r4", 1, false, leg(ref, 1000, nil)), "invalid_refund_amount")
	var sum int64
	for _, a := range r.terms[0].Refunds() {
		sum += a
	}
	if sum != 1000 {
		t.Fatalf("paid back %d of a 1000 sale", sum)
	}
	wantApproved(t, r.refundCall("r1", 400, false, leg(ref, 1000, nil))) // a repeat is still answered from its record
}

// A refund whose answer was lost may have paid back: it counts too.
func TestAnUnclearRefundCountsAgainstWhatIsLeft(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	r.terms[0].Set(func(c *sim.Config) { c.RefundOutcome = sim.LostCompletion })
	if a := r.refundCall("r1", 400, false, leg(ref, 1000, nil)); a.str("outcome") == "approved" {
		t.Fatalf("a lost answer was called approved: %v", a)
	}
	r.terms[0].Set(func(c *sim.Config) { c.RefundOutcome = "" })
	wantDecline(t, r.refundCall("r2", 700, false, leg(ref, 1000, nil)), "invalid_refund_amount")
	wantApproved(t, r.refundCall("r3", 600, false, leg(ref, 1000, nil)))
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("condition not met in 5 s")
}

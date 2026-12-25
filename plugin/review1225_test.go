package plugin

// Review of PR 4 at 988aaa5 (round 4), items for 0.2.1.

import (
	"context"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// Item 1: a refund call that read the record before another call of the same id
// finished the leg must not replace the finished leg with "sending" on its
// first write, and sends nothing.
func TestTheFirstRefundWriteNeverReplacesADoneLeg(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	wantApproved(t, r.refundCall("r1", 400, false, leg(ref, 1000, nil)))
	stale := refundRec{ID: "r1"} // what the losing call read before the leg was done
	l := planLeg{Ref: ref, Amount: 400, Total: 1000}
	j := &job{op: &attempt{ID: "r1", Slot: 1, Amount: 400}, t: r.host.terminalAt(1), owner: "refund:r1", end: time.Now().Add(time.Minute)}
	j.save = r.host.legSaveOf(&stale, l, j)
	e := r.host.start(context.Background(), j, zvt.Config{Password: "987654", Currency: 978}, func(*zvt.Client) (*zvt.Result, error) {
		t.Fatal("sent")
		return nil, nil
	})
	if e.kind != endUnknown {
		t.Fatalf("ending %+v", e)
	}
	wantApproved(t, r.refundCall("r1", 400, false, leg(ref, 1000, nil)))
	if got := r.terms[0].Refunds(); len(got) != 1 {
		t.Fatalf("refunds sent: %v", got)
	}
}

// Item 2: a call that has already lost the reservation writes nothing at all,
// so it can never replace the winner's record.
func TestACallThatLostTheReservationWritesNothing(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	end := time.Now().Add(time.Minute)
	mine, why := r.host.take(1, "s1", end)
	if why != "" {
		t.Fatal(why)
	}
	r.host.release(1, mine)
	other, why := r.host.take(1, "s1", end) // another call of the same request holds it now
	if why != "" {
		t.Fatal(why)
	}
	defer r.host.release(1, other)
	j := r.host.saleJob(&attempt{ID: "s1", Slot: 1, Amount: 1000}, r.host.terminalAt(1), mine, end)
	saved := false
	j.save = func() error { saved = true; return nil }
	e := r.host.start(context.Background(), j, zvt.Config{Password: "987654", Currency: 978}, func(*zvt.Client) (*zvt.Result, error) {
		t.Fatal("sent")
		return nil, nil
	})
	if saved || e.kind != endUnknown {
		t.Fatalf("saved %v, ending %+v", saved, e)
	}
}

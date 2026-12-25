package plugin

// Review round 5 (PR 7 at 585cac0), items for 0.2.2.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// unackedKV shows every stored 04 0F as not acknowledged once on is set, as when
// the event stopped between our 80 00 and the save that records it.
type unackedKV struct {
	KV
	on *atomic.Bool
}

func (k unackedKV) Get(key string) (string, error) {
	v, err := k.KV.Get(key)
	if k.on.Load() && strings.HasPrefix(key, "attempts.") {
		v = strings.ReplaceAll(v, `"acked":true`, `"acked":false`)
	}
	return v, err
}

// Item 1: a stored approving 04 0F blocks a stop on a resumed link even when
// the save that says it was acknowledged never landed.
func TestAStoredApprovalBlocksAStopWithoutTheAckSave(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.SilentAfterStatus})
	r.fast()
	on := &atomic.Bool{}
	r.host.KV = unackedKV{r.host.KV, on}
	wantDecline(t, r.pay("s1", 1000, 60), "outcome_unknown") // ends before the card wait: the link stays open
	on.Store(true)
	wantDecline(t, r.pay("s1", 1000, 285), "outcome_unknown") // goes on with the stored answer
	t.Log(r.logText())
	if n := r.terms[0].Count(0x06, 0xB0); n != 0 || r.terms[0].AuthRequests() != 1 {
		t.Fatalf("06 B0 x%d, 06 01 x%d", n, r.terms[0].AuthRequests())
	}
}

// Item 2: two tills refund the same payment at once. The cap is checked once
// the terminal is reserved, so the second refund sees the first one.
func TestTheRefundCapHoldsWhenTwoTillsRace(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	idA, idB := "rA", "rB"
	for i := 0; bucketOf(idA, refundBuckets) == bucketOf(idB, refundBuckets); i++ {
		idB = fmt.Sprintf("rB%d", i)
	}
	bAt, aDone := make(chan struct{}), make(chan struct{})
	var once sync.Once
	kb := &gateKV{KV: r.host.KV, gets: map[string]int{}}
	kb.onGet = func(k string, n int) {
		if k == refundsKey(idA) {
			once.Do(func() { close(bAt); wait(t, aDone) })
		}
	}
	hb := r.host
	hb.KV = kb
	raw, _ := json.Marshal(map[string]any{"id": idB, "type": "payment.zvt.refund", "payload": map[string]any{
		"amount": 700, "currency": "eur", "original_payments": []any{leg(ref, 1000, nil)}}})
	var rb Result
	done := make(chan struct{})
	go func() { defer close(done); rb = Handle(hb, raw) }()
	wait(t, bAt)
	a := r.refundCall(idA, 400, false, leg(ref, 1000, nil))
	close(aDone)
	<-done
	var sum int64
	for _, x := range r.terms[0].Refunds() {
		sum += x
	}
	if sum > 1000 {
		t.Fatalf("paid back %d of a 1000 sale (A: %s, B: %s)", sum, a.Raw, rb.Body)
	}
}

// Item 3: refund records under the 0.1.x key count against what is left.
func TestOldRefundRecordsCount(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	old, _ := json.Marshal([]refundRec{{ID: "old1", Legs: []legRec{{Ref: ref, Amount: 400, State: legDone}}, At: 1}})
	if err := r.host.KV.Put(oldRefundsKey, old); err != nil {
		t.Fatal(err)
	}
	wantDecline(t, r.refundCall("r2", 700, false, leg(ref, 1000, nil)), "invalid_refund_amount")
	if n := len(r.terms[0].Refunds()); n != 0 {
		t.Fatalf("%d refunds sent", n)
	}
}

// failKeyKV fails every read of one key.
type failKeyKV struct {
	KV
	key string
}

func (k failKeyKV) Get(key string) (string, error) {
	if key == k.key {
		return "", &HostError{"storage_get", CodeInternal}
	}
	return k.KV.Get(key)
}

// Item 3: a refund record that cannot be read is never taken as "nothing paid
// back": the refund is refused and nothing is sent.
func TestAnUnreadableRefundRecordRefusesTheRefund(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1000)
	other := ""
	for i := 0; i < refundBuckets; i++ {
		if k := fmt.Sprintf("refunds.%d", i); k != refundsKey("r1") {
			other = k
			break
		}
	}
	r.host.KV = failKeyKV{r.host.KV, other}
	wantDecline(t, r.refundCall("r1", 100, false, leg(ref, 1000, nil)), "refund_storage_error")
	if n := len(r.terms[0].Refunds()); n != 0 {
		t.Fatalf("%d refunds sent", n)
	}
}

// Round 6: a refund over two payments is refused whole when a later leg is over
// its cap; the earlier leg is not sent first.
func TestAnOverCapLegRefusesTheWholeRefundBeforeAnyLeg(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	a := sold(t, r, "s1", 1000)
	b := sold(t, r, "s2", 1000)
	wantApproved(t, r.refundCall("r1", 600, false, leg(a, 1000, nil)))
	x := r.refundCall("r2", 1000, false,
		leg(b, 1000, map[string]any{"refund_amount": 500}),
		leg(a, 1000, map[string]any{"refund_amount": 500}))
	wantDecline(t, x, "invalid_refund_amount")
	if got := r.terms[0].Refunds(); len(got) != 1 || got[0] != 600 {
		t.Fatalf("refunds sent: %v", got)
	}
}

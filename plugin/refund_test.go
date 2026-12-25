package plugin

import (
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

func (r *rig) refundCall(id string, amount int64, reversal bool, legs ...map[string]any) answer {
	p := map[string]any{"amount": amount, "currency": "eur", "reversal": reversal}
	if len(legs) > 0 {
		p["original_payments"] = legs
	}
	return r.call("payment.zvt.refund", id, p)
}

func leg(ref string, amount int64, extra map[string]any) map[string]any {
	m := map[string]any{"transaction_ref": ref, "amount": amount, "tip_amount": 0}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func sold(t *testing.T, r *rig, id string, amount int64) string {
	t.Helper()
	a := r.authorize(id, amount)
	wantApproved(t, a)
	return a.str("transaction_ref")
}

func TestReversalOfTodaysSale(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	a := r.refundCall("rev1", 1500, true, leg(ref, 1500, nil))
	wantApproved(t, a)
	if a.str("transaction_ref") != ref {
		t.Fatalf("answer: %s", a.Raw)
	}
	if n, sum := r.terms[0].OpenTotal(); n != 0 || sum != 0 {
		t.Fatalf("sale not reversed on the terminal: %d %d", n, sum)
	}
	// a retry of the same event id does not send it again
	b := r.refundCall("rev1", 1500, true, leg(ref, 1500, nil))
	wantApproved(t, b)
}

func TestReversalRules(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	opens := len(r.tcp.opened())

	// no reference: never guess by amount or time
	wantDecline(t, r.refundCall("a", 1500, true), declineUnknownOriginal)
	wantDecline(t, r.refundCall("b", 1500, true, leg("pi_abc123", 1500, nil)), declineUnknownOriginal)
	// another terminal's payment
	other := strings.Replace(ref, "zvt1:12345678", "zvt1:99999999", 1)
	wantDecline(t, r.refundCall("c", 1500, true, leg(other, 1500, nil)), declineUnknownOriginal)
	wantDecline(t, r.refundCall("c2", 1500, true, leg(other, 1500, map[string]any{"reader_id": "terminal1"})), declineUnknownOriginal)
	// yesterday's payment: the receipt number is not unique over time
	parts := strings.Split(ref, ":")
	parts[2] = time.Now().AddDate(0, 0, -1).Format("20060102")
	wantDecline(t, r.refundCall("d", 1500, true, leg(strings.Join(parts, ":"), 1500, nil)), declineUnknownOriginal)
	// partial reversal is not a thing
	wantDecline(t, r.refundCall("e", 500, true, leg(ref, 1500, nil)), declineInvalidRefund)
	if got := len(r.tcp.opened()); got != opens {
		t.Fatalf("a refused reversal still connected (%d opens)", got-opens)
	}
	if n, _ := r.terms[0].OpenTotal(); n != 1 {
		t.Fatal("the sale was touched")
	}
}

func TestRefund(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 2000)
	wantApproved(t, r.refundCall("r1", 800, false, leg(ref, 2000, nil)))
	if got := r.terms[0].Refunds(); len(got) != 1 || got[0] != 800 {
		t.Fatalf("refunds on the terminal: %v", got)
	}
	wantDecline(t, r.refundCall("r2", 2500, false, leg(ref, 2000, nil)), declineInvalidRefund)
	wantDecline(t, r.refundCall("r3", 0, false, leg(ref, 2000, nil)), declineInvalidRefund)
	wantDecline(t, r.refundCall("r4", 100, false), declineUnknownOriginal)
	if got := r.terms[0].Refunds(); len(got) != 1 {
		t.Fatalf("a refused refund reached the terminal: %v", got)
	}
}

func TestRefundPerLegAndAmbiguity(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r1 := sold(t, r, "s1", 1000)
	r2 := sold(t, r, "s2", 1000)
	two := func(a1, a2 int64) []map[string]any {
		return []map[string]any{
			leg(r1, 1000, map[string]any{"refund_amount": a1}),
			leg(r2, 1000, map[string]any{"refund_amount": a2}),
		}
	}
	a := r.refundCall("x", 1200, false, two(700, 500)...)
	wantApproved(t, a)
	if got := r.terms[0].Refunds(); len(got) != 2 || got[0] != 700 || got[1] != 500 {
		t.Fatalf("per-leg refunds: %v", got)
	}
	// allocation that does not add up
	wantDecline(t, r.refundCall("y", 1200, false, two(700, 400)...), declineInvalidRefund)
	// two candidate legs, no allocation from core: never pick one
	wantDecline(t, r.refundCall("z", 500, false, leg(r1, 1000, nil), leg(r2, 1000, nil)), declineUnknownOriginal)
}

func TestRefundLostReplyIsNeverSentTwice(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 2000)
	// a record in "sending" is what a cut or a lost reply leaves behind
	_ = r.host.putRefund(refundRec{ID: "r1", Legs: []legRec{{Ref: ref, Amount: 800, State: "sending"}}})
	a := r.refundCall("r1", 800, false, leg(ref, 2000, nil))
	wantDecline(t, a, declineOutcomeUnknown)
	if len(r.terms[0].Refunds()) != 0 {
		t.Fatal("refund sent again after an unresolved send")
	}
}

func TestRefundTerminalAbortIsDeclinedAndRetryable(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 2000)
	// reversing a receipt the terminal does not know answers 06 1E
	other := strings.Replace(ref, ":"+ref[len(ref)-4:], ":0042", 1)
	a := r.refundCall("rev", 2000, true, leg(other, 2000, nil))
	wantDecline(t, a, declineRefundDenied)
	if rec, ok, _ := r.host.findRefund("rev"); ok && len(rec.Legs) != 0 {
		t.Fatalf("a refused reversal stayed 'sending': %+v", rec)
	}
}

func TestReadersState(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ask := func(refs ...string) []map[string]any {
		a := r.call("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": refs})
		if a.Exit != 0 {
			t.Fatalf("readers exit %d", a.Exit)
		}
		var out []map[string]any
		for _, x := range a.F["readers"].([]any) {
			out = append(out, x.(map[string]any))
		}
		return out
	}
	rows := append(ask("terminal1", "terminal2"), ask("bogus")...)
	if rows[0]["state"] != "ready" || rows[1]["state"] != "needs_setup" || rows[2]["state"] != "unknown" {
		t.Fatalf("states: %v", rows)
	}
	// cached: a second ask inside the TTL does not open another socket
	n := len(r.tcp.opened())
	if ask("terminal1")[0]["state"] != "ready" || len(r.tcp.opened()) != n {
		t.Fatal("probe not rate-limited")
	}
	// a terminal with an unresolved payment is busy and is not probed
	r2 := newRig(t, sim.Config{Outcome: sim.Timeout})
	wantDecline(t, r2.authorize("p", 1000), declineOutcomeUnknown)
	opens := len(r2.tcp.opened())
	a := r2.call("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": []string{"terminal1"}})
	if !strings.Contains(a.Raw, `"busy"`) || len(r2.tcp.opened()) != opens {
		t.Fatalf("busy: %s", a.Raw)
	}
	// unreachable
	r3 := newRig(t, sim.Config{Outcome: sim.Approved})
	r3.settings["terminal1.port"] = "1"
	r3.tcp.allowed = nil
	a = r3.call("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": []string{"terminal1"}})
	if !strings.Contains(a.Raw, `"offline"`) {
		t.Fatalf("offline: %s", a.Raw)
	}
	// op other than state: empty list
	a = r3.call("payment.zvt.readers", "q", map[string]any{"op": "list"})
	if !strings.Contains(a.Raw, `"readers":[]`) {
		t.Fatalf("list: %s", a.Raw)
	}
}

func TestRequestedIsANoOp(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	a := r.call("payment.zvt.requested", "x", map[string]any{"amount": 100})
	if a.Exit != 0 || a.Raw != "" || len(r.tcp.opened()) != 0 {
		t.Fatalf("requested: %+v", a)
	}
}

// The terminal took the refund but its acknowledgement never came. The wire has
// no idempotency key, so silence is not proof: the refund is never sent again.
func TestRefundWithoutAcknowledgementIsNeverSentAgain(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.settings["t3_seconds"] = "2"
	r.host.Gate, r.host.Margin = 6*time.Second, 600*time.Millisecond // the silence must end before the gate does
	silent := silentAfterRefund{TCP: r.host.TCP, muted: map[int32]bool{}, sent: new(int)}
	r.host.TCP = silent
	l := leg(ref, 1500, map[string]any{"reader_id": "terminal1"})
	wantDecline(t, r.refundCall("x", 1500, false, l), declineOutcomeUnknown)
	wantDecline(t, r.refundCall("x", 1500, false, l), declineOutcomeUnknown)
	if *silent.sent != 1 {
		t.Fatalf("the refund was sent %d times, want once", *silent.sent)
	}
}

// silentAfterRefund passes everything on, but once a 06 31 went out on a handle
// nothing is read from it any more.
type silentAfterRefund struct {
	TCP
	muted map[int32]bool
	sent  *int
}

func (s silentAfterRefund) Write(h int32, p []byte) error {
	if len(p) > 1 && p[0] == 0x06 && p[1] == 0x31 {
		s.muted[h] = true
		*s.sent++
	}
	return s.TCP.Write(h, p)
}

func (s silentAfterRefund) Read(h int32, buf []byte, timeout time.Duration) (int, error) {
	if s.muted[h] {
		time.Sleep(timeout)
		return 0, &HostError{Op: "tcp_read", Code: CodeInternal}
	}
	return s.TCP.Read(h, buf, timeout)
}

func TestRefundOutOfTimeBeforeSendingSaysNotSent(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.host.Margin = r.host.Gate // no time at all for this event
	l := leg(ref, 1500, map[string]any{"reader_id": "terminal1"})
	wantDecline(t, r.refundCall("x", 1500, false, l), declineRefundNotSent)
	r.host.Margin = 600 * time.Millisecond
	wantApproved(t, r.refundCall("x", 1500, false, l)) // the retry does send it
}

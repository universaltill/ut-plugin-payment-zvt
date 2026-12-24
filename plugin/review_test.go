package plugin

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// Review finding 1: a link that dies after the command was written and before
// any acknowledgement is NOT evidence that nothing was charged.
func TestLinkDiesAfterAuthorisationWrittenIsUnknown(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.tcp.dropOnAuth = true
	a := r.authorize("req-1", 1000)
	wantDecline(t, a, declineOutcomeUnknown)
	r.tcp.dropOnAuth = false
	// a retry never sends a second 06 01 for the same sale
	wantDecline(t, r.authorize("req-1", 1000), declineOutcomeUnknown)
	if got := r.terms[0].AuthRequests(); got > 1 {
		t.Fatalf("terminal saw %d authorisations", got)
	}
}

// Review finding 2/7: a stored handle number may have been recycled by the
// host (reload, restart). An old pending attempt is never resumed or closed.
func TestOldPendingAttemptIsNotResumedOnARecycledHandle(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Timeout, TerminalID: "22222222"})
	// attempt A, long ago, on terminal 1, handle 0 (a number the host has since reused)
	_ = r.host.putAttempt(attempt{ID: "A", Slot: 1, Handle: 0, State: statePending, Amount: 1000, At: 1})
	// sale B on terminal 2 is now pending on the live handle 0
	wantDecline(t, r.call("payment.zvt.authorize", "B", map[string]any{"amount": 1000, "currency": "eur", "reader_id": "terminal2"}), declineOutcomeUnknown)
	if r.tcp.open() != 1 {
		t.Fatal("setup: B must hold one live handle")
	}
	wantDecline(t, r.authorize("A", 1000), declineOutcomeUnknown)
	if r.tcp.open() != 1 {
		t.Fatalf("B's live handle was closed or consumed: open=%d", r.tcp.open())
	}
	if r.terms[0].AuthRequests() != 0 || r.terms[1].AuthRequests() != 1 {
		t.Fatalf("auths: %d %d", r.terms[0].AuthRequests(), r.terms[1].AuthRequests())
	}
	// a new sale on terminal 1 does not close B's handle either
	wantApproved(t, r.authorize("C", 500))
	if r.tcp.open() != 1 {
		t.Fatalf("a stale record closed another terminal's handle: open=%d", r.tcp.open())
	}
	// and an old pending record does not keep terminal 1 "busy" forever
	rows := r.call("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": []string{"terminal1"}})
	if rows.Raw == "" || contains(rows.Raw, `"busy"`) {
		t.Fatalf("readers: %s", rows.Raw)
	}
}

func contains(s, sub string) bool { return len(sub) > 0 && indexOf(s, sub) >= 0 }
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// Review finding 3: a multi-leg refund that is part done is never a plain decline.
func TestPartDoneMultiLegRefundIsPartial(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, TerminalID: "22222222", Password: "111111"}) // refuses our password
	a := r.authorize("s1", 1000)
	b := r.call("payment.zvt.authorize", "s2", map[string]any{"amount": 1000, "currency": "eur", "reader_id": "terminal2"})
	wantApproved(t, a)
	wantApproved(t, b)
	x := r.refundCall("x", 1200, false,
		leg(a.str("transaction_ref"), 1000, map[string]any{"refund_amount": 700, "reader_id": "terminal1"}),
		leg(b.str("transaction_ref"), 1000, map[string]any{"refund_amount": 500, "reader_id": "terminal2"}))
	wantDecline(t, x, declineRefundPartial)
	if got := r.terms[0].Refunds(); len(got) != 1 || got[0] != 700 {
		t.Fatalf("leg 1 refunds: %v", got)
	}
}

// Review finding 4: a remembered terminal id belongs to an address; when the
// address changes it is not trusted for a reversal.
func TestSwappedAddressIsNotTrustedForReversal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, TerminalID: "22222222"})
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	// a manager points slot 1 at the other device
	r.settings["terminal1.host"], r.settings["terminal1.port"] = r.settings["terminal2.host"], r.settings["terminal2.port"]
	r.settings["terminal2.host"] = ""
	x := r.refundCall("rev", 1000, true, leg(a.str("transaction_ref"), 1000, nil))
	wantDecline(t, x, declineUnknownOriginal)
	if n, _ := r.terms[1].OpenTotal(); n != 0 {
		t.Fatal("setup")
	}
	if len(r.terms[1].Sales()) != 0 || r.terms[1].AuthRequests() != 0 {
		t.Fatal("the other device was contacted")
	}
}

// Review finding 5: a retry is answered from the record even if the settings
// changed between the attempt and the retry.
func TestReplayIgnoresLaterSettingChanges(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	r.settings["password"] = "12"
	r.settings["currency"] = "gbp"
	b := r.authorize("s1", 1000)
	wantApproved(t, b)
	if b.str("transaction_ref") != a.str("transaction_ref") {
		t.Fatal("different answer")
	}
	// pending: same
	r2 := newRig(t, sim.Config{Outcome: sim.Timeout})
	wantDecline(t, r2.authorize("p1", 1000), declineOutcomeUnknown)
	r2.settings["currency"] = "gbp"
	r2.settings["password"] = "x"
	wantDecline(t, r2.authorize("p1", 1000), declineOutcomeUnknown)
}

// Review finding 8: an empty event id never shares a record. Without a record a
// repeat would pay again, so nothing is sent.
func TestEmptyEventIDSendsNothing(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 2000)
	wantDecline(t, r.refundCall("", 100, false, leg(ref, 2000, nil)), declineRefundNotSent)
	wantDecline(t, r.authorize("", 100), declineStorage)
	if len(r.terms[0].Refunds()) != 0 || r.terms[0].AuthRequests() != 1 {
		t.Fatal("sent without an id")
	}
}

// Second review, finding 1: a reader id from core does not replace the
// terminal-id check of a reversal. With nothing learned from the terminal now
// saved in that slot (address moved, state lost), a receipt number would be
// reversed on a device that never took the payment.
func TestReversalNeedsTheLearnedTerminalIDEvenWithAReaderID(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, TerminalID: "22222222"})
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	r.settings["terminal1.host"], r.settings["terminal1.port"] = r.settings["terminal2.host"], r.settings["terminal2.port"]
	r.settings["terminal2.host"] = ""
	opens := len(r.tcp.opened())
	x := r.refundCall("rev", 1000, true, leg(a.str("transaction_ref"), 1000, map[string]any{"reader_id": "terminal1"}))
	wantDecline(t, x, declineUnknownOriginal)
	if got := len(r.tcp.opened()); got != opens {
		t.Fatalf("the reversal connected to a device that never took the payment (%d opens)", got-opens)
	}
	// a refund (06 31) carries no receipt number: the reader id from core is enough
	wantApproved(t, r.refundCall("ref", 400, false, leg(a.str("transaction_ref"), 1000, map[string]any{"reader_id": "terminal1"})))
}

// Second review, finding 2: the legs of one refund event share ONE deadline.
// A fresh deadline per leg lets a two-leg refund run past the host's gate,
// which cuts the guest mid-send and leaves the leg "sending" for good.
func TestRefundLegsShareOneEventDeadline(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r1 := sold(t, r, "s1", 1000)
	r2 := sold(t, r, "s2", 1000)
	var skew atomic.Int64
	r.host.Now = func() time.Time { return time.Now().Add(time.Duration(skew.Load())) }
	// leg 1 uses up the whole event: the clock is past the deadline when its handle closes
	r.tcp.onClose = func() { skew.Store(int64(2 * time.Second)); r.tcp.onClose = nil }
	legs := []map[string]any{
		leg(r1, 1000, map[string]any{"refund_amount": 700}),
		leg(r2, 1000, map[string]any{"refund_amount": 500}),
	}
	wantDecline(t, r.refundCall("x", 1200, false, legs...), declineRefundPartial)
	if got := r.terms[0].Refunds(); len(got) != 1 || got[0] != 700 {
		t.Fatalf("refunds after the deadline: %v, want only leg 1", got)
	}
	// the retry sends the leg that was never started, and only that one
	wantApproved(t, r.refundCall("x", 1200, false, legs...))
	if got := r.terms[0].Refunds(); len(got) != 2 || got[1] != 500 {
		t.Fatalf("refunds after the retry: %v", got)
	}
}

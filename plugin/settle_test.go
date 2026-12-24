package plugin

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// TLV 1F1F makes a terminal reverse its last payment when the number is one
// behind (PA00P015 13.14 chapter 4.2). A payment typed in on the terminal, or
// one from a second till, moves that number, so the tag is never sent.
func TestAnotherTillsPaymentIsNeverReversedByOurNextSale(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	wantApproved(t, r.authorize("s1", 1000))
	r.terms[0].OtherTill(7700)
	wantApproved(t, r.authorize("s2", 2000))
	for _, s := range r.terms[0].Sales() {
		if s.Reversed {
			t.Fatalf("our sale reversed another payment: %+v", s)
		}
	}
	if n := r.terms[0].Syncs(); n != 0 {
		t.Fatalf("1F1F sent %d times", n)
	}
}

// Only the acknowledgement is lost: the terminal took the payment.
func TestPaymentWithoutAcknowledgementIsUnknownAndNeverSentAgain(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.NoAck})
	r.settings["t3_seconds"] = "2"
	r.host.Gate, r.host.Margin = 6*time.Second, 600*time.Millisecond
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	r.terms[0].SetOutcome(sim.Approved)
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if n := r.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("terminal saw %d payments, want 1", n)
	}
}

// 04 0F approved and acknowledged, then the link dies before 06 0F. 2.2.9: the
// payment counts, and Repeat Receipt is how the till makes sure.
func TestLostCompletionIsSettledByRepeatReceipt(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion})
	r.settleOn()
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	if r.terms[0].AuthRequests() != 1 || r.terms[0].Count(0x06, 0x20) != 1 {
		t.Fatalf("06 01 x%d, 06 20 x%d, want 1 and 1", r.terms[0].AuthRequests(), r.terms[0].Count(0x06, 0x20))
	}
	if b := r.authorize("s1", 1000); b.str("transaction_ref") != a.str("transaction_ref") {
		t.Fatalf("the repeat answered differently: %s", b.Raw)
	}
}

// The same, but the terminal cannot be asked: unknown until it can.
func TestLostCompletionStaysUnknownUntilTheTerminalConfirms(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion, NoRepeat: true})
	r.settleOn()
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	r.terms[0].Set(func(c *sim.Config) { c.NoRepeat = false })
	wantApproved(t, r.authorize("s1", 1000))
	if n := r.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("terminal saw %d payments", n)
	}
}

// Another payment is the terminal's last one now: it is never taken for ours,
// also not when the amount is the same.
func TestLostCompletionIsNotSettledByAnotherPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion, NoRepeat: true})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	r.terms[0].OtherTill(1000)
	r.terms[0].Set(func(c *sim.Config) { c.NoRepeat = false })
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
}

// The result never arrived. A payment of the same amount on the terminal may be
// ours, another till's, or one the terminal is about to take back (2.2.8).
func TestLostResultStaysUnknownWhateverTheTerminalShows(t *testing.T) {
	for name, cfg := range map[string]sim.Config{
		"booked":                     {Outcome: sim.LostStatus},
		"reversed by the terminal":   {Outcome: sim.LostStatus, AutoReverse: true},
		"never read by the terminal": {Outcome: sim.Offline},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, cfg)
			r.settleOn()
			wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
			r.terms[0].SetOutcome(sim.Approved)
			if cfg.Outcome == sim.Offline {
				r.terms[0].OtherTill(1000)
			}
			wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
			if n := r.terms[0].AuthRequests(); n != 1 {
				t.Fatalf("terminal saw %d payments, want 1", n)
			}
			if r.terms[0].Count(0x06, 0x20) == 0 {
				t.Fatal("the retry did not ask the terminal for its last payment")
			}
		})
	}
}

// Whatever the terminal answers to a repeat, only a verdict about the payment
// may free the sale (contract, ut-docs PR 8775).
func TestNoRefusalOnARetryFreesTheSale(t *testing.T) {
	frees := map[string]bool{"declined": true, "card_declined": true, "insufficient_funds": true, "expired_card": true, "pin_required": true,
		"cancelled": true, "cancelled_on_terminal": true, "reader_timeout": true, "payment_failed": true}
	for name, breakIt := range map[string]func(r *rig){
		"wrong password":  func(r *rig) { r.settings["password"] = "111111" },
		"bad password":    func(r *rig) { r.settings["password"] = "x" },
		"no address":      func(r *rig) { r.settings["terminal1.host"] = "" },
		"public address":  func(r *rig) { r.settings["terminal1.host"] = "8.8.8.8" },
		"other currency":  func(r *rig) { r.settings["currency"] = "gbp" },
		"terminal gone":   func(r *rig) { r.settings["terminal1.port"] = "1" },
		"repeat refused":  func(r *rig) { r.terms[0].Set(func(c *sim.Config) { c.NoRepeat = true }) },
		"nothing on file": func(r *rig) {},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Offline})
			wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
			breakIt(r)
			a := r.authorize("s1", 1000)
			if a.Exit == 0 || frees[a.str("decline_code")] {
				t.Fatalf("a repeat freed the sale: %s", a.Raw)
			}
		})
	}
}

func TestApprovedThenAbortIsUnknown(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.AbortAfterStatus})
	a := r.authorize("s1", 1000)
	if a.Exit == 0 || (a.str("decline_code") != "outcome_unknown" && a.str("decline_code") != "payment_failed") {
		t.Fatalf("answer: %s", a.Raw)
	}
	if strings.Contains(a.Raw, "cancelled") {
		t.Fatalf("an approval that ended in an abort was called cancelled: %s", a.Raw)
	}
}

// A wrong PIN is a 04 0F with result 55; the customer types again and a second
// 04 0F decides.
func TestWrongPINThenRightPINIsApproved(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.WrongPIN})
	wantApproved(t, r.authorize("s1", 1000))
}

// Storage that does not keep the record: nothing is sent.
func TestNothingIsSentWhenTheRecordCannotBeKept(t *testing.T) {
	for _, mode := range []string{"error", "silent"} {
		r := newRig(t, sim.Config{Outcome: sim.Approved})
		ref := sold(t, r, "s0", 1000)
		r.kv.lose = mode
		if a := r.authorize("s1", 1000); a.Exit == 0 || r.terms[0].AuthRequests() != 1 {
			t.Fatalf("%s: payment sent without a record: %s", mode, a.Raw)
		}
		wantDecline(t, r.refundCall("x", 1000, false, leg(ref, 1000, nil)), "refund_storage_error")
		if n := len(r.terms[0].Refunds()); n != 0 {
			t.Fatalf("%s: refund sent without a record", mode)
		}
	}
}

// Storage that cannot be read is not the same as no record.
func TestUnreadableStorageNeverChargesAgain(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	wantApproved(t, r.authorize("s1", 1000))
	r.kv.unreadable = true
	if a := r.authorize("s1", 1000); a.Exit == 0 || r.terms[0].AuthRequests() != 1 {
		t.Fatalf("auths %d: %s", r.terms[0].AuthRequests(), a.Raw)
	}
}

func TestRefundWithLostCompletionIsSettled(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: sim.LostCompletion, NoRepeat: true})
	r.settleOn()
	ref := sold(t, r, "s1", 2000)
	l := leg(ref, 2000, nil)
	wantDecline(t, r.refundCall("x", 800, false, l), "outcome_unknown")
	r.terms[0].Set(func(c *sim.Config) { c.NoRepeat, c.RefundOutcome = false, "" })
	wantApproved(t, r.refundCall("x", 800, false, l))
	if got := r.terms[0].Refunds(); len(got) != 1 {
		t.Fatalf("refunds on the terminal: %v", got)
	}
}

// A refund needs the customer's card (2.15), so it can outlast the call. The
// repeat reads the running one instead of starting another.
func TestRefundStillRunningIsResumed(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 2000)
	r.terms[0].Set(func(c *sim.Config) { c.Delay = 1200 * time.Millisecond })
	l := leg(ref, 2000, nil)
	wantDecline(t, r.refundCall("x", 800, false, l), "outcome_unknown")
	wantApproved(t, r.refundCall("x", 800, false, l))
	if got := r.terms[0].Refunds(); len(got) != 1 {
		t.Fatalf("refunds on the terminal: %v", got)
	}
}

func TestLostReversalIsSettledByItsOriginalTrace(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: sim.LostStatus, NoRepeat: true})
	r.settleOn()
	ref := sold(t, r, "s1", 1500)
	l := leg(ref, 1500, nil)
	wantDecline(t, r.refundCall("x", 1500, true, l), "outcome_unknown")
	r.terms[0].Set(func(c *sim.Config) { c.NoRepeat = false })
	wantApproved(t, r.refundCall("x", 1500, true, l)) // the last transaction names our trace in BMP 37
	if n := r.terms[0].Count(0x06, 0x30); n != 1 {
		t.Fatalf("reversal sent %d times", n)
	}
}

func TestRefundRefusals(t *testing.T) {
	for out, code := range map[sim.Outcome]string{sim.Declined: "refund_denied", sim.Abort: "refund_denied", sim.Locked: "refund_denied",
		sim.Busy: "terminal_busy", sim.PaperOut: "refund_not_sent", sim.LostStatus: "outcome_unknown", sim.Offline: "outcome_unknown"} {
		r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: out})
		ref := sold(t, r, "s1", 2000)
		wantDecline(t, r.refundCall("x", 800, false, leg(ref, 2000, nil)), code)
	}
}

// One leg paid back, the next one refused: refund_partial, and the repeat only
// sends the missing leg.
func TestRefundPartial(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, TerminalID: "22222222"})
	a := r.authorize("s1", 1000)
	b := r.call("payment.zvt.authorize", "s2", map[string]any{"amount": 1000, "currency": "eur", "reader_id": "terminal2"})
	legs := []map[string]any{
		leg(a.str("transaction_ref"), 1000, map[string]any{"refund_amount": 700}),
		leg(b.str("transaction_ref"), 1000, map[string]any{"refund_amount": 500}),
	}
	r.terms[1].Set(func(c *sim.Config) { c.RefundOutcome = sim.Declined })
	wantDecline(t, r.refundCall("x", 1200, false, legs...), "refund_partial")
	r.terms[1].Set(func(c *sim.Config) { c.RefundOutcome = "" })
	wantApproved(t, r.refundCall("x", 1200, false, legs...))
	if len(r.terms[0].Refunds()) != 1 || len(r.terms[1].Refunds()) != 1 {
		t.Fatalf("refunds %v %v", r.terms[0].Refunds(), r.terms[1].Refunds())
	}
}

// Many refunds later the open one is still on file: it is never sent again.
func TestAnOpenRefundIsNeverPushedOut(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: sim.LostStatus})
	ref := sold(t, r, "s1", 90000)
	l := leg(ref, 90000, nil)
	wantDecline(t, r.refundCall("open", 100, false, l), "outcome_unknown")
	r.terms[0].Set(func(c *sim.Config) { c.RefundOutcome = "" })
	smallKeysRefund(t)
	start := time.Now()
	r.host.Now = func() time.Time { return start.Add(keepAge + time.Hour) } // old enough to make room, if it were closed
	for i, n := 0, 0; n < 42; i++ {                                         // all in the key that holds the open one
		id := "r" + strconv.Itoa(i)
		if refundsKey(id) != refundsKey("open") {
			continue
		}
		n++
		if a := r.refundCall(id, 100, false, l); a.Exit != 0 && a.str("decline_code") != "refund_storage_error" {
			t.Fatalf("%s", a.Raw)
		}
	}
	n := len(r.terms[0].Refunds())
	wantDecline(t, r.refundCall("open", 100, false, l), "outcome_unknown")
	if got := len(r.terms[0].Refunds()); got != n {
		t.Fatal("the open refund was sent again")
	}
}

// Two tills, one terminal: the second one is told to wait and sends nothing.
func TestTerminalBusyWithAnotherTill(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 400 * time.Millisecond, Exclusive: true})
	other := newRig(t, sim.Config{})
	other.settings, other.host.Setting = r.settings, r.host.Setting
	other.tcp.allowed = nil
	done := make(chan answer, 1)
	go func() { done <- r.authorize("a", 1000) }()
	time.Sleep(150 * time.Millisecond)
	wantDecline(t, other.authorize("b", 2000), "terminal_busy")
	wantApproved(t, <-done)
	if n, sum := r.terms[0].OpenTotal(); n != 1 || sum != 1000 {
		t.Fatalf("terminal booked %d / %d", n, sum)
	}
}

// A second sale on this till while the first one is still being read must not
// cut the first one off.
func TestSecondSaleDoesNotCutARunningPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 500 * time.Millisecond})
	done := make(chan answer, 1)
	go func() { done <- r.authorize("a", 1000) }()
	time.Sleep(200 * time.Millisecond)
	wantDecline(t, r.authorize("b", 2000), "terminal_busy")
	wantApproved(t, <-done)
}

// Nobody read the socket for a while and the approval waited in it. The terminal
// got no acknowledgement in time and may have taken the payment back (2.2.8): an
// acknowledgement we send now makes nothing final.
func TestAnApprovalFoundTooLateIsNotTrusted(t *testing.T) {
	for _, reversed := range []bool{true, false} {
		r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 1100 * time.Millisecond, AutoReverse: reversed})
		r.settleOn()
		r.host.LateAfter = 500 * time.Millisecond
		wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
		time.Sleep(900 * time.Millisecond) // the terminal waits 300 ms for our answer
		a := r.authorize("s1", 1000)
		want := "outcome_unknown"
		if reversed {
			want = "payment_failed" // its last transaction is the reversal of ours
		}
		wantDecline(t, a, want)
	}
}

// The terminal still has the card and may be about to reverse. Its last
// transaction is not the last word yet.
func TestLostCompletionWaitsForAReadyTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion, StatusCode: 0xDC})
	r.settleOn()
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	r.terms[0].Set(func(c *sim.Config) { c.StatusCode = 0 })
	wantApproved(t, r.authorize("s1", 1000))
}

// The host stopped the event between "result stored" and "result acknowledged".
// A completion read later does not make that result final.
func TestAStoredButUnacknowledgedResultIsNotFinal(t *testing.T) {
	for _, acked := range []bool{false, true} {
		r := newRig(t, sim.Config{})
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				_, _ = c.Write([]byte{0x06, 0x0F, 0x00})
			}
		}()
		r.setHostFor(1, ln)
		r.settings["t3_seconds"] = "2"
		term := r.host.terminalAt(1)
		handle, err := r.host.openLink(term, time.Second, saleOwner("s1"), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		a := attempt{ID: "s1", Slot: 1, Amount: 1000, Addr: term.Addr(), Handle: handle, State: statePending, At: time.Now().Unix(),
			Seen: &seenInfo{Amount: 1000, Receipt: 101, HasRcpt: true, Trace: 41, TermID: "12345678", Date: "1224", Acked: acked}}
		if err := r.host.putAttempt(a); err != nil {
			t.Fatal(err)
		}
		got := r.authorize("s1", 1000)
		if acked {
			wantApproved(t, got)
		} else {
			wantDecline(t, got, "outcome_unknown")
		}
	}
}

func smallKeysRefund(t *testing.T) {
	old := maxKeyBytes
	maxKeyBytes = 4000
	t.Cleanup(func() { maxKeyBytes = old })
}

// settleOn allows deciding from the terminal's last transaction, at once.
func (r *rig) settleOn() {
	r.settings["settle_by_last_transaction"] = "true"
	r.host.AckGrace = time.Nanosecond
}

// By default a refund whose end was lost stays unknown, and the terminal is
// not asked.
func TestALostRefundStaysUnknownByDefault(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: sim.LostCompletion})
	r.host.AckGrace = time.Nanosecond // only the setting keeps the terminal from being asked
	l := leg(sold(t, r, "s1", 2000), 2000, nil)
	wantDecline(t, r.refundCall("x", 800, false, l), "outcome_unknown")
	wantDecline(t, r.refundCall("x", 800, false, l), "outcome_unknown")
	if n := r.terms[0].Count(0x06, 0x20); n != 0 || len(r.terms[0].Refunds()) != 1 {
		t.Fatalf("06 20 x%d, refunds %d", n, len(r.terms[0].Refunds()))
	}
}

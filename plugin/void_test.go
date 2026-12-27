package plugin

import (
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// A full refund of today's payment as the till sends it with "void": true
// (ut-docs#8965): the payment is reversed (06 30). A refund to the card (06 31)
// is never sent instead of it.

func (r *rig) voidCall(id string, amount int64, l map[string]any) answer {
	return r.call("payment.zvt.refund", id, map[string]any{"amount": amount, "currency": "eur", "void": true,
		"original_payments": []map[string]any{l}})
}

// nothingBack fails when the terminal got a 06 31.
func (r *rig) nothingBack(t *testing.T) {
	t.Helper()
	if r.terms[0].Count(0x06, 0x31) != 0 {
		t.Fatal("a refund to the card was sent instead of the reversal")
	}
}

func TestVoidReversesTheWholePayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	sold(t, r, "s2", 1500) // a later payment of the same amount stays
	wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)))
	s := r.terms[0].Sales()
	if !s[0].Reversed || s[1].Reversed {
		t.Fatalf("sales on the terminal: %+v", s)
	}
	wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil))) // the same request again
	if n := r.terms[0].Count(0x06, 0x30); n != 1 {
		t.Fatalf("06 30 sent %d times", n)
	}
	// and nothing is left to refund on that payment
	wantDecline(t, r.refundCall("r1", 1500, false, leg(ref, 1500, nil)), declineInvalidRefund)
	r.nothingBack(t)
}

func TestVoidOfAPartIsRefused(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	wantDecline(t, r.voidCall("v1", 500, leg(ref, 1500, nil)), declineInvalidRefund)
	if r.terms[0].Count(0x06, 0x30) != 0 {
		t.Fatal("a part was reversed")
	}
	r.nothingBack(t)
}

// The day end was done on the terminal: it says so by refusing, nothing moves,
// and the till hears the one code that lets it offer a refund to the card.
func TestVoidAfterTheDayEnd(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.terms[0].DayEnd(false)
	wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), declineVoidNotPossible)
	r.nothingBack(t)
	// the refund to the card is another request, and it goes out once
	wantApproved(t, r.refundCall("r1", 1500, false, leg(ref, 1500, nil)))
	wantApproved(t, r.refundCall("r1", 1500, false, leg(ref, 1500, nil)))
	if got := r.terms[0].Refunds(); len(got) != 1 {
		t.Fatalf("refunds %v", got)
	}
	// after it the payment is paid back: a reversal is refused before it is sent
	n := r.terms[0].Count(0x06, 0x30)
	wantDecline(t, r.voidCall("v2", 1500, leg(ref, 1500, nil)), declineInvalidRefund)
	if r.terms[0].Count(0x06, 0x30) != n {
		t.Fatal("reversed after the refund")
	}
}

// The receipt numbers started again after a day end: number 101 is now another
// customer's payment, of the same amount. It must never be reversed.
func TestVoidNeverHitsAnotherPaymentWithTheSameNumber(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.terms[0].DayEnd(true)
	for i := 0; i < 101; i++ {
		r.terms[0].OtherTill(1500)
	}
	later := sold(t, r, "s2", 700) // ours, with a number that is already behind the first
	_ = later
	s := r.terms[0].Sales()
	if s[0].Receipt != s[101].Receipt {
		t.Fatalf("setup: receipts %d and %d", s[0].Receipt, s[101].Receipt)
	}
	a := r.voidCall("v1", 1500, leg(ref, 1500, nil))
	if a.Exit == 0 {
		t.Fatalf("approved: %s", a.Raw)
	}
	if r.terms[0].Sales()[101].Reversed {
		// The terminal cannot tell them apart. The plugin sees it afterwards
		// (BMP 37) and must not call it done.
		wantDecline(t, a, declineOutcomeUnknown)
	}
	r.nothingBack(t)
}

func TestVoidRestartedNumbersAreSeenBeforeSending(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	sold(t, r, "s0", 900)
	ref := sold(t, r, "s1", 1500)
	r.terms[0].DayEnd(true)
	r.terms[0].OtherTill(1500) // number 1, behind ours
	wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), declineVoidNotPossible)
	if r.terms[0].Count(0x06, 0x30) != 0 {
		t.Fatal("06 30 sent although the numbers started again")
	}
	// The last transaction alone does not show it any more, our own later one does.
	r2 := newRig(t, sim.Config{Outcome: sim.Approved})
	ref = sold(t, r2, "s1", 1500)
	r2.terms[0].DayEnd(true)
	sold(t, r2, "s2", 1500) // number 1
	for i := 0; i < 120; i++ {
		r2.terms[0].OtherTill(1500)
	}
	wantDecline(t, r2.voidCall("v1", 1500, leg(ref, 1500, nil)), declineVoidNotPossible)
	if r2.terms[0].Count(0x06, 0x30) != 0 {
		t.Fatal("06 30 sent although our own later payment has a lower number")
	}
}

// Without the terminal's last transaction nothing shows that the number is
// still this payment's: not sent.
func TestVoidNeedsTheLastTransaction(t *testing.T) {
	for name, set := range map[string]func(*sim.Config){
		"refused": func(c *sim.Config) { c.NoRepeat = true },
		"silent":  func(c *sim.Config) { c.SilentRepeat = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Approved})
			ref := sold(t, r, "s1", 1500)
			r.terms[0].Set(set)
			r.settings["t3_seconds"] = "2"
			r.host.Gate, r.host.Margin = 6*time.Second, 600*time.Millisecond
			wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), declineVoidNotPossible)
			if r.terms[0].Count(0x06, 0x30) != 0 {
				t.Fatal("06 30 sent")
			}
			r.nothingBack(t)
		})
	}
}

func TestVoidAfterADeclinedPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.terms[0].SetOutcome(sim.Declined) // its last transaction carries no receipt number
	wantDecline(t, r.authorize("s2", 500), declineGeneric)
	wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)))
}

func TestVoidOfAnotherTerminalsOrYesterdaysPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	other := strings.Replace(ref, "zvt1:12345678", "zvt1:99999999", 1)
	wantDecline(t, r.voidCall("a", 1500, leg(other, 1500, nil)), declineVoidNotPossible)
	p := strings.Split(ref, ":")
	p[2] = time.Now().AddDate(0, 0, -1).Format("20060102")
	wantDecline(t, r.voidCall("b", 1500, leg(strings.Join(p, ":"), 1500, nil)), declineVoidNotPossible)
	if r.terms[0].Count(0x06, 0x30) != 0 {
		t.Fatal("06 30 sent")
	}
}

// Cancelled by hand on the terminal before: the money is back already, so the
// answer must not lead to a second refund.
func TestVoidOfAPaymentAlreadyReversedOnTheTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	r.terms[0].ReverseByHand(101)
	wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), declineAlreadyRefunded)
	r.nothingBack(t)
}

// Every other end of a reversal: what is not certain stays unknown, and a repeat
// never sends anything again.
func TestVoidEndings(t *testing.T) {
	for _, c := range []struct {
		out    sim.Outcome
		code   string
		repeat string // "" = the repeat is sent and approved
	}{
		{sim.Declined, declineVoidNotPossible, ""},
		{sim.Abort, declineRefundDenied, ""},
		{sim.Busy, declineTerminalBusy, ""},
		{sim.LostStatus, declineOutcomeUnknown, declineOutcomeUnknown},
		{sim.LostCompletion, declineOutcomeUnknown, declineOutcomeUnknown},
		{sim.NoAck, declineOutcomeUnknown, declineOutcomeUnknown},
		{sim.AbortAfterStatus, declineOutcomeUnknown, declineOutcomeUnknown},
	} {
		t.Run(string(c.out), func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Approved})
			ref := sold(t, r, "s1", 1500)
			r.settings["t3_seconds"] = "2"
			r.host.Gate, r.host.Margin = 6*time.Second, 600*time.Millisecond
			r.terms[0].Set(func(s *sim.Config) { s.RefundOutcome = c.out })
			wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), c.code)
			r.terms[0].Set(func(s *sim.Config) { s.RefundOutcome = sim.Approved })
			sent := r.terms[0].Count(0x06, 0x30)
			a := r.voidCall("v1", 1500, leg(ref, 1500, nil))
			if c.repeat == "" {
				wantApproved(t, a)
			} else {
				wantDecline(t, a, c.repeat)
				if r.terms[0].Count(0x06, 0x30) != sent {
					t.Fatal("the repeat sent it again")
				}
				// and a refund to the card under another id cannot slip past it
				wantDecline(t, r.refundCall("r1", 1500, false, leg(ref, 1500, nil)), declineInvalidRefund)
			}
			r.nothingBack(t)
		})
	}
}

// The till's payment amount includes the customer's tip (payments.amount,
// ut-docs#2975): a payment with a tip that the till takes back by itself was
// refused as a part of a larger one, and stayed charged.
func TestReversalOfAPaymentWithATip(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Tip})
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	l := leg(a.str("transaction_ref"), 1100, map[string]any{"tip_amount": 100})
	wantApproved(t, r.refundCall("rev", 1100, true, l))
	if n, _ := r.terms[0].OpenTotal(); n != 0 {
		t.Fatal("still charged")
	}
	// and a refund never pays back more than the payment took
	r2 := newRig(t, sim.Config{Outcome: sim.Tip})
	a = r2.authorize("s1", 1000)
	l = leg(a.str("transaction_ref"), 1100, map[string]any{"tip_amount": 100})
	wantDecline(t, r2.refundCall("x", 1200, false, l), declineInvalidRefund)
}

// Somebody cancelled the payment on the terminal by hand. The customer has the
// money back, so no refund of it may go out any more, whoever asks (review F1).
func TestVoidOfAPaymentCancelledByHand(t *testing.T) {
	for name, c := range map[string]struct {
		code  byte
		later bool // another payment came after the cancellation
	}{
		"B4":                   {0xB4, true},
		"B4, last transaction": {0xB4, false},
		"B5, last transaction": {0xB5, false}, // the code says only "not possible"
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Approved, ReversedCode: c.code})
			ref := sold(t, r, "s1", 1500)
			r.terms[0].ReverseByHand(r.terms[0].Sales()[0].Receipt)
			if c.later {
				sold(t, r, "s2", 1500)
			}
			for _, id := range []string{"v1", "v1", "v2"} { // a repeat is no approval
				wantDecline(t, r.voidCall(id, 1500, leg(ref, 1500, nil)), declineAlreadyRefunded)
			}
			wantDecline(t, r.refundCall("r1", 1500, false, leg(ref, 1500, nil)), declineAlreadyRefunded)
			wantDecline(t, r.refundCall("r2", 500, false, leg(ref, 1500, nil)), declineAlreadyRefunded)
			noTotal := leg(ref, 1500, nil)
			delete(noTotal, "amount")
			if a := r.refundCall("r3", 1500, false, noTotal); a.Exit == 0 {
				t.Fatalf("approved: %s", a.Raw)
			}
			r.nothingBack(t)
		})
	}
}

// Another payment was cancelled by hand: this one is still voided.
func TestVoidWhenAnotherPaymentWasCancelledByHand(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 1500)
	sold(t, r, "s2", 1500)
	r.terms[0].ReverseByHand(r.terms[0].Sales()[1].Receipt)
	wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)))
}

// The terminal refuses the question for its last transaction. Busy and a wrong
// password say nothing about the payment: no offer of a refund to the card (F2).
func TestVoidSaysWhyTheQuestionWasRefused(t *testing.T) {
	for code, want := range map[byte]string{0x9C: declineTerminalBusy, 0x6C: declineInvalidPassword, 0x83: declineVoidNotPossible} {
		r := newRig(t, sim.Config{Outcome: sim.Approved})
		ref := sold(t, r, "s1", 1500)
		r.terms[0].Set(func(c *sim.Config) { c.RepeatCode = code })
		wantDecline(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)), want)
		if r.terms[0].Count(0x06, 0x30) != 0 {
			t.Fatalf("%X: 06 30 sent", code)
		}
		r.terms[0].Set(func(c *sim.Config) { c.RepeatCode = 0 })
		wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil))) // nothing is kept of it
		r.nothingBack(t)
	}
}

// The last transaction names this payment in BMP 37, but the payment was not
// cancelled: it is still voided, and nothing blocks it later (review of 9fef69a, H1, H2).
func TestVoidIsNotBlockedByATransactionThatOnlyNamesThePayment(t *testing.T) {
	for name, c := range map[string]struct {
		result byte
		step   int64
	}{
		"a cancellation that the terminal refused":         {0x6F, 1},
		"the payment itself, with its own trace in BMP 37": {0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: sim.Approved})
			ref := sold(t, r, "s1", 1500)
			r.terms[0].RepeatAs(c.result, c.step, r.terms[0].Sales()[0].Trace)
			wantApproved(t, r.voidCall("v1", 1500, leg(ref, 1500, nil)))
			if n := r.terms[0].Count(0x06, 0x30); n != 1 || !r.terms[0].Sales()[0].Reversed {
				t.Fatalf("06 30 sent %d times, sales %+v", n, r.terms[0].Sales())
			}
			r.nothingBack(t)
		})
	}
}

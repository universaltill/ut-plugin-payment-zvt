package plugin

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// What the terminal refuses before it starts is a plain answer: no money moved,
// and the same sale may be sent again once the cause is gone.
func TestARefusedCommandFreesTheSale(t *testing.T) {
	for out, code := range map[sim.Outcome]string{sim.PaperOut: "printer_not_ready", sim.Busy: "terminal_busy"} {
		r := newRig(t, sim.Config{Outcome: out})
		wantDecline(t, r.authorize("s1", 1000), code)
		r.terms[0].SetOutcome(sim.Approved)
		wantApproved(t, r.authorize("s1", 1000))
		if n, sum := r.terms[0].OpenTotal(); n != 1 || sum != 1000 {
			t.Fatalf("%s: booked %d, %d", code, n, sum)
		}
	}
}

// A manager enters another device's address. That device has a last payment with
// the same amount, receipt and trace: its answer says nothing about ours.
func TestAnotherDeviceIsNeverAskedAboutOurPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostCompletion, NoRepeat: true})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	other := r.addTerminal(1, sim.Config{Outcome: sim.Approved}) // slot 1 now points there
	wantApproved(t, r.authorize("s2", 1000))
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if n := other.Count(0x06, 0x20); n != 0 {
		t.Fatalf("asked the other device %d times", n)
	}
}

func TestASocketOfTheOldAddressIsClosed(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 1200 * time.Millisecond})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if r.tcp.open() != 1 {
		t.Fatal("the payment was not kept")
	}
	r.addTerminal(1, sim.Config{Outcome: sim.Approved})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if r.tcp.open() != 0 {
		t.Fatal("the old socket is still open")
	}
}

// Time ran out in the middle of a message. The next call would start reading in
// the wrong place and could take data for a result.
func TestHalfAMessageIsNotReadOn(t *testing.T) {
	r := newRig(t, sim.Config{})
	r.rawTerminal(0x01, []byte{0x80, 0, 0, 0x04, 0x0F, 0x09, 0x27})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if n := r.tcp.open(); n != 0 {
		t.Fatalf("%d sockets kept\n%s", n, r.logText())
	}
}

// The terminal says "refunded" but names another amount: not a clean refund.
func TestARefundOfAnotherAmountIsUnknown(t *testing.T) {
	for amount, want := range map[byte]string{0x05: "", 0x04: "outcome_unknown"} { // 5.00 asked
		r := newRig(t, sim.Config{Outcome: sim.Approved})
		ref := sold(t, r, "s1", 5000)
		r.rawTerminal(0x31, []byte{0x80, 0, 0, 0x04, 0x0F, 0x09, 0x27, 0x00, 0x04, 0, 0, 0, 0, amount, 0, 0x06, 0x0F, 0})
		a := r.refundCall("r1", 500, false, leg(ref, 5000, map[string]any{"reader_id": "terminal1"}))
		if want == "" {
			wantApproved(t, a)
		} else {
			wantDecline(t, a, want)
		}
	}
}

// rawTerminal puts a device in slot 1 that takes the login and answers the
// money command 06 <instr> with these bytes, whatever we say to them.
func (r *rig) rawTerminal(instr byte, reply []byte) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				buf := make([]byte, 512)
				for {
					n, err := c.Read(buf)
					if err != nil {
						return
					}
					switch got := buf[:n]; { // our 80 00 00 may come in the same read
					case bytes.HasPrefix(got, []byte{0x06, 0x00}):
						_, _ = c.Write([]byte{0x80, 0, 0, 0x06, 0x0F, 0})
					case bytes.Contains(got, []byte{0x06, instr}):
						_, _ = c.Write(reply)
					}
				}
			}()
		}
	}()
	r.setHostFor(1, ln)
}

// Once a refund is open, no refusal of a repeat may say "not refunded": the
// till would let the cashier pay the customer a second time.
func TestARefusedRepeatDoesNotCloseAnOpenRefund(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, RefundOutcome: sim.LostStatus})
	l := leg(sold(t, r, "s1", 5000), 5000, nil)
	wantDecline(t, r.refundCall("r1", 500, false, l), "outcome_unknown")
	r.settings["password"] = "12"
	wantDecline(t, r.refundCall("r1", 500, false, l), "outcome_unknown")
	r.settings["password"] = "987654"
	r.settings["currency"] = "gbp"
	wantDecline(t, r.refundCall("r1", 500, false, l), "outcome_unknown")
}

// 0.1.x left refunds in "sending" without anything to check them with.
func TestAnOpenRefundOfTheOldVersionIsNotSentAgain(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ref := sold(t, r, "s1", 5000)
	if err := r.host.put(oldRefundsKey, []refundRec{{ID: "r1", Legs: []legRec{{Ref: ref, Amount: 500, State: legSending}}}}); err != nil {
		t.Fatal(err)
	}
	wantDecline(t, r.refundCall("r1", 500, false, leg(ref, 5000, nil)), "outcome_unknown")
	if n := len(r.terms[0].Refunds()); n != 0 {
		t.Fatalf("%d refunds sent", n)
	}
}

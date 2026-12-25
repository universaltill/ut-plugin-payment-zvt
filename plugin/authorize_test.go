package plugin

import (
	"net"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

var refRe = regexp.MustCompile(`^zvt1:\d{8}:\d{8}:\d{6}:\d{4}$`)

func TestAuthorizeApproved(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	a := r.authorize("req-1", 1999)
	wantApproved(t, a)
	if !refRe.MatchString(a.str("transaction_ref")) || len(a.str("transaction_ref")) > 128 {
		t.Fatalf("bad transaction_ref %q", a.str("transaction_ref"))
	}
	if a.str("masked_pan") != "****1111" || a.str("terminal_id") != "12345678" {
		t.Fatalf("card fields: %s", a.Raw)
	}
	if a.F["amount"] != float64(1999) || a.str("provider") != "zvt" {
		t.Fatalf("answer: %s", a.Raw)
	}
	if got := r.terms[0].AuthRequests(); got != 1 {
		t.Fatalf("terminal saw %d authorisations", got)
	}
	if n := r.tcp.open(); n != 0 {
		t.Fatalf("%d handles left open after an approval", n)
	}
	// no PAN anywhere the plugin can write
	for name, text := range map[string]string{"answer": a.Raw, "logs": r.logText(), "storage": r.kv.dump()} {
		if strings.Contains(text, testPAN) || strings.Contains(text, "411111111111") {
			t.Fatalf("full PAN leaked into %s", name)
		}
	}
	if strings.Contains(r.kv.dump(), "987654") || strings.Contains(r.logText(), "987654") {
		t.Fatal("the terminal password reached storage or logs")
	}
}

func TestAuthorizeSameRequestIDAfterApprovalDoesNotChargeAgain(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	a := r.authorize("req-1", 500)
	b := r.authorize("req-1", 500)
	wantApproved(t, b)
	if a.str("transaction_ref") != b.str("transaction_ref") || r.terms[0].AuthRequests() != 1 {
		t.Fatalf("a repeat charged again: %s / %s, auths=%d", a.Raw, b.Raw, r.terms[0].AuthRequests())
	}
}

func TestAuthorizeOutcomes(t *testing.T) {
	cases := []struct {
		name   string
		o      sim.Outcome
		amount int64
		code   string
	}{
		{"declined", sim.Declined, 1000, declineGeneric},
		{"abort", sim.Abort, 1000, declineCancelled},
		{"offline closes before 80 00 is unknown, the command was written", sim.Offline, 1000, declineOutcomeUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, sim.Config{Outcome: c.o})
			a := r.authorize("req-1", c.amount)
			wantDecline(t, a, c.code)
			if n := r.tcp.open(); n != 0 {
				t.Fatalf("%d handles left open", n)
			}
			if got := r.attempts(1); c.code != declineOutcomeUnknown && len(got) != 0 {
				t.Fatalf("a definite decline left an attempt record: %+v", got)
			}
		})
	}
}

func TestAuthorizeTimeoutAfterAckIsUnknownAndKeepsHandle(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout})
	a := r.authorize("req-1", 1000)
	wantDecline(t, a, declineOutcomeUnknown)
	if n := r.tcp.open(); n != 1 {
		t.Fatalf("the handle must stay open for a resume, open=%d", n)
	}
	b := r.authorize("req-1", 1000)
	wantDecline(t, b, declineOutcomeUnknown)
	if got := r.terms[0].AuthRequests(); got != 1 {
		t.Fatalf("a retry sent a second authorisation (%d)", got)
	}
}

func TestAuthorizeResumeAfterGateResolvesToApproved(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 1200 * 1e6}) // 1.2 s > gate - margin
	a := r.authorize("req-1", 2500)
	wantDecline(t, a, declineOutcomeUnknown)
	b := r.authorize("req-1", 2500)
	wantApproved(t, b)
	if got := r.terms[0].AuthRequests(); got != 1 {
		t.Fatalf("terminal saw %d authorisations, want 1", got)
	}
	if n := r.tcp.open(); n != 0 {
		t.Fatalf("handle not closed after the resume resolved: %d", n)
	}
	// and it is resolved from now on
	c := r.authorize("req-1", 2500)
	if c.str("transaction_ref") != b.str("transaction_ref") {
		t.Fatalf("resolved attempt answered differently: %s vs %s", b.Raw, c.Raw)
	}
}

func TestAuthorizeLostStatusIsUnknownNeverApprovedNeverDeclined(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostStatus})
	a := r.authorize("req-1", 1000)
	wantDecline(t, a, declineOutcomeUnknown)
	b := r.authorize("req-1", 1000)
	wantDecline(t, b, declineOutcomeUnknown)
	if got := r.terms[0].AuthRequests(); got != 1 {
		t.Fatalf("retry of an unknown attempt charged again (%d)", got)
	}
	if n := r.tcp.open(); n != 0 {
		t.Fatalf("dead handle kept: %d", n)
	}
}

// A tip typed in on the terminal is inside its amount (1F36) and is reported.
func TestTipOnTheTerminalIsReported(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Tip})
	for i := 0; i < 2; i++ {
		a := r.authorize("req-1", 1000)
		wantApproved(t, a)
		if a.F["amount"] != float64(1000) || a.F["tip_amount"] != float64(100) {
			t.Fatalf("answer: %s", a.Raw)
		}
	}
}

func TestSaleCardRefusesAnotherAmount(t *testing.T) {
	h := Host{}
	si := &zvtInfo{Amount: 900, TerminalID: "12345678", HasReceipt: true, Receipt: 1, Trace: 1}
	if _, err := h.saleCard(si, 1000); err == nil {
		t.Fatal("900 taken for 1000")
	}
	si.Amount, si.Tip, si.HasTip = 1100, 50, true
	if _, err := h.saleCard(si, 1000); err == nil {
		t.Fatal("1100 with a tip of 50 taken for 1000")
	}
}

func TestAuthorizeInvalidInputsDoNotConnect(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	goodHost, goodPort := r.settings["terminal1.host"], r.settings["terminal1.port"]
	restore := func() { r.settings["terminal1.host"], r.settings["terminal1.port"] = goodHost, goodPort }
	wantDecline(t, r.authorize("a", 0), declineInvalidAmount)
	wantDecline(t, r.authorize("a", -5), declineInvalidAmount)
	wantDecline(t, r.authorize("a", 1000000000000), declineInvalidAmount)
	for _, h := range []string{"8.8.8.8", "terminal.local", "http://192.168.1.5", "169.254.169.254", "192.168.1.5:20007"} {
		r.settings["terminal1.host"] = h
		wantDecline(t, r.authorize("b-"+h, 1000), declineInvalidReader)
	}
	restore()
	r.settings["terminal1.port"] = "70000"
	wantDecline(t, r.authorize("c", 1000), declineInvalidReader)
	r.settings["terminal1.port"] = "x"
	wantDecline(t, r.authorize("d", 1000), declineInvalidReader)
	r.settings["terminal1.host"] = ""
	wantDecline(t, r.authorize("e", 1000), declineNotConfigured)
	r.settings["password"] = "12"
	restore()
	wantDecline(t, r.authorize("f", 1000), declineInvalidPassword)
	if got := r.tcp.opened(); len(got) != 0 {
		t.Fatalf("connected despite invalid input: %v", got)
	}
	if r.terms[0].AuthRequests() != 0 {
		t.Fatal("terminal saw an authorisation")
	}
}

func TestAuthorizeCurrency(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.settings["currency"] = "gbp"
	a := r.call("payment.zvt.authorize", "x", map[string]any{"amount": 100, "currency": "eur"})
	wantDecline(t, a, declineCurrencyMismatch)
	b := r.call("payment.zvt.authorize", "y", map[string]any{"amount": 100, "currency": "xyz"})
	wantDecline(t, b, declineCurrencyMismatch)
	r.settings["currency"] = "auto"
	c := r.call("payment.zvt.authorize", "z", map[string]any{"amount": 100, "currency": "xyz"})
	wantDecline(t, c, declineCurrencyUnsupported)
	if r.terms[0].AuthRequests() != 0 {
		t.Fatal("a currency decline reached the terminal")
	}
}

func TestTwoTerminalsAndReaderID(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, TerminalID: "22222222"})
	a := r.call("payment.zvt.authorize", "a", map[string]any{"amount": 100, "currency": "eur", "reader_id": "terminal2"})
	wantApproved(t, a)
	if a.str("terminal_id") != "22222222" || r.terms[0].AuthRequests() != 0 || r.terms[1].AuthRequests() != 1 {
		t.Fatalf("wrong terminal used: %s", a.Raw)
	}
	b := r.authorize("b", 100) // no reader_id: first configured
	if b.str("terminal_id") != "11111111" {
		t.Fatalf("default terminal: %s", b.Raw)
	}
	c := r.call("payment.zvt.authorize", "c", map[string]any{"amount": 100, "currency": "eur", "reader_id": "terminal3"})
	wantDecline(t, c, declineInvalidReader)
	d := r.call("payment.zvt.authorize", "d", map[string]any{"amount": 100, "currency": "eur", "reader_id": " terminal1"})
	wantDecline(t, d, declineInvalidReader)
	if r.terms[0].AuthRequests() != 1 || r.terms[1].AuthRequests() != 1 {
		t.Fatal("an invalid reader id fell back to another terminal")
	}
	// the same address on both slots: the second is unusable
	r.settings["terminal2.host"], r.settings["terminal2.port"] = r.settings["terminal1.host"], r.settings["terminal1.port"]
	e := r.call("payment.zvt.authorize", "e", map[string]any{"amount": 100, "currency": "eur", "reader_id": "terminal2"})
	wantDecline(t, e, declineInvalidReader)
}

func TestNewAttemptClosesStaleHandleOfSameTerminal(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout})
	wantDecline(t, r.authorize("one", 1000), declineOutcomeUnknown)
	if r.tcp.open() != 1 {
		t.Fatal("setup: handle not kept")
	}
	wantDecline(t, r.authorize("two", 2000), declineOutcomeUnknown)
	if n := r.tcp.open(); n != 1 {
		t.Fatalf("one live handle per terminal: open=%d", n)
	}
	// the first attempt can no longer be resumed: unknown, no new charge
	before := r.terms[0].AuthRequests()
	wantDecline(t, r.authorize("one", 1000), declineOutcomeUnknown)
	if r.terms[0].AuthRequests() != before {
		t.Fatal("the stale attempt sent another authorisation")
	}
}

func TestStorageStaysBounded(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	for i := 0; i < 300; i++ {
		wantApproved(t, r.authorize("sale-"+strconv.Itoa(i), int64(100+i)))
	}
	if n := len(r.kv.m); n > 100 { // 16 record keys per terminal, 64 socket keys, a few more
		t.Fatalf("storage grew to %d keys: %v", n, r.kv.dump())
	}
	if l := r.attempts(1); len(l) != 300 { // all of them are younger than a day
		t.Fatalf("attempts = %d, want 300", len(l))
	}
	for k, v := range r.kv.m {
		if len(v) > maxKeyBytes {
			t.Fatalf("%s holds %d bytes", k, len(v))
		}
	}
}

// Nothing listening: the connection is refused, nothing was written, so this
// (and only this kind of failure) is a plain decline.
func TestNothingListeningIsUnreachable(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	r.settings["terminal1.port"] = strconv.Itoa(port)
	wantDecline(t, r.authorize("x", 1000), declineUnreachable)
	if len(r.attempts(1)) != 0 {
		t.Fatal("attempt record left behind")
	}
}

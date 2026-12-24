package plugin

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// fast makes the plugin's clock run 60 times faster than the test: a wait of
// 285 s takes under 5 s.
func (r *rig) fast() {
	start := time.Now()
	r.host.Now = func() time.Time { return start.Add(time.Since(start) * 60) }
	r.host.Gate, r.host.Margin = 0, 0
	r.tcp.speed = 60
	r.settings["t3_seconds"] = "20"
}

func (r *rig) pay(id string, amount, wait int64) answer {
	return r.call("payment.zvt.authorize", id, map[string]any{"amount": amount, "currency": "eur", "authorize_wait_seconds": wait})
}

func (r *rig) status(id string, amount int64) answer {
	return r.call("payment.zvt.status", "q", map[string]any{"op": "status", "kind": "authorize", "authorize_request_id": id, "amount": amount, "currency": "eur"})
}

func (r *rig) cancel(id string) answer {
	return r.call("payment.zvt.cancel", "c", map[string]any{"authorize_request_id": id, "method": "card_zvt"})
}

func wantStatus(t *testing.T, a answer, outcome, progress string) {
	t.Helper()
	if a.Exit != 0 || a.str("outcome") != outcome || a.str("progress") != progress {
		t.Fatalf("want %s/%s, got exit %d %s", outcome, progress, a.Exit, a.Raw)
	}
}

// The 30 s limit of card #7411: a customer who needs two minutes gets them.
func TestLongWaitFollowsTheCustomer(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 2 * time.Second}) // 120 s on the plugin's clock
	r.fast()
	wantApproved(t, r.pay("s1", 1000, 285))
	// a till that sends no value stops the call at 30 s: the plugin is back before that
	r2 := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 2 * time.Second})
	r2.fast()
	began := r2.host.now()
	wantDecline(t, r2.authorize("s1", 1000), "outcome_unknown")
	if took := r2.host.now().Sub(began); took > 29*time.Second {
		t.Fatalf("answered after %v, the till stops at 30 s", took)
	}
	if n := r2.terms[0].Count(0x06, 0xB0); n != 0 {
		t.Fatalf("a short call stopped the payment itself (%d)", n)
	}
}

func TestWaitIsBounded(t *testing.T) {
	h := Host{}
	for in, want := range map[int64]time.Duration{0: 30 * time.Second, -5: 30 * time.Second, 165: 165 * time.Second, 9000: 300 * time.Second} {
		end, ctx := h.times(in)
		if d := time.Until(end); d > want || d < want-time.Second || end.Sub(ctx.deadline) != 5*time.Second {
			t.Errorf("wait %d: %v", in, d)
		}
	}
}

// Nobody pays: the plugin stops the payment on the terminal before the till's
// time is up, and says so only because the terminal confirmed it.
func TestEndOfTheWaitStopsThePayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout, HonourAbort: true})
	r.fast()
	began := r.host.now()
	wantDecline(t, r.pay("s1", 1000, 285), "reader_timeout")
	if took := r.host.now().Sub(began); took < 250*time.Second || took > 280*time.Second {
		t.Fatalf("stopped after %v", took)
	}
	// a terminal that ignores the stop: unknown, and the payment is still followed
	r2 := newRig(t, sim.Config{Outcome: sim.Timeout})
	r2.fast()
	wantDecline(t, r2.pay("s1", 1000, 120), "outcome_unknown")
	if r2.terms[0].Count(0x06, 0xB0) == 0 || r2.tcp.open() != 1 {
		t.Fatalf("06 B0 x%d, sockets %d", r2.terms[0].Count(0x06, 0xB0), r2.tcp.open())
	}
}

func TestCashierCancelsARunningPayment(t *testing.T) {
	for _, honour := range []bool{true, false} {
		r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 2500 * time.Millisecond, HonourAbort: honour})
		done := make(chan answer, 1)
		r.host.Gate = 6 * time.Second
		go func() { done <- r.authorize("s1", 1000) }()
		time.Sleep(300 * time.Millisecond)
		if a := r.cancel("another-payment"); a.Exit != 0 {
			t.Fatalf("cancel: %+v", a)
		}
		time.Sleep(1200 * time.Millisecond)
		if n := r.terms[0].Count(0x06, 0xB0); n != 0 {
			t.Fatal("the cancel of another payment stopped this one")
		}
		if a := r.cancel("s1"); a.Exit != 0 || a.F["ok"] != true {
			t.Fatalf("cancel: %+v", a)
		}
		a := <-done
		if honour {
			wantDecline(t, a, "cancelled")
			if n, _ := r.terms[0].OpenTotal(); n != 0 {
				t.Fatal("cancelled but booked")
			}
		} else {
			wantApproved(t, a) // the terminal went on: the payment is real
		}
		if r.terms[0].Count(0x06, 0xB0) == 0 {
			t.Fatal("no 06 B0 sent")
		}
		if a := r.cancel("s1"); a.Exit != 0 || r.terms[0].Count(0x06, 0xB0) > 3 {
			t.Fatalf("a cancel when nothing is pending: %+v", a)
		}
	}
}

// The till stopped waiting and the sale was left: the customer must not be able
// to pay the old amount afterwards.
func TestCancelOfAPaymentNobodyReads(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout, HonourAbort: true})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	r.host.Gate = 4 * time.Second
	if a := r.cancel("s1"); a.Exit != 0 {
		t.Fatalf("%+v", a)
	}
	if r.terms[0].Count(0x06, 0xB0) != 1 || r.tcp.open() != 0 {
		t.Fatalf("06 B0 x%d, sockets %d", r.terms[0].Count(0x06, 0xB0), r.tcp.open())
	}
	wantStatus(t, r.status("s1", 1000), "not_found", "")
}

func TestCancelBeforeThePaymentIsSent(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.cancel("s1")
	wantDecline(t, r.authorize("s1", 1000), "cancelled")
	if n := r.terms[0].AuthRequests(); n != 0 {
		t.Fatalf("%d payments sent", n)
	}
}

func TestStatusWhileThePaymentRuns(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 700 * time.Millisecond})
	done := make(chan answer, 1)
	go func() { done <- r.authorize("s1", 1000) }()
	time.Sleep(400 * time.Millisecond)
	before := r.kv.dump()
	a := r.status("s1", 1000)
	wantStatus(t, a, "pending", "on_machine")
	if a.str("terminal_message") != "waiting_host" {
		t.Fatalf("message: %s", a.Raw)
	}
	if len(before) == 0 || r.terms[0].Count(0x06, 0x20) != 0 {
		t.Fatal("the look asked the terminal while a customer is paying")
	}
	wantApproved(t, <-done)
	b := r.status("s1", 1000)
	wantStatus(t, b, "approved", "")
	if b.F["amount"] != float64(1000) || b.str("transaction_ref") == "" {
		t.Fatalf("%s", b.Raw)
	}
	wantStatus(t, r.status("s1", 999), "pending", "") // never an approval for another amount
}

func TestStatusVerdicts(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostStatus})
	wantStatus(t, r.status("never", 1000), "not_found", "")
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	wantStatus(t, r.status("s1", 1000), "pending", "")
	r.kv.unreadable = true
	wantStatus(t, r.status("never", 1000), "pending", "") // not readable is not "not found"
	r.kv.unreadable = false
	wantStatus(t, r.call("payment.zvt.status", "q", map[string]any{"kind": "capture", "authorize_request_id": "never"}), "pending", "")

	// the answer of a finished payment was lost on the way to the till
	p := newRig(t, sim.Config{Outcome: sim.Approved, Delay: 1200 * time.Millisecond})
	wantDecline(t, p.authorize("s1", 1000), "outcome_unknown")
	wantStatus(t, p.status("s1", 1000), "approved", "")
	if n := p.terms[0].AuthRequests(); n != 1 {
		t.Fatalf("%d payments", n)
	}
}

// smallKeys makes a record key hold only a few payments.
func smallKeys(t *testing.T) {
	old := maxKeyBytes
	maxKeyBytes = 1200 // about six payments
	t.Cleanup(func() { maxKeyBytes = old })
}

// sameKey returns n request ids whose records share the key of like.
func sameKey(like string, n int) []string {
	var out []string
	for i := 0; len(out) < n; i++ {
		if id := like + "-" + strconv.Itoa(i); attemptsKey(1, id) == attemptsKey(1, like) {
			out = append(out, id)
		}
	}
	return out
}

// Records older than a day make room; from then on "no record" is no proof.
func TestStatusNotFoundOnlyWhenNothingWasDropped(t *testing.T) {
	smallKeys(t)
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	wantApproved(t, r.authorize("s0", 100))
	ids := sameKey("s0", 20)
	wantStatus(t, r.status(ids[19], 100), "not_found", "")
	start := time.Now()
	r.host.Now = func() time.Time { return start.Add(keepAge + time.Hour) }
	for _, id := range ids[:10] { // fills the key: s0, older than a day, gives way; later ones are refused
		if a := r.authorize(id, 100); a.Exit != 0 && a.str("decline_code") != "storage_error" {
			t.Fatalf("%s", a.Raw)
		}
	}
	wantStatus(t, r.status(ids[19], 100), "pending", "")
}

// Within a day nothing is pushed out: a full record refuses the next payment.
func TestOpenPaymentsAreNotPushedOut(t *testing.T) {
	smallKeys(t)
	r := newRig(t, sim.Config{Outcome: sim.Offline})
	sent := 0
	for _, id := range sameKey("s", 20) {
		a := r.authorize(id, 100)
		if a.str("decline_code") == "storage_error" {
			break
		}
		wantDecline(t, a, "outcome_unknown")
		sent++
	}
	if n := r.terms[0].AuthRequests(); n != sent || sent == 0 || sent == 20 {
		t.Fatalf("%d payments sent, %d answered unknown", n, sent)
	}
	start := time.Now()
	r.host.Now = func() time.Time { return start.Add(keepAge + time.Hour) } // unclear ones are kept the next day too
	wantDecline(t, r.authorize(sameKey("s", 21)[20], 100), "storage_error")
}

// The host stopped an event in the middle: its sockets are closed by the next
// one, or four of them would block card payments until a restart.
func TestSocketsOfAStoppedEventAreClosed(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	for i := 0; i < 4; i++ {
		if _, err := r.host.openLink(r.host.terminalAt(1), time.Second, "sale:dead", time.Now().Add(-time.Second)); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	wantApproved(t, r.authorize("s1", 1000))
	if n := r.tcp.open(); n != 0 {
		t.Fatalf("%d sockets left", n)
	}
}

// After a restart the host counts handles from 0 again: the number on file is
// now somebody else's socket, with a payment of the same amount on it.
func TestAReusedHandleIsNeverReadAsOurs(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout, TerminalID: "11111111"})
	r.addTerminal(2, sim.Config{Outcome: sim.Approved, Delay: 1200 * time.Millisecond, TerminalID: "22222222"})
	wantDecline(t, r.authorize("a", 1000), "outcome_unknown") // parked on handle 0
	r.tcp.mu.Lock()
	for h, c := range r.tcp.conns {
		c.Close()
		delete(r.tcp.conns, h)
	}
	r.tcp.next = 0 // restart
	r.tcp.mu.Unlock()
	b := func() answer {
		return r.call("payment.zvt.authorize", "b", map[string]any{"amount": 1000, "currency": "eur", "reader_id": "terminal2"})
	}
	wantDecline(t, b(), "outcome_unknown") // parked, on handle 0 again
	wantDecline(t, r.authorize("a", 1000), "outcome_unknown")
	wantApproved(t, b())
}

func TestReadersShowWhatTheTerminalSays(t *testing.T) {
	for code, want := range map[byte]string{0x00: "ready", 0x9C: "busy", 0xDF: "busy", 0xCC: "unknown", 0xF0: "unknown", 0x51: "unknown"} {
		r := newRig(t, sim.Config{StatusCode: code})
		a := r.call("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": []string{"terminal1"}})
		if !strings.Contains(a.Raw, `"state":"`+want+`"`) {
			t.Errorf("%02X: %s", code, a.Raw)
		}
	}
}

func TestSlipsOnTheTill(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	if a := r.authorize("s0", 1000); a.str("receipt_text") != "" {
		t.Fatalf("slips although the setting is off: %s", a.Raw)
	}
	r.settings["print_on_till"] = "true"
	a := r.authorize("s1", 1000)
	wantApproved(t, a)
	c, m := a.str("receipt_text"), a.str("merchant_receipt_text")
	if !strings.HasPrefix(c, "KUNDENBELEG") || !strings.HasPrefix(m, "HÄNDLERBELEG") {
		t.Fatalf("copies mixed up: %q / %q", c, m)
	}
	for _, text := range []string{a.Raw, r.logText(), r.kv.dump()} {
		if strings.Contains(text, testPAN) {
			t.Fatal("card number in a slip")
		}
	}
	if b := r.authorize("s1", 1000); b.str("receipt_text") != c {
		t.Fatalf("a repeat lost the slip: %s", b.Raw)
	}
	// The link dies with print lines still open: not final (2.2.8), so unknown.
	r.terms[0].SetOutcome(sim.LostCompletion)
	wantDecline(t, r.authorize("s2", 1000), "outcome_unknown")
}

func TestSlipLimits(t *testing.T) {
	long := zvt.Receipt{Type: 2, Lines: []string{strings.Repeat("ä", 5000)}}
	c, m := splitReceipts([]zvt.Receipt{long, {Type: 1, Lines: []string{"M"}}})
	if len([]rune(c)) != maxReceiptText || m != "M" {
		t.Fatalf("%d %q", len([]rune(c)), m)
	}
	if c, m := splitReceipts([]zvt.Receipt{{Lines: []string{"only"}}}); c != "only" || m != "" {
		t.Fatalf("%q %q", c, m)
	}
}

// Every rule of judge, one at a time: change one field and it must not settle.
func TestJudge(t *testing.T) {
	ours := attempt{Amount: 1000, Seen: &seenInfo{Amount: 1000, Receipt: 7, HasRcpt: true, Trace: 41, TermID: "12345678", Date: "1224", Acked: true}}
	last := zvtInfo{HasResult: true, Amount: 1000, Receipt: 7, HasReceipt: true, Trace: 41, TerminalID: "12345678", Date: "1224"}
	if e := judge(ours, &last); e.kind != endPaid {
		t.Fatalf("our own payment: %+v", e)
	}
	for name, f := range map[string]func(a *attempt, s *seenInfo, l *zvtInfo){
		"not acknowledged": func(a *attempt, s *seenInfo, l *zvtInfo) { s.Acked = false },
		"print lines":      func(a *attempt, s *seenInfo, l *zvtInfo) { a.Print = true },
		"refused then":     func(a *attempt, s *seenInfo, l *zvtInfo) { s.Code = 5 },
		"refused now":      func(a *attempt, s *seenInfo, l *zvtInfo) { l.ResultCode = 5 },
		"no result":        func(a *attempt, s *seenInfo, l *zvtInfo) { l.HasResult = false },
		"receipt":          func(a *attempt, s *seenInfo, l *zvtInfo) { l.Receipt = 8 },
		"no receipt":       func(a *attempt, s *seenInfo, l *zvtInfo) { l.HasReceipt = false },
		"trace":            func(a *attempt, s *seenInfo, l *zvtInfo) { l.Trace = 42 },
		"amount":           func(a *attempt, s *seenInfo, l *zvtInfo) { l.Amount = 999 },
		"terminal":         func(a *attempt, s *seenInfo, l *zvtInfo) { l.TerminalID = "87654321" },
		"date":             func(a *attempt, s *seenInfo, l *zvtInfo) { l.Date = "1223" },
		"no terminal":      func(a *attempt, s *seenInfo, l *zvtInfo) { l.TerminalID, s.TermID = "", "" },
		"a reversal":       func(a *attempt, s *seenInfo, l *zvtInfo) { l.OrigTrace = 40 },
		"nothing seen":     func(a *attempt, s *seenInfo, l *zvtInfo) { a.Seen = nil },
	} {
		a, s, l := ours, *ours.Seen, last
		a.Seen = &s
		f(&a, &s, &l)
		if e := judge(a, &l); e.kind != endUnknown {
			t.Errorf("%s: %+v", name, e)
		}
	}
	taken := last
	taken.OrigTrace, taken.Trace = 41, 42
	if e := judge(ours, &taken); e.kind != endRefused || e.code != "payment_failed" {
		t.Errorf("taken back by the terminal: %+v", e)
	}
	rev := attempt{Amount: 1000, Orig: 41, OrigID: "12345678"}
	if e := judge(rev, &taken); e.kind != endPaid {
		t.Errorf("our reversal: %+v", e)
	}
	for name, l := range map[string]zvtInfo{
		"other trace":    {HasResult: true, Amount: 1000, OrigTrace: 40, TerminalID: "12345678"},
		"the sale":       last,
		"other terminal": {HasResult: true, Amount: 1000, OrigTrace: 41, TerminalID: "87654321"},
		"other amount":   {HasResult: true, Amount: 1, OrigTrace: 41, TerminalID: "12345678"},
		"refused":        {HasResult: true, ResultCode: 5, Amount: 1000, OrigTrace: 41, TerminalID: "12345678"},
	} {
		if e := judge(rev, &l); e.kind != endUnknown {
			t.Errorf("reversal, %s: %+v", name, e)
		}
	}
	if e := judge(ours, nil); e.kind != endUnknown {
		t.Errorf("no last transaction: %+v", e)
	}
}

// --- end of day (ut-docs#1011) ---

func (r *rig) eod(closeID string) []map[string]any {
	r.t.Helper()
	a := r.call("payment.zvt.eod", "e", map[string]any{"op": "close", "close_id": closeID})
	if a.Exit != 0 {
		r.t.Fatalf("a day close must never fail on a terminal: %+v", a)
	}
	var out []map[string]any
	for _, x := range a.F["terminals"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// The example of the card: 426.30 + 119.00 + 259.80 + 12.40 = 817.50.
func TestEndOfDayTotalsByCard(t *testing.T) {
	r := newRig(t, sim.Config{})
	for b, x := range map[byte][2]int64{sim.BrandGirocard: {20, 42630}, sim.BrandMastercard: {6, 11900}, sim.BrandVisa: {10, 25980}, sim.BrandRemaining: {2, 1240}} {
		r.terms[0].Seed(b, int(x[0]), x[1])
	}
	row := r.eod("2026-12-24")[0]
	if row["state"] != "done" || row["total"] != float64(81750) || row["balanced"] != true {
		t.Fatalf("%v", row)
	}
	got := ""
	for _, b := range row["brands"].([]any) {
		m := b.(map[string]any)
		got += m["brand"].(string) + ":" + strconv.Itoa(int(m["count"].(float64))) + ":" + strconv.Itoa(int(m["amount"].(float64))) + " "
	}
	if got != "girocard:20:42630 mastercard:6:11900 visa:10:25980 remaining:2:1240 " {
		t.Fatalf("%s", got)
	}
	// the same day close again: the same totals, and no second cut
	if again := r.eod("2026-12-24")[0]; again["total"] != float64(81750) || r.terms[0].EndOfDays() != 1 {
		t.Fatalf("cuts %d: %v", r.terms[0].EndOfDays(), again)
	}
	if next := r.eod("2026-12-25")[0]; next["state"] != "done" || next["total"] != float64(0) || r.terms[0].EndOfDays() != 2 {
		t.Fatalf("next day: %v", next)
	}
}

func TestEndOfDayNamesEveryTerminalAndEveryFailure(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.LostStatus})
	r.addTerminal(2, sim.Config{Password: "111111"})
	r.terms[0].Seed(sim.BrandVisa, 1, 500)
	rows := r.eod("d1")
	if len(rows) != 2 || rows[0]["state"] != "unknown" || rows[1]["state"] != "failed" {
		t.Fatalf("%v", rows)
	}
	if r.eod("d1")[0]["state"] != "unknown" || r.terms[0].EndOfDays() != 1 {
		t.Fatalf("a lost day end was run again: %d", r.terms[0].EndOfDays())
	}
	r.terms[1].Set(func(c *sim.Config) { c.Password = "987654" })
	if r.eod("d1")[1]["state"] != "done" { // nothing was closed there, so it may be tried again
		t.Fatal("a refused day end cannot be repeated")
	}
}

func TestEndOfDayDoesNotCutAnOpenPayment(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Timeout})
	wantDecline(t, r.authorize("s1", 1000), "outcome_unknown")
	if row := r.eod("d1")[0]; row["state"] != "busy" || r.terms[0].EndOfDays() != 0 || r.tcp.open() != 1 {
		t.Fatalf("%v", row)
	}
}

// A cancel counts once. If the till asks again with the same id, the cashier
// wants the payment after all.
func TestACancelCountsOnce(t *testing.T) {
	r := newRig(t, sim.Config{Outcome: sim.Approved})
	r.cancel("s1")
	wantDecline(t, r.authorize("s1", 1000), "cancelled")
	wantApproved(t, r.authorize("s1", 1000))
}

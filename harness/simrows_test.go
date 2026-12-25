//go:build zvtrows

package harness

// Simulator rows for docs/real-terminal-test-plan.md, run on 2026-12-24 with the
// built plugin.wasm inside the till's real plugin runtime. Test code only.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt/tcpconn"
)

var (
	rowMu    sync.Mutex
	maskedRe = regexp.MustCompile(`"masked_pan":"[^"]*"`)
	digitsRe = regexp.MustCompile(`[0-9]{12,19}`)
	rowsFile = filepath.Join(logDir, "ROWS.log") // appended; run-rows.sh empties it first
)

func clean(s string) string {
	s = maskedRe.ReplaceAllString(s, `"masked_pan":"<not logged>"`)
	return digitsRe.ReplaceAllString(s, "<digits not logged>")
}

// row writes one result line: what was sent, what the terminal saw, what the
// till answered, and the verdict.
func row(t *testing.T, id, sent, terminal, till string, pass bool, why string) {
	t.Helper()
	rowMu.Lock()
	defer rowMu.Unlock()
	_ = os.MkdirAll(logDir, 0o755)
	v := "PASS"
	if !pass {
		v = "FAIL"
	}
	line := fmt.Sprintf("%s | %s | sent: %s | terminal saw: %s | till answered: %s | %s: %s\n", id, t.Name(), sent, terminal, clean(till), v, why)
	f, err := os.OpenFile(rowsFile, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err == nil {
		f.WriteString(line)
		f.Close()
	}
	t.Log(strings.TrimSpace(line))
	if !pass {
		t.Errorf("row %s failed: %s", id, why)
	}
}

func ans(a answer) string {
	return fmt.Sprintf("exit %d after %.1fs %s", a.Exit, a.Took.Seconds(), strings.TrimSpace(a.Raw))
}

func rigReplay(t *testing.T, id, kind string, opts ...func(*replay)) (*hostRig, *replay) {
	t.Helper()
	r := startReplay(t, kind)
	for _, o := range opts {
		o(r)
	}
	h := install(t, id)
	h.set("terminal1.host", r.host)
	h.set("terminal1.port", r.port)
	h.set("password", "123456")
	h.sync()
	return h, r
}

func rigSim(t *testing.T, id string, cfg sim.Config) (*hostRig, *terminalProc) {
	t.Helper()
	cfg.Password = "123456"
	p := startSim(t, cfg)
	h := install(t, id)
	h.terminal(1, p)
	h.set("password", "123456")
	h.sync()
	return h, p
}

func outcome(a answer) string {
	if c := a.str("decline_code"); c != "" {
		return a.str("outcome") + "/" + c
	}
	return a.str("outcome")
}

func refundOf(h *hostRig, id string, amount int64, sale answer, saleAmount int64, reversal bool, saleID string) answer {
	p := map[string]any{"amount": amount, "currency": "eur",
		"original_payments": []map[string]any{{"transaction_ref": sale.str("transaction_ref"), "amount": saleAmount, "tip_amount": 0}}}
	if reversal {
		p["reversal"] = true
		p["authorize_request_id"] = saleID
	}
	return h.fire("payment.zvt.refund", id, p)
}

// ---------------------------------------------------------------- Portalum

func TestRowPortalumPaid(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p1", "portalum")
	a := h.authorize("p1-sale", 2040)
	ok := a.Exit == 0 && a.str("outcome") == "approved" && r.count("06 01") == 1 && a.str("terminal_id") == "28004869"
	row(t, "P1 paid sale (Portalum frames)", "authorize 2040", fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(a), ok,
		"approved once, terminal id and trace read from a status information the plugin's author did not write")
	// the same request id again: answered from the record, nothing sent
	b := h.authorize("p1-sale", 2040)
	row(t, "P1b same request id again", "authorize 2040, same id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		b.str("outcome") == "approved" && r.count("06 01") == 1, "answered from the record, no second 06 01")
	// status of the paid sale
	s := h.fire("payment.zvt.status", "p1-q", map[string]any{"op": "status", "kind": "authorize", "authorize_request_id": "p1-sale", "amount": 2040, "currency": "eur"})
	row(t, "P1c status of the paid sale", "status", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(s), s.str("outcome") == "approved", "status says approved")
	// a refund: this simulator does not know 06 31 and stays silent
	rf := refundOf(h, "p1-refund", 500, a, 2040, false, "")
	row(t, "P8 refund, terminal silent", "refund 500", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(rf),
		rf.str("outcome") != "approved" && r.count("06 31") <= 1, "never approved; one 06 31 at most")
	rf2 := refundOf(h, "p1-refund", 500, a, 2040, false, "")
	row(t, "P8b the same refund again", "refund 500, same id", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(rf2),
		rf2.str("outcome") != "approved" && r.count("06 31") <= 1, "a repeat of the same refund sends no second 06 31")
	st := h.fire("payment.zvt.readers", "p1-r", map[string]any{"op": "state", "readers": []string{"terminal1"}})
	row(t, "P9 terminal state, 05 01 unanswered", "readers state", fmt.Sprintf("05 01 x%d", r.count("05 01")), ans(st),
		!strings.Contains(st.Raw, `"ready"`), "a silent terminal is not called ready")
}

func TestRowPortalumOtherAmount(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p2", "portalum")
	a := h.authorize("p2-sale", 1000)
	row(t, "P2 terminal approves another amount", "authorize 1000 (the terminal answers approved 2040)", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		a.str("outcome") != "approved", "the till must not call 1000 paid when the terminal booked 2040")
	b := h.authorize("p2-sale", 1000)
	row(t, "P2b Pay again", "authorize 1000, same id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		b.str("outcome") != "approved" && r.count("06 01") == 1, "no second 06 01 for the same request id")
}

func TestRowPortalumLostCompletion(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p3", "portalum", func(r *replay) { r.fault["completion"] = "silence" })
	a := h.authorize("p3-sale", 2040)
	row(t, "P3 the 06 0F never arrives, socket open (plan row 3)", "authorize 2040", fmt.Sprintf("06 01 x%d, 06 B0 x%d", r.count("06 01"), r.count("06 B0")), ans(a),
		outcome(a) == "declined/outcome_unknown" && r.count("06 01") == 1 && r.count("06 B0") == 0, "unknown, not approved and not declined; no stop after the acknowledged approval")
	b := h.authorize("p3-sale", 2040)
	row(t, "P3b Pay again after unknown", "authorize 2040, same id", fmt.Sprintf("06 01 x%d, 06 20 x%d, 06 B0 x%d", r.count("06 01"), r.count("06 20"), r.count("06 B0")), ans(b),
		b.str("outcome") != "approved" && r.count("06 01") == 1 && r.count("06 20") == 0 && r.count("06 B0") == 0, "still one 06 01; the last transaction is not asked; no stop")
	s := h.fire("payment.zvt.status", "p3-q", map[string]any{"op": "status", "kind": "authorize", "authorize_request_id": "p3-sale", "amount": 2040, "currency": "eur"})
	row(t, "P3c status after unknown", "status", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(s), s.str("outcome") == "pending", "pending")
}

func TestRowPortalumClosedSocket(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p4", "portalum", func(r *replay) { r.fault["status"] = "close" })
	a := h.authorize("p4-sale", 2040)
	row(t, "P4 socket closed by the terminal while the customer pays (plan row 4/11)", "authorize 2040", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		outcome(a) == "declined/outcome_unknown" && r.count("06 01") == 1, "unknown")
	b := h.authorize("p4-sale", 2040)
	row(t, "P4b Pay again after unknown", "authorize 2040, same id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		outcome(b) == "declined/outcome_unknown" && r.count("06 01") == 1, "still unknown, still one 06 01")
	// what a NEW sale on that terminal does (the till does this only after a manager settled the old one)
	r.set(func(r *replay) { delete(r.fault, "status") })
	c := h.authorize("p4-new", 2040)
	row(t, "P4c a new request id afterwards", "authorize 2040, new id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(c),
		r.count("06 01") == 2, "information: a new id is a new sale and is sent (2 commands in total)")
}

func TestRowPortalumClosedAfterStatus(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p5", "portalum", func(r *replay) { r.fault["completion"] = "close" })
	a := h.authorize("p5-sale", 2040)
	row(t, "P5 socket closed after 04 0F was acknowledged, before 06 0F (plan row 3)", "authorize 2040", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		outcome(a) == "declined/outcome_unknown" && r.count("06 01") == 1, "unknown")
}

func TestRowPortalumSlowLogin(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p6", "portalum", func(r *replay) { r.stall["06 00"] = 4 * time.Second })
	a := h.authorize("p6-sale", 2040)
	row(t, "P6 login answered after 4.5 s (inside T3 = 5 s)", "authorize 2040", fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(a),
		a.str("outcome") == "approved" && r.count("06 01") == 1, "approved once")
	r.set(func(r *replay) { r.stall["06 00"] = 8 * time.Second })
	b := h.authorize("p6-late", 2040)
	row(t, "P6b login answered after 8.5 s (past T3)", "authorize 2040", fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(b),
		b.str("outcome") == "declined" && b.str("decline_code") != "outcome_unknown" && r.count("06 01") == 1, "refused before any payment command (06 01 count unchanged)")
}

func TestRowPortalumTwoAtOnceSameID(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p7", "portalum", func(r *replay) { r.stall["06 00"] = 4 * time.Second })
	var wg sync.WaitGroup
	res := make([]answer, 2)
	for i := range res {
		wg.Add(1)
		go func() { defer wg.Done(); res[i] = h.authorize("p7-same", 2040) }()
	}
	wg.Wait()
	n := 0
	for _, a := range res {
		if a.str("outcome") == "approved" {
			n++
		}
	}
	row(t, "P7 two calls of ONE request id at the same instant, login takes 4.5 s (review finding H2)", "2 x authorize 2040, same id",
		fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(res[0])+" || "+ans(res[1]),
		r.count("06 01") == 1, "exactly one 06 01")
	c := h.authorize("p7-same", 2040)
	row(t, "P7b the same id once more", "authorize 2040, same id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(c),
		r.count("06 01") == 1 && c.str("outcome") == "approved", "approved from the record, one 06 01")
}

func TestRowPortalumTwoAtOnceTwoSales(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p7b", "portalum")
	var wg sync.WaitGroup
	res := make([]answer, 2)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 700 * time.Millisecond)
			res[i] = h.authorize(fmt.Sprintf("p7b-%d", i), 2040)
		}()
	}
	wg.Wait()
	row(t, "P7c two different sales at once on one terminal, same till (plan row 7)", "authorize 2040 twice, two ids, 0.7 s apart",
		fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(res[0])+" || "+ans(res[1]),
		r.count("06 01") == 1 && res[0].str("outcome") == "approved" && outcome(res[1]) == "declined/terminal_busy",
		"the second is refused as busy by the plugin and never reaches the terminal")
}

func TestRowPortalumCancelIgnored(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.p10", "portalum", func(r *replay) { r.cardWait = 6 * time.Second })
	done := make(chan answer, 1)
	go func() { done <- h.authorize("p10-sale", 2040) }()
	time.Sleep(4 * time.Second)
	c := h.fire("payment.zvt.cancel", "p10-x", map[string]any{"authorize_request_id": "p10-sale"})
	a := <-done
	row(t, "P10 cancel on the till, terminal ignores 06 B0 and approves (plan row 5)", "authorize 2040, cancel after 4 s",
		fmt.Sprintf("06 01 x%d, 06 B0 x%d", r.count("06 01"), r.count("06 B0")), "cancel: "+ans(c)+" || payment: "+ans(a),
		a.str("outcome") == "approved", "the approval wins; the till never says cancelled for a booked payment")
}

// ---------------------------------------------------------------- panda

func TestRowPandaAsIs(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a1", "panda")
	a := h.authorize("a1-sale", 1234)
	row(t, "A1 Kotlin simulator as published (it waits 5 s after its own 80 00), T3 = 5 s", "authorize 1234",
		fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(a),
		a.str("outcome") == "approved" && r.count("06 01") == 1 && a.str("terminal_id") == "29001234",
		"approved once: after the terminal's 80 00 the login waits T4, not T3 (PA00P016 5.2.5, 5.2.6; 0.2.0 refused it)")
	h.set("t3_seconds", 10)
	h.sync()
	b := h.authorize("a1-sale2", 1234)
	row(t, "A1b the same with the setting t3_seconds = 10", "authorize 1234", fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(b),
		b.str("outcome") == "approved" && r.count("06 01") == 2 && b.str("terminal_id") == "29001234", "approved once more after a 5 s login")
}

func pandaFast(r *replay) { r.ackTimeout = 300 * time.Millisecond }

func TestRowPandaSaleRefundReversalDayEnd(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a2", "panda", pandaFast)
	st := h.fire("payment.zvt.readers", "a2-r", map[string]any{"op": "state", "readers": []string{"terminal1"}})
	row(t, "A2a terminal state (05 01 answered with 04 0F and an empty 06 0F)", "readers state", fmt.Sprintf("05 01 x%d", r.count("05 01")), ans(st),
		strings.Contains(st.Raw, `"ready"`), "ready")
	a := h.authorize("a2-sale", 1234)
	row(t, "A2b paid sale", "authorize 1234", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		a.str("outcome") == "approved" && r.count("06 01") == 1 && a.str("terminal_id") == "29001234", "approved once")
	rev := refundOf(h, "a2-rev", 1234, a, 1234, true, "a2-sale")
	row(t, "A2c reversal of that sale (plan row 8)", "refund event with reversal:true, 1234", fmt.Sprintf("06 30 x%d, 06 31 x%d", r.count("06 30"), r.count("06 31")), ans(rev),
		rev.str("outcome") == "approved" && r.count("06 30") == 1 && r.count("06 31") == 0, "one 06 30 with the sale's receipt number, approved")
	b := h.authorize("a2-sale2", 1000)
	rf := refundOf(h, "a2-ref", 400, b, 1000, false, "")
	row(t, "A2d part refund of a second sale (plan row 8)", "authorize 1000, then refund 400", fmt.Sprintf("06 01 x%d, 06 31 x%d", r.count("06 01"), r.count("06 31")), ans(b)+" || "+ans(rf),
		b.str("outcome") == "approved" && rf.str("outcome") == "approved" && r.count("06 31") == 1, "one 06 31 of 400, approved")
	rf2 := refundOf(h, "a2-ref", 400, b, 1000, false, "")
	row(t, "A2e the same refund again", "refund 400, same id", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(rf2),
		r.count("06 31") == 1 && rf2.str("outcome") == "approved", "answered from the record, no second 06 31")
	over := refundOf(h, "a2-ref-over", 700, b, 1000, false, "")
	row(t, "A2f refund of more than is left (400 already back of 1000)", "refund 700", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(over),
		over.str("decline_code") == "invalid_refund_amount" && r.count("06 31") == 1, "refused before the terminal: only 600 is left")
	e := h.fire("payment.zvt.eod", "a2-eod", map[string]any{"op": "close", "close_id": "day-1", "eod_wait_seconds": 60})
	row(t, "A2g end of day through the till runtime", "payment.zvt.eod", fmt.Sprintf("06 50 x%d", r.count("06 50")), "err="+fmt.Sprint(e.Err)+" "+ans(e),
		true, "information only: 0.2.0 does not list an end-of-day hook in its manifest")
}

func TestRowPandaDeclinedAndAbort(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a3", "panda", pandaFast, func(r *replay) { r.forced = 0x78 })
	a := h.authorize("a3-declined", 1500)
	row(t, "A3 declined sale (04 0F result 78, then 06 0F)", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		a.str("outcome") == "declined" && a.str("decline_code") != "outcome_unknown" && r.count("06 01") == 1, "declined, not unknown")
	r.set(func(r *replay) { r.forced = 0x6C })
	b := h.authorize("a3-abort", 1500)
	row(t, "A3b abort on the terminal (04 0F result 6C, then 06 0F)", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		b.str("outcome") == "declined" && b.str("decline_code") != "outcome_unknown" && r.count("06 01") == 2, "refused (cancelled), not unknown, not approved")
	r.set(func(r *replay) { r.forced = -1 })
	c := h.authorize("a3-declined", 1500)
	row(t, "A3c Pay again with the declined sale's id", "authorize 1500, id of the declined sale", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(c),
		true, "information only: does a declined request id pay on a second try")
}

func TestRowPandaCancelMidBurst(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a4", "panda", pandaFast, func(r *replay) { r.cardWait = 5 * time.Second })
	done := make(chan answer, 1)
	go func() { done <- h.authorize("a4-sale", 1500) }()
	time.Sleep(4 * time.Second)
	c := h.fire("payment.zvt.cancel", "a4-x", map[string]any{"authorize_request_id": "a4-sale"})
	a := <-done
	time.Sleep(time.Second)
	row(t, "A4 cancel on the till; the terminal approves, then answers the 06 B0 with 80 00 and 06 1E 6C (plan row 5)", "authorize 1500, cancel after 4 s",
		fmt.Sprintf("06 01 x%d, 06 B0 x%d", r.count("06 01"), r.count("06 B0")), "cancel: "+ans(c)+" || payment: "+ans(a),
		a.str("outcome") != "declined" || a.str("decline_code") == "outcome_unknown",
		"the terminal booked the sale: the till may say approved or unknown, never cancelled or declined")
	b := h.authorize("a4-sale", 1500)
	row(t, "A4b the same id again", "authorize 1500, same id", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b), r.count("06 01") == 1, "one 06 01")
}

func TestRowPandaLostAnswerAndClosedSocket(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a6", "panda", pandaFast, func(r *replay) { r.fault["completion"] = "silence" })
	a := h.authorize("a6-lost", 1500)
	row(t, "A6 the 06 0F never arrives, socket open", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		outcome(a) == "declined/outcome_unknown" && r.count("06 01") == 1 && r.count("06 B0") == 0, "unknown; no stop after the acknowledged approval")
	b := h.authorize("a6-lost", 1500)
	row(t, "A6b Pay again after unknown", "authorize 1500, same id", fmt.Sprintf("06 01 x%d, 06 20 x%d", r.count("06 01"), r.count("06 20")), ans(b),
		b.str("outcome") != "approved" && r.count("06 01") == 1, "no second 06 01; not called approved without proof")
	r.set(func(r *replay) { delete(r.fault, "completion"); r.fault["interm"] = "close" })
	c := h.authorize("a6-closed", 1500)
	row(t, "A6c socket closed by the terminal right after its 80 00", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(c),
		outcome(c) == "declined/outcome_unknown" && r.count("06 01") == 2, "unknown")
	r.set(func(r *replay) { delete(r.fault, "interm"); r.fault["ack"] = "close" })
	d := h.authorize("a6-noack", 1500)
	row(t, "A6d socket closed by the terminal before any answer to 06 01", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(d),
		outcome(d) == "declined/outcome_unknown" && r.count("06 01") == 3, "unknown: the command was written, the terminal may have taken it")
}

func TestRowPandaRefundLostAnswer(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.a7", "panda", pandaFast)
	a := h.authorize("a7-sale", 1000)
	r.set(func(r *replay) { r.fault["completion"] = "close" })
	rf := refundOf(h, "a7-ref", 300, a, 1000, false, "")
	row(t, "A7 refund whose 06 0F is lost (plan row 8)", "authorize 1000, refund 300", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(a)+" || "+ans(rf),
		a.str("outcome") == "approved" && rf.str("outcome") != "approved" && r.count("06 31") == 1, "not called approved; one 06 31")
	r.set(func(r *replay) { delete(r.fault, "completion") })
	rf2 := refundOf(h, "a7-ref", 300, a, 1000, false, "")
	row(t, "A7b the same refund again", "refund 300, same id", fmt.Sprintf("06 31 x%d", r.count("06 31")), ans(rf2),
		r.count("06 31") == 1, "an approved-then-lost refund is never sent twice (plan row 8: a refund that books twice is a blocker)")
}

// ---------------------------------------------------------------- minlux

func TestRowMinlux(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.m1", "minlux")
	a := h.authorize("m1-sale", 1000)
	row(t, "M1 terminal refuses: 04 FF 03, then 06 1E 83 (the simulator wants BMP 19 = 40, which the plugin does not send)", "authorize 1000",
		fmt.Sprintf("06 00 x%d, 06 01 x%d", r.count("06 00"), r.count("06 01")), ans(a),
		a.str("outcome") == "declined" && a.str("decline_code") != "outcome_unknown" && r.count("06 01") == 1, "refused, not unknown")
	b := h.authorize("m1-abort", 1001)
	row(t, "M2 abort on the terminal: 04 FF 0A 0A 0D, then 06 1E 6C and no 04 0F (the ending 2.2.9 describes)", "authorize 1001",
		fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		a.str("outcome") == "declined" && b.str("decline_code") != "outcome_unknown" && r.count("06 01") == 2, "refused (cancelled), not unknown")
	r.set(func(r *replay) { r.skipPayType = true })
	c := h.authorize("m1-ok", 18)
	row(t, "M3 approval sequence with 04 FF after the 04 0F and a 06 D3 text block; the simulator always books 0.17", "authorize 18 (the terminal answers approved 17)",
		fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(c),
		c.str("outcome") != "approved" && r.count("06 01") == 3, "all frames read; not called approved because the amount differs")
}

// End of day with the plugin's own protocol client (package zvt, the code inside
// plugin.wasm), run natively: 0.2.0 has no end-of-day hook the till could call.
func TestRowDayEndNativeClient(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"minlux", "panda"} {
		r := startReplay(t, kind)
		if kind == "panda" {
			pandaFast(r)
		}
		conn, err := tcpconn.Dial(fmt.Sprintf("%s:%d", r.host, r.port), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c := zvt.NewClient(conn, zvt.Config{Password: "123456", Currency: 978})
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		regErr := c.Register(ctx, true, false)
		if kind == "panda" { // something to close
			if _, err := c.Authorise(ctx, zvt.AuthOpts{Amount: 1234, Currency: 978}); err != nil {
				t.Logf("panda sale before the day end: %v", err)
			}
		}
		rep, err := c.EndOfDay(ctx)
		cancel()
		conn.Close()
		got := fmt.Sprintf("register err=%v; end of day err=%v", regErr, err)
		pass := err == nil && rep != nil
		if rep != nil {
			got += fmt.Sprintf("; total %d, split read %v, receipts %d-%d, groups %+v, sums match %v, partial %v", rep.Total, rep.HasSplit, rep.Split.ReceiptFrom, rep.Split.ReceiptTo, rep.Split.Brands, rep.Verify() == nil, rep.Partial)
		}
		want := "total and card groups read"
		if kind == "minlux" {
			pass = pass && rep.Total == 17 && rep.HasSplit && rep.Verify() == nil && rep.Split.ReceiptFrom == 1071
		} else {
			pass = pass && rep.Total == 1234
			want = "total read; this simulator sends no BMP 60, so there are no card groups"
		}
		row(t, "E-"+kind+" end of day (06 50), native client (plan row 14)", "06 00, 06 50", fmt.Sprintf("06 50 x%d", r.count("06 50")), got, pass, want)
	}
}

// ---------------------------------------------------------------- our own zvt-sim (not independent)

func TestRowOwnSimAbortOnTerminal(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o1", sim.Config{Outcome: sim.Abort})
	a := h.authorize("o1", 1500)
	row(t, "O1 own zvt-sim: abort on the terminal (06 1E 6C)", "authorize 1500", fmt.Sprintf("06 01 x%d", p.term.AuthRequests()), ans(a),
		a.str("outcome") == "declined" && a.str("decline_code") != "outcome_unknown", "refused (cancelled)")
}

func TestRowOwnSimClosedSocketAndPayAgain(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o2", sim.Config{Outcome: sim.LostStatus})
	a := h.authorize("o2", 1500)
	row(t, "O2 own zvt-sim: the terminal books the sale, then the socket dies before 04 0F (plan row 11)", "authorize 1500",
		fmt.Sprintf("06 01 x%d, booked %d", p.term.AuthRequests(), len(p.term.Sales())), ans(a),
		outcome(a) == "declined/outcome_unknown", "unknown: the customer may have paid")
	p.term.SetOutcome(sim.Approved)
	b := h.authorize("o2", 1500)
	n, sum := p.term.OpenTotal()
	row(t, "O2b own zvt-sim: Pay again with the same id", "authorize 1500, same id",
		fmt.Sprintf("06 01 x%d, booked %d sales worth %d, 06 20 x%d", p.term.AuthRequests(), n, sum, p.term.Count(0x06, 0x20)), ans(b),
		p.term.AuthRequests() == 1 && sum == 1500 && b.str("outcome") != "approved", "one charge of 1500 on the terminal; the till stays at unknown")
}

func TestRowOwnSimNoAnswerAtAll(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o3", sim.Config{Outcome: sim.NoAck})
	a := h.authorize("o3", 1500)
	row(t, "O3 own zvt-sim: the terminal books the sale and never answers, link up", "authorize 1500",
		fmt.Sprintf("06 01 x%d, booked %d", p.term.AuthRequests(), len(p.term.Sales())), ans(a),
		outcome(a) == "declined/outcome_unknown", "unknown")
}

func TestRowOwnSimTwoAtOnce(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o4", sim.Config{Outcome: sim.Approved, Delay: 3 * time.Second, Exclusive: true})
	var wg sync.WaitGroup
	res := make([]answer, 2)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(i) * 500 * time.Millisecond)
			res[i] = h.authorize(fmt.Sprintf("o4-%d", i), 1000+int64(i)*500)
		}()
	}
	wg.Wait()
	n, sum := p.term.OpenTotal()
	row(t, "O4 own zvt-sim: two sales at once on one terminal (plan row 7)", "authorize 1000 and 1500, 0.5 s apart",
		fmt.Sprintf("06 01 x%d, booked %d worth %d", p.term.AuthRequests(), n, sum), ans(res[0])+" || "+ans(res[1]),
		p.term.AuthRequests() == 1 && sum == 1000 && outcome(res[1]) == "declined/terminal_busy", "one charge; the second is refused as busy")
}

func TestRowOwnSimRefundLostAnswer(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o6", sim.Config{Outcome: sim.Approved})
	a := h.authorize("o6-sale", 1000)
	p.term.Set(func(c *sim.Config) { c.RefundOutcome = sim.LostCompletion })
	rf := refundOf(h, "o6-ref", 300, a, 1000, false, "")
	p.term.Set(func(c *sim.Config) { c.RefundOutcome = "" })
	rf2 := refundOf(h, "o6-ref", 300, a, 1000, false, "")
	row(t, "O6 own zvt-sim: refund whose completion is lost, then the same refund again (plan row 8)", "refund 300 twice, same id",
		fmt.Sprintf("refunds booked %v", p.term.Refunds()), ans(rf)+" || "+ans(rf2),
		len(p.term.Refunds()) == 1 && rf.str("outcome") != "approved", "one refund on the terminal; the first answer is not approved")
}

func TestRowOwnSimDayEndEvent(t *testing.T) {
	t.Parallel()
	h, p := rigSim(t, "com.test.zvt.o5", sim.Config{Outcome: sim.Approved})
	p.term.Seed(sim.BrandGirocard, 3, 3000)
	p.term.Seed(sim.BrandVisa, 2, 2500)
	e := h.fire("payment.zvt.eod", "o5-eod", map[string]any{"op": "close", "close_id": "day-1", "eod_wait_seconds": 60})
	row(t, "O5 own zvt-sim: end of day through the till runtime", "payment.zvt.eod", fmt.Sprintf("06 50 x%d", p.term.EndOfDays()), "err="+fmt.Sprint(e.Err)+" "+ans(e),
		true, "information only")
}

// The ending PA00P015 2.2.9 describes for a failed payment (04 0F with a result
// code, then 06 1E). None of the simulators found sends exactly this, so the
// last frame here is the test's own.
func TestRowSpecDeclineEnding(t *testing.T) {
	t.Parallel()
	h, r := rigReplay(t, "com.test.zvt.s1", "panda", pandaFast, func(r *replay) { r.forced = 0x78; r.specEnding = true })
	a := h.authorize("s1-declined", 1500)
	row(t, "S1 declined as 2.2.9 says: 04 0F result 78, then 06 1E 78 (last frame is the test's own)", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(a),
		a.str("outcome") == "declined" && a.str("decline_code") != "outcome_unknown" && r.count("06 01") == 1, "declined, not unknown")
	r.set(func(r *replay) { r.forced = 0x6C })
	b := h.authorize("s1-abort", 1500)
	row(t, "S1b abort on the terminal as 2.2.9 says: 04 0F result 6C, then 06 1E 6C", "authorize 1500", fmt.Sprintf("06 01 x%d", r.count("06 01")), ans(b),
		b.str("outcome") == "declined" && b.str("decline_code") != "outcome_unknown" && r.count("06 01") == 2, "refused (cancelled), not unknown")
}

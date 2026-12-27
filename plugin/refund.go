package plugin

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

var errNotSent = errors.New("the command was not sent")

type planLeg struct {
	Ref      string
	Parsed   zvt.TxnRef
	Total    int64 // what core says the original leg took (0 = unknown)
	Amount   int64 // what to send back
	ReaderID string
}

// planRefund finds the legs to refund. It never guesses: no usable ZVT
// transaction_ref means unknown_original_payment, and with several candidate
// legs and no per-leg allocation from core it refuses rather than pick one.
func planRefund(p payload) ([]planLeg, string) {
	if p.Amount <= 0 || p.Amount > maxAmount {
		return nil, declineInvalidRefund
	}
	var cands []planLeg
	for _, o := range p.OriginalPayments {
		if tr, ok := zvt.ParseTransactionRef(o.TransactionRef); ok {
			// amount is what the card paid, a tip included (payments.amount).
			l := planLeg{Ref: o.TransactionRef, Parsed: tr, Total: o.Amount, ReaderID: o.ReaderID}
			if o.RefundAmount != nil {
				l.Amount = *o.RefundAmount
			} else {
				l.Amount = -1
			}
			cands = append(cands, l)
		}
	}
	if len(cands) == 0 {
		if tr, ok := zvt.ParseTransactionRef(p.TransactionRef); ok {
			cands = []planLeg{{Ref: p.TransactionRef, Parsed: tr, Amount: -1}}
		}
	}
	if len(cands) == 0 {
		return nil, declineUnknownOriginal
	}
	perLeg := false
	for _, l := range cands {
		if l.Amount >= 0 {
			perLeg = true
		}
	}
	var legs []planLeg
	if perLeg {
		var sum int64
		for _, l := range cands {
			if l.Amount > 0 {
				legs = append(legs, l)
				sum += l.Amount
			}
		}
		if sum != p.Amount {
			return nil, declineInvalidRefund
		}
	} else {
		if len(cands) != 1 {
			return nil, declineUnknownOriginal
		}
		legs = cands
		legs[0].Amount = p.Amount
	}
	for _, l := range legs {
		if l.Amount <= 0 || l.Amount > maxAmount || (l.Total > 0 && l.Amount > l.Total) {
			return nil, declineInvalidRefund
		}
	}
	if p.whole() && (len(legs) != 1 || (legs[0].Total > 0 && legs[0].Amount != legs[0].Total)) {
		return nil, declineInvalidRefund
	}
	return legs, ""
}

// terminalForLeg picks the terminal that took the original payment. A reader
// id from core (set server-side from the registry) wins, but a terminal id
// learned from an earlier approval must agree with the reference; with no
// reader id, only a terminal whose learned id equals the reference's is used.
// A reversal addresses a receipt number and a refund goes to whichever
// terminal is asked, so the wrong terminal would act on a different payment.
// A reversal is therefore strict: the reader id alone is not enough, the
// terminal saved in that slot must be known to carry the reference's id
// (nothing learned, e.g. after an address change, refuses it).
func (h Host) terminalForLeg(l planLeg, callReader string, reversal bool) (terminal, string) {
	hint := l.ReaderID
	if hint == "" {
		hint = callReader
	}
	if hint != "" {
		t, ok := h.terminalByReader(hint)
		if !ok {
			return terminal{}, declineInvalidReader
		}
		if tid := h.learned(t.Slot).TermID; tid != l.Parsed.TerminalID && (tid != "" || reversal) {
			h.logf("zvt: refund reference belongs to another terminal than %s", t.ReaderID())
			return terminal{}, declineUnknownOriginal
		}
		return t, h.checkTerminal(t)
	}
	for i := 1; i <= slots; i++ {
		if h.learned(i).TermID == l.Parsed.TerminalID {
			t := h.terminalAt(i)
			return t, h.checkTerminal(t)
		}
	}
	return terminal{}, declineUnknownOriginal
}

// whole: the payment is reversed as a whole (06 30), either because it never
// became a sale (reversal) or as the full refund of today's sale (void).
func (p payload) whole() bool { return p.Reversal || p.Void }

func (h Host) refund(ev event) Result {
	p := ev.Payload
	cur := p.Currency
	end, ctx := h.times(0)
	if ev.ID == "" { // no id, no record, and then a repeat would pay again
		return declined(p.Amount, cur, declineRefundNotSent)
	}
	rec, _, err := h.findRefund(ev.ID)
	if err != nil {
		h.logf("zvt: the refund records cannot be read: %v", err)
		return declined(p.Amount, cur, declineRefundStorage)
	}
	rec.ID = ev.ID
	// no answers a refusal of this call. What an earlier call left open or already
	// paid back is never covered up by it.
	no := func(code string, slip ...zvt.Receipt) Result {
		if p.Void && code == declineUnknownOriginal {
			code = declineVoidNotPossible // not known to be this terminal's payment of today: nothing was sent
		}
		switch {
		case rec.open():
			return unknown(p.Amount, cur, nil)
		case rec.anyDone():
			return declined(p.Amount, cur, declineRefundPartial)
		}
		return declined(p.Amount, cur, code, slip...)
	}
	legs, dc := planRefund(p)
	if dc != "" {
		return no(dc)
	}
	// The cap for all legs at once, before any terminal is reserved: a leg over
	// its cap refuses the whole refund before an earlier leg is sent. Each leg is
	// checked again under its reservation (refundLeg), for two tills at once.
	if dc := h.overRefund(rec, legs); dc != "" {
		return no(dc)
	}
	num, dc := resolveCurrency(h.setting("currency"), p.Currency)
	if dc != "" {
		return no(dc)
	}
	pw, ok := h.password()
	if !ok {
		return no(declineInvalidPassword)
	}
	// The receipt number wraps at 9999 and is not unique over time, so a reversal
	// only ever targets today's payments. One that is already on its way is
	// followed up after midnight too.
	if p.whole() && !rec.open() && legs[0].Parsed.Date != h.now().Format("20060102") {
		h.logf("zvt: reversal refused: the payment is not from today")
		return no(declineUnknownOriginal)
	}
	terms := make([]terminal, len(legs))
	for i, l := range legs {
		if terms[i], dc = h.terminalForLeg(l, p.ReaderID, p.whole()); dc != "" {
			return no(dc)
		}
	}
	var receipts []zvt.Receipt
	// One deadline for the whole event, shared by every leg.
	for i, l := range legs {
		at := firstOf(rec.Legs, func(r legRec) bool { return r.Ref == l.Ref && r.Amount == l.Amount })
		if at >= 0 && rec.Legs[at].State == legDone {
			continue
		}
		e := h.refundLeg(ctx, end, &rec, at, l, terms[i], p, h.config(num, pw))
		switch e.kind {
		case endPaid:
			receipts = append(receipts, e.receipts...)
		case endUnknown:
			return unknown(p.Amount, cur, e.last)
		default:
			if p.Void {
				return no(voidCode(e), e.receipts...)
			}
			return no(refundCode(e), e.receipts...)
		}
	}
	return approved(p.Amount, cur, approvedCard{Ref: legs[0].Ref}, receipts)
}

// overRefund refuses a new leg that would pay back more than its payment took.
// The till core's refund page already refuses this for one leg and for several
// (universal-till internal/pages/refund_page.go, refund.error.payment_exhausted,
// ut-docs#7591; since v0.39.0). This is the plugin's own check for any other way
// a refund event arrives, and for two tills at once: it runs with the terminal
// reserved. Refunds paid back or possibly paid back (sending) count, in every
// record including the 0.1.x key; a record that cannot be read refuses. A leg
// whose total the core did not send is not capped. A payment that was cancelled
// on the terminal by hand (legBefore) has nothing left, whatever the amount.
func (h Host) overRefund(rec refundRec, legs []planLeg) string {
	for _, l := range legs {
		if at := firstOf(rec.Legs, func(r legRec) bool { return r.Ref == l.Ref && r.Amount == l.Amount }); at >= 0 {
			if rec.Legs[at].State == legBefore {
				return declineAlreadyRefunded
			}
			continue
		}
		back, before, err := h.paidBack(l.Ref)
		if err != nil {
			h.logf("zvt: the refund records cannot be read: %v", err)
			return declineRefundStorage
		}
		if before {
			h.logf("zvt: refund refused: the payment was cancelled on the terminal before")
			return declineAlreadyRefunded
		}
		if l.Total > 0 && back+l.Amount > l.Total {
			h.logf("zvt: refund refused: %d back already, %d asked, the payment took %d", back, l.Amount, l.Total)
			return declineInvalidRefund // the contract's "not sent: not possible" (ut-docs PR 8775)
		}
	}
	return ""
}

// paidBack sums the refund legs of ref that were paid back or may have been,
// in every refund record. before: the terminal said it was cancelled earlier.
func (h Host) paidBack(ref string) (sum int64, before bool, err error) {
	keys := []string{oldRefundsKey}
	for i := 0; i < refundBuckets; i++ {
		keys = append(keys, "refunds."+strconv.Itoa(i))
	}
	for _, k := range keys {
		var l []refundRec
		if err := h.get(k, &l); err != nil {
			return 0, false, err
		}
		for _, r := range l {
			for _, g := range r.Legs {
				if g.Ref == ref && (g.State == legDone || g.State == legSending) {
					sum += g.Amount
				}
				before = before || g.Ref == ref && g.State == legBefore
			}
		}
	}
	return sum, before, nil
}

// refundCode maps an ending to the codes the contract lists as a refusal of a
// refund (ut-docs PR 8775). Anything else would count as unknown.
func refundCode(e ending) string {
	if e.kind == endRefused && e.code != declineTerminalBusy && e.code != declineRegistration && e.code != declinePrinter {
		return declineRefundDenied
	}
	switch e.code {
	case declineNoReply:
		return declineUnreachable
	case declineStorage:
		return declineRefundStorage
	case declineNoTime, declinePrinter, declineCancelledByTill:
		return declineRefundNotSent
	}
	return e.code
}

// Codes of chapter 10 that a reversal ends with.
const (
	codeAborted         = 0x6C // answers a wrong password with 84 6C
	codeNotPossible     = 0x83 // function not possible
	codeAlreadyReversed = 0xB4
)

// voidCode is refundCode for a void. void_not_possible lets the till offer a
// refund to the card, so it is only said when the terminal looked at the
// reversal and refused it, or when nothing showed that the receipt number is
// still this payment's. Which refusal means "the day end was done" is not in the
// specification (B5 is only "reversal not possible").
func voidCode(e ending) string {
	switch {
	case e.kind == endRefused && e.raw == codeAlreadyReversed:
		return declineAlreadyRefunded
	case e.kind == endRefused && (e.code == declineGeneric || e.raw == codeNotPossible), e.code == declineVoidNotPossible:
		return declineVoidNotPossible
	}
	return refundCode(e)
}

// stillThisPayment asks, just before a void is sent, whether the receipt number
// can still be this payment's: the numbers may start again after a day end, and
// then the same number is another customer's payment. 06 30 carries the amount
// too, which the terminal compares (2.9), but amounts repeat. The terminal's
// last transaction (06 20) must not lie before this payment, and none of the
// till's own later payments may have a lower number. What is left (other tills'
// payments passed the number again on the same day, one with the same number and
// amount) shows only afterwards, in BMP 37: see refundLeg.
//
// The code is the decline: void_not_possible lets the till offer a refund to the
// card, so a terminal that is busy or refuses the password does not end in it.
func (h Host) stillThisPayment(ctx clockCtx, c *zvt.Client, slot int, ref zvt.TxnRef, amount int64) (code string, why error) {
	last, err := c.LastTransaction(ctx)
	var neg *zvt.NegativeError
	if errors.As(err, &neg) && neg.Code != codeNotPossible { // 83: it does not have the command
		code = refusedCommand(neg.Code)
		if neg.Code == codeAborted {
			code = declineInvalidPassword
		}
		return code, err
	}
	switch {
	case err != nil:
		return declineVoidNotPossible, fmt.Errorf("no last transaction: %v", err)
	case last == nil:
		return declineVoidNotPossible, errors.New("no last transaction")
	case last.TerminalID != "" && last.TerminalID != ref.TerminalID:
		return declineVoidNotPossible, errors.New("another terminal answers")
	case last.Trace < ref.Trace, last.HasReceipt && last.Receipt < ref.Receipt, last.Date != "" && last.Date != ref.Date[4:]:
		return declineVoidNotPossible, errors.New("the terminal's numbers started again")
	case last.Trace == ref.Trace && (last.Amount != amount || !last.HasReceipt || last.Receipt != ref.Receipt):
		return declineVoidNotPossible, errors.New("the last transaction has this trace and is another payment")
	}
	// Only an approved, later transaction of this terminal is a cancellation: a
	// refused one leaves the payment charged, and a terminal may name a payment's
	// own trace in BMP 37.
	if last.ResultCode == 0 && last.TerminalID == ref.TerminalID && last.Trace > ref.Trace && last.OrigTrace == ref.Trace && last.Amount == amount {
		return declineAlreadyRefunded, errors.New("the terminal's last transaction is the reversal of this payment")
	}
	l, err := h.loadAttempts(slot)
	if err != nil {
		return declineRefundStorage, err
	}
	for _, a := range l.List {
		o, ok := zvt.ParseTransactionRef(a.Card.Ref)
		if ok && o.TerminalID == ref.TerminalID && o.Trace > ref.Trace && o.Receipt <= ref.Receipt {
			return declineVoidNotPossible, errors.New("a later payment has a lower number")
		}
	}
	return "", nil
}

// refundLeg pays one leg back, or finds out what became of it. at is its index
// in rec, -1 for a new one. rec is kept in step with the storage.
func (h Host) refundLeg(ctx clockCtx, end time.Time, rec *refundRec, at int, l planLeg, t terminal, p payload, cfg zvt.Config) ending {
	if at < 0 && ctx.Err() != nil {
		return ending{kind: endNotSent, code: declineNoTime}
	}
	if at >= 0 && rec.Legs[at].Op == nil {
		return ending{} // a record of 0.1.x: it holds nothing to check with
	}
	ls, why := h.take(t.Slot, "refund:"+rec.ID, end)
	if why != "" {
		if l, _ := h.running(t.Slot); at >= 0 || l.ID == "refund:"+rec.ID {
			return ending{}
		}
		return ending{kind: endNotSent, code: why}
	}
	defer h.release(t.Slot, ls)
	// Another call with this id may have changed the record since it was read.
	if cur, found, err := h.findRefund(rec.ID); err != nil || (found && cur.At != rec.At) {
		return ending{}
	}
	// The cap is checked with the terminal reserved: another till refunding
	// the same payment holds the same terminal, so its leg is on file by now.
	if at < 0 {
		if dc := h.overRefund(*rec, []planLeg{l}); dc != "" {
			return ending{kind: endNotSent, code: dc}
		}
	}
	op := &attempt{ID: rec.ID, Slot: t.Slot, Amount: l.Amount}
	if p.whole() {
		op.Orig, op.OrigID = l.Parsed.Trace, l.Parsed.TerminalID
	}
	if at >= 0 {
		op = rec.Legs[at].Op
	}
	j := &job{op: op, t: t, owner: fmt.Sprintf("refund:%s:%s:%d", rec.ID, l.Ref, l.Amount), lease: ls, end: end}
	j.save = h.legSaveOf(rec, l, j)
	var e ending
	var unsure error
	var unsureCode string
	if at >= 0 {
		e = h.goOn(ctx, j, cfg)
	} else {
		e = h.start(ctx, j, cfg, func(c *zvt.Client) (*zvt.Result, error) {
			if p.Void {
				if unsureCode, unsure = h.stillThisPayment(ctx, c, t.Slot, l.Parsed, l.Amount); unsure != nil {
					return nil, errNotSent
				}
			}
			if p.whole() {
				return c.Reverse(ctx, zvt.ReversalOpts{Receipt: l.Parsed.Receipt, Amount: &l.Amount})
			}
			return c.Refund(ctx, l.Amount)
		})
	}
	if unsure != nil && e.kind == endNotSent {
		h.logf("zvt: not reversed (%s): %v", unsureCode, unsure)
		e.code = unsureCode
	}
	if e.kind == endPaid && e.info != nil && op.Orig > 0 && e.info.OrigTrace != 0 && e.info.OrigTrace != op.Orig {
		h.logf("zvt: the terminal reversed the payment with trace %d, asked for %d", e.info.OrigTrace, op.Orig)
		e = ending{last: e.info}
	}
	if e.kind == endPaid && e.info != nil && e.info.Amount != 0 && e.info.Amount != l.Amount {
		h.logf("zvt: the terminal paid back %d, asked for %d", e.info.Amount, l.Amount)
		e = ending{last: e.info}
	}
	var err error
	switch e.kind {
	case endPaid:
		err = h.putLeg(rec, legRec{Ref: l.Ref, Amount: l.Amount, State: legDone})
	case endRefused, endNotSent:
		leg := legRec{Ref: l.Ref, Amount: l.Amount} // nothing moved: a repeat may send it
		if p.Void && voidCode(e) == declineAlreadyRefunded {
			leg.State = legBefore
		}
		err = h.putLeg(rec, leg)
	}
	if err != nil {
		h.logf("zvt: could not update the refund record: %v", err)
	}
	return e
}

// legSaveOf puts a leg on file as sending. The first write refuses when another
// call of the same id changed the record since this one read it: it could
// replace a leg that was paid back with "sending" (review of 988aaa5, item 1).
func (h Host) legSaveOf(rec *refundRec, l planLeg, j *job) func() error {
	first := true
	return func() error {
		if first {
			first = false
			cur, found, err := h.findRefund(rec.ID)
			if err != nil {
				return err
			}
			if found && cur.At != rec.At {
				return errFinished
			}
		}
		return h.putLeg(rec, legRec{Ref: l.Ref, Amount: l.Amount, State: legSending, Op: j.op})
	}
}

// putLeg replaces one leg of rec (an empty State removes it) and stores rec. rec
// in memory follows even when the storage fails.
func (h Host) putLeg(rec *refundRec, leg legRec) error {
	had := len(rec.Legs) > 0
	out := []legRec{}
	for _, r := range rec.Legs {
		if r.Ref != leg.Ref || r.Amount != leg.Amount {
			out = append(out, r)
		}
	}
	if leg.State != "" {
		out = append(out, leg)
	}
	rec.Legs, rec.At = out, h.unixNow()
	if !had && len(out) == 0 {
		return nil // was never stored
	}
	return h.putRefund(*rec)
}

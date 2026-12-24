package plugin

import (
	"context"
	"errors"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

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
			l := planLeg{Ref: o.TransactionRef, Parsed: tr, Total: o.Amount + o.TipAmount, ReaderID: o.ReaderID}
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
	if p.Reversal && (len(legs) != 1 || (legs[0].Total > 0 && legs[0].Amount != legs[0].Total)) {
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

func (h Host) refund(ev event) Result {
	p := ev.Payload
	cur := p.Currency
	legs, dc := planRefund(p)
	if dc != "" {
		return declined(p.Amount, cur, dc)
	}
	num, dc := resolveCurrency(h.setting("currency"), p.Currency)
	if dc != "" {
		return declined(p.Amount, cur, dc)
	}
	pw, ok := h.password()
	if !ok {
		return declined(p.Amount, cur, declineInvalidPassword)
	}
	if p.Reversal {
		// The receipt number wraps at 9999 and is not unique over time, so a
		// reversal only ever targets today's payments.
		if legs[0].Parsed.Date != h.now().Format("20060102") {
			h.logf("zvt: reversal refused: the payment is not from today")
			return declined(p.Amount, cur, declineUnknownOriginal)
		}
	}
	terms := make([]terminal, len(legs))
	for i, l := range legs {
		t, dc := h.terminalForLeg(l, p.ReaderID, p.Reversal)
		if dc != "" {
			return declined(p.Amount, cur, dc)
		}
		terms[i] = t
	}

	rec, _ := h.findRefund(ev.ID)
	rec.ID = ev.ID
	state := func(l planLeg) string {
		for _, r := range rec.Legs {
			if r.Ref == l.Ref && r.Amount == l.Amount {
				return r.State
			}
		}
		return ""
	}
	set := func(l planLeg, st string) {
		out := rec.Legs[:0:0]
		for _, r := range rec.Legs {
			if !(r.Ref == l.Ref && r.Amount == l.Amount) {
				out = append(out, r)
			}
		}
		if st != "" {
			out = append(out, legRec{Ref: l.Ref, Amount: l.Amount, State: st})
		}
		rec.Legs = out
		rec.At = h.unixNow()
		h.putRefund(rec)
	}
	// One deadline for the whole event, shared by every leg: the host cuts the
	// guest at its gate, and a guest cut mid-send leaves the leg "sending".
	gate, margin := h.gate()
	ctx := clockCtx{deadline: h.now().Add(gate - margin), now: h.now}
	anyDone := false
	for i, l := range legs {
		switch state(l) {
		case "done":
			anyDone = true
			continue
		case "sending":
			// The terminal may have taken the first send; it has no
			// idempotency key, so it is never sent again.
			return declined(p.Amount, cur, declineRefundUnknown)
		}
		if ctx.Err() != nil {
			// No time left in this event: the leg is not started (and not
			// recorded), so a retry of the same event sends it.
			code := declineRefundNotSent
			if anyDone {
				code = declineRefundUnknown
			}
			return declined(p.Amount, cur, code)
		}
		set(l, "sending")
		if code := h.sendLeg(ctx, terms[i], l, p.Reversal, h.config(num, pw)); code != "" {
			if code != declineRefundUnknown {
				set(l, "") // definitely not sent or refused: nothing moved
			}
			if anyDone {
				// An earlier leg already paid out: core must not read this as
				// "nothing was refunded" (the cashier would pay the rest again).
				code = declineRefundUnknown
			}
			return declined(p.Amount, cur, code)
		}
		anyDone = true
		set(l, "done")
	}
	return approved(p.Amount, cur, approvedCard{Ref: legs[0].Ref})
}

// sendLeg sends one 06 30 (reversal) or 06 31 (refund) and returns "" when the
// terminal approved it.
func (h Host) sendLeg(ctx context.Context, t terminal, l planLeg, reversal bool, cfg zvt.Config) string {
	handle, c, dc := h.connect(ctx, t, cfg)
	if dc != "" {
		return dc
	}
	defer h.TCP.Close(handle)
	var res *zvt.Result
	var err error
	if reversal {
		amt := l.Amount
		res, err = c.Reverse(ctx, zvt.ReversalOpts{Receipt: l.Parsed.Receipt, Amount: &amt})
	} else {
		res, err = c.Refund(ctx, l.Amount)
	}
	switch {
	case err == nil:
	case errors.Is(err, zvt.ErrOutcomeUnknown):
		return declineRefundUnknown
	case errors.Is(err, zvt.ErrNoAck):
		// The command was written. Silence is no proof that the terminal did not
		// take it, and a repeat would refund twice: never "not sent".
		return declineRefundUnknown
	default:
		var neg *zvt.NegativeError
		if errors.As(err, &neg) {
			return declineTerminalBusy
		}
		h.logf("zvt: refund on %s failed before the terminal accepted it: %v", t.ReaderID(), err)
		return declineUnreachable
	}
	switch {
	case res.Aborted:
		return declineGeneric
	case !res.Approved:
		return declineGeneric
	case res.Info.Amount != 0 && res.Info.Amount != l.Amount:
		return declineRefundUnknown // money moved, but not the amount asked for
	}
	return ""
}

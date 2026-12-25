package plugin

import (
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// maxAmount is the largest amount the 6-byte BCD amount field holds.
const maxAmount = 999999999999

// pickTerminal chooses the terminal of a call: the registry's reader_id when
// given (terminal1 / terminal2, strict: a malformed id never falls back to the
// other terminal, which would charge a different device), else the first
// configured one.
func (h Host) pickTerminal(readerID string) (terminal, string) {
	if readerID != "" {
		t, ok := h.terminalByReader(readerID)
		if !ok {
			return terminal{}, declineInvalidReader
		}
		return t, h.checkTerminal(t)
	}
	for i := 1; i <= slots; i++ {
		t := h.terminalAt(i)
		if t.Configured() {
			return t, h.checkTerminal(t)
		}
	}
	return terminal{}, declineNotConfigured
}

func (h Host) checkTerminal(t terminal) string {
	switch {
	case !t.Configured():
		return declineNotConfigured
	case !t.Valid(), h.duplicateOf(t):
		return declineInvalidReader
	}
	return ""
}

func (h Host) authorize(ev event) Result {
	p := ev.Payload
	if p.Amount <= 0 || p.Amount > maxAmount {
		return declined(p.Amount, p.Currency, declineInvalidAmount)
	}
	end, ctx := h.times(p.WaitSeconds)

	// The same request id again: the record comes first, before the settings.
	// The first call may have charged; a password or address changed since then
	// must not turn that into a refusal.
	a, found, _, err := h.findAttempt(ev.ID)
	if err != nil {
		h.logf("zvt: the payment records cannot be read: %v", err)
		return declined(p.Amount, p.Currency, declineStorage)
	}
	if found {
		return h.saleAnswer(p, h.goOnSale(ctx, end, a, p.ReaderID))
	}
	return h.saleAnswer(p, h.newSale(ctx, end, ev))
}

// saleEnd is an ending with the card block of an approval.
type saleEnd struct {
	ending
	card approvedCard
}

func notSent(code string) saleEnd { return saleEnd{ending: ending{kind: endNotSent, code: code}} }

func (h Host) saleAnswer(p payload, e saleEnd) Result {
	switch e.kind {
	case endPaid:
		return approved(p.Amount, p.Currency, e.card, e.receipts)
	case endRefused, endNotSent:
		return declined(p.Amount, p.Currency, e.code, e.receipts...)
	}
	return unknown(p.Amount, p.Currency, e.last)
}

func (h Host) newSale(ctx clockCtx, end time.Time, ev event) saleEnd {
	p := ev.Payload
	t, dc := h.pickTerminal(p.ReaderID)
	if dc != "" {
		return notSent(dc)
	}
	num, dc := resolveCurrency(h.setting("currency"), p.Currency)
	if dc != "" {
		return notSent(dc)
	}
	pw, ok := h.password()
	if !ok {
		return notSent(declineInvalidPassword)
	}
	if ev.ID == "" { // no id, no record, and then a repeat would charge again
		return notSent(declineStorage)
	}
	ls, why := h.take(t.Slot, ev.ID, end)
	if why != "" {
		if l, _ := h.running(t.Slot); l.ID == ev.ID {
			return saleEnd{} // the same payment, being read by another call
		}
		return notSent(why)
	}
	defer h.release(t.Slot, ls)
	if _, found, _, err := h.findAttempt(ev.ID); err != nil || found {
		return saleEnd{} // another call put it on file just now: ask again
	}
	if err := h.letGo(t.Slot, ev.ID); err != nil {
		h.logf("zvt: could not close an older payment: %v", err)
		return notSent(declineStorage)
	}
	j := h.saleJob(&attempt{ID: ev.ID, Slot: t.Slot, Amount: p.Amount}, t, ls, end)
	j.save = h.firstSaveOf(j)
	e := h.start(ctx, j, h.config(num, pw), func(c *zvt.Client) (*zvt.Result, error) {
		return c.Authorise(ctx, zvt.AuthOpts{Amount: p.Amount, Currency: num})
	})
	return h.closeSale(j, e)
}

func (h Host) saleJob(a *attempt, t terminal, ls *lease, end time.Time) *job {
	j := &job{op: a, t: t, owner: saleOwner(a.ID), lease: ls, end: end}
	j.save = func() error { return h.putAttempt(*j.op) }
	if end.Sub(h.now()) >= longWait {
		j.abortAt = end.Add(-abortGrace - defaultMargin)
	}
	return j
}

// firstSaveOf is the save of a new sale: its first write never replaces an
// approval that another call of the same request id put on file meanwhile.
func (h Host) firstSaveOf(j *job) func() error {
	first := true
	return func() error {
		if first {
			first = false
			return h.putAttemptOver(*j.op, false)
		}
		return h.putAttempt(*j.op)
	}
}

// goOnSale answers a payment that is on file. It never sends another one.
func (h Host) goOnSale(ctx clockCtx, end time.Time, a attempt, readerID string) saleEnd {
	if a.State == stateApproved {
		return saleEnd{ending: ending{kind: endPaid, receipts: h.keptReceipts(a)}, card: a.Card}
	}
	t := h.terminalAt(a.Slot) // the payment's own terminal, not this call's
	if readerID != "" && readerID != t.ReaderID() {
		return saleEnd{}
	}
	ls, why := h.take(a.Slot, a.ID, end)
	if why != "" {
		return saleEnd{} // another call is reading it, or the terminal is in use
	}
	defer h.release(a.Slot, ls)
	// The first call may have ended it while this one was waiting for the record.
	cur, found, _, err := h.findAttempt(a.ID)
	if err != nil || !found {
		return saleEnd{}
	}
	if a = cur; a.State == stateApproved {
		return saleEnd{ending: ending{kind: endPaid, receipts: h.keptReceipts(a)}, card: a.Card}
	}
	pw, ok := h.password()
	if !ok {
		pw = defaultPassword // an open socket needs none; the terminal refuses a question with a wrong one
	}
	j := h.saleJob(&a, t, ls, end)
	return h.closeSale(j, h.goOn(ctx, j, h.config(0, pw)))
}

// closeSale brings the record in line with the ending.
func (h Host) closeSale(j *job, e ending) saleEnd {
	switch e.kind {
	case endPaid:
		card, err := h.saleCard(e.info, j.op.Amount)
		if err != nil {
			h.logf("zvt: %v", err)
			j.op.State = stateUnknown
			if err := j.save(); err != nil {
				h.logf("zvt: could not update the record: %v", err)
			}
			return saleEnd{ending: ending{last: e.info}}
		}
		*j.op = attempt{ID: j.op.ID, Slot: j.op.Slot, Addr: j.op.Addr, State: stateApproved, Amount: j.op.Amount, At: h.unixNow(), Card: card}
		if err := j.save(); err != nil {
			// The payment stands. A repeat finds the older record and asks the terminal.
			h.logf("zvt: could not save the approval: %v", err)
		}
		h.keepReceipts(*j.op, e.receipts)
		h.learn(j.op.Slot, card.TerminalID)
		h.logf("zvt: approved %d on %s", j.op.Amount, j.t.ReaderID())
		return saleEnd{ending: e, card: card}
	case endRefused, endNotSent:
		h.dropAttempt(*j.op)
		if h.cancelWanted(j.op.Slot, j.op.ID) { // done with: the same request may be paid later
			if err := h.put(cancelKey(j.op.Slot), nil); err != nil {
				h.logf("zvt: could not clear the cancel: %v", err)
			}
		}
	}
	return saleEnd{ending: e}
}

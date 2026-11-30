package plugin

import (
	"errors"
	"fmt"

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
	cur := p.Currency
	if p.Amount <= 0 || p.Amount > maxAmount {
		return declined(p.Amount, cur, declineInvalidAmount)
	}
	gate, margin := h.gate()
	ctx := clockCtx{deadline: h.now().Add(gate - margin), now: h.now}

	// Same request id again: answer from the record BEFORE looking at the
	// settings. The first attempt may be approved or pending; a manager editing
	// the password, currency or address since must not turn a charged payment
	// into a definite decline. Never charge twice.
	if a, found := h.findAttempt(ev.ID); found {
		switch a.State {
		case stateApproved:
			return approved(a.Amount, cur, a.Card)
		case statePending:
			t := h.terminalAt(a.Slot) // the attempt's own terminal, not this call's
			if !h.live(a) || (p.ReaderID != "" && p.ReaderID != t.ReaderID()) {
				h.logf("zvt: attempt on %s is too old or for another terminal; not resumed", t.ReaderID())
				h.markUnknown(a)
				return declined(p.Amount, cur, declineOutcomeUnknown)
			}
			h.logf("zvt: resuming attempt on %s", t.ReaderID())
			c := zvt.Resume(handleConn{h, a.Handle}, h.config(0, defaultPassword))
			res, err := c.Await(ctx)
			return h.finishAuthorize(ev, t, a.Handle, c, res, err, p.Amount, cur)
		default:
			return declined(p.Amount, cur, declineOutcomeUnknown)
		}
	}

	t, dc := h.pickTerminal(p.ReaderID)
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
	cfg := h.config(num, pw)

	h.closeStale(t.Slot, ev.ID)
	handle, c, dc := h.connect(ctx, t, cfg)
	if dc != "" {
		return declined(p.Amount, cur, dc)
	}
	// Record the attempt BEFORE 06 01 is written: whatever happens next, a
	// cut or a crash leaves a record that a retry resumes.
	h.putAttempt(attempt{ID: ev.ID, Slot: t.Slot, Handle: handle, State: statePending, Amount: p.Amount, At: h.unixNow()})
	opts := zvt.AuthOpts{Amount: p.Amount, Currency: num}
	// 1F1F: mirror of the last receipt number read from a 04 0F; empty if
	// unknown, never 0. UNVERIFIED on the pilot terminals.
	sync := ""
	if r := h.learned(t.Slot).Receipt; r > 0 {
		sync = fmt.Sprintf("%04d", r)
	}
	opts.ReceiptSync = &sync
	res, err := c.Authorise(ctx, opts)
	return h.finishAuthorize(ev, t, handle, c, res, err, p.Amount, cur)
}

// markUnknown turns a pending record into unknown WITHOUT touching its handle:
// the number may name another payment's socket now.
func (h Host) markUnknown(a attempt) {
	h.putAttempt(attempt{ID: a.ID, Slot: a.Slot, State: stateUnknown, Amount: a.Amount, At: a.At})
}

// finishAuthorize turns the client's outcome into the answer and settles the
// attempt record and the handle.
func (h Host) finishAuthorize(ev event, t terminal, handle int32, c *zvt.Client, res *zvt.Result, err error, amount int64, cur string) Result {
	id := ev.ID
	unknown := func(why string) Result {
		h.logf("zvt: outcome unknown on %s: %s", t.ReaderID(), why)
		if c.Pending() {
			h.putAttempt(attempt{ID: id, Slot: t.Slot, Handle: handle, State: statePending, Amount: amount, At: h.unixNow()})
		} else {
			h.TCP.Close(handle)
			h.putAttempt(attempt{ID: id, Slot: t.Slot, State: stateUnknown, Amount: amount, At: h.unixNow()})
		}
		return declined(amount, cur, declineOutcomeUnknown)
	}
	notCharged := func(code string) Result {
		h.TCP.Close(handle)
		h.dropAttempt(id)
		return declined(amount, cur, code)
	}
	switch {
	case err == nil:
	case errors.Is(err, zvt.ErrOutcomeUnknown):
		return unknown(err.Error())
	case errors.Is(err, zvt.ErrNoAck):
		return notCharged(declineNoReply)
	default:
		var neg *zvt.NegativeError
		if errors.As(err, &neg) {
			return notCharged(declineTerminalBusy)
		}
		h.logf("zvt: authorise on %s failed before the terminal accepted it: %v", t.ReaderID(), err)
		return notCharged(declineUnreachable)
	}
	if res.Aborted {
		if res.AbortCode == 0x6C { // UNVERIFIED: believed "cancelled by timeout or abort key"
			return notCharged(declineCancelled)
		}
		return notCharged(declineGeneric)
	}
	if !res.Approved {
		return notCharged(declineGeneric)
	}
	si := res.Info
	if si.Amount != amount {
		return unknown(fmt.Sprintf("approved amount %d differs from requested %d", si.Amount, amount))
	}
	ref, rerr := zvt.BuildTransactionRef(si, h.now())
	if rerr != nil {
		return unknown("no transaction reference can be built")
	}
	card := approvedCard{Ref: ref, Last4: si.PANLast4, TerminalID: si.TerminalID, Trace: si.Trace}
	h.TCP.Close(handle)
	h.putAttempt(attempt{ID: id, Slot: t.Slot, State: stateApproved, Amount: amount, At: h.unixNow(), Card: card})
	h.rememberSale(t.Slot, si.Receipt, si.TerminalID)
	h.logf("zvt: APPROVED %d on %s", amount, t.ReaderID())
	return approved(amount, cur, card)
}

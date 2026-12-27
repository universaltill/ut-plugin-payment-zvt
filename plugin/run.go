package plugin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

type zvtInfo = zvt.StatusInfo

type endKind int

const (
	endUnknown endKind = iota // the zero value: never by accident "refused" or "paid"
	endPaid                   // the terminal confirmed it
	endRefused                // the terminal had the command and says no money moved
	endNotSent                // the command never left
)

// ending is what is known about one money command.
type ending struct {
	kind     endKind
	code     string // decline slug of endRefused and endNotSent
	info     *zvtInfo
	receipts []zvt.Receipt
	last     *zvtInfo // the terminal's last transaction when that did not settle it
	raw      byte     // the terminal's own code of endRefused (chapter 10)
}

// job is one money command on one terminal, on file before it is sent.
type job struct {
	op      *attempt
	t       terminal
	owner   string       // owner name of its socket
	save    func() error // writes op and reads it back
	lease   *lease
	end     time.Time // the host stops this event then
	abortAt time.Time // ask the terminal to stop then; zero = never

	asked     string // why 06 B0 was sent: "cancel" or "time"
	noStop    bool   // the terminal approved and has our acknowledgement: never ask it to stop
	askedAt   time.Time
	checkedAt time.Time
}

const (
	cancelPoll  = time.Second      // how often a running payment looks for a cancel
	abortRepeat = 10 * time.Second // a terminal may refuse 06 B0 in one step and take it in the next
	abortGrace  = 12 * time.Second // time left for the terminal to confirm the stop
)

// clientConfig wires the job into the client's read loop.
func (h Host) clientConfig(j *job, cfg zvt.Config) zvt.Config {
	cfg.OnInfo = func(si *zvtInfo, sent bool) {
		j.op.Seen = seenOf(si, sent, h.now())
		if err := j.save(); err != nil {
			h.logf("zvt: could not save the terminal's answer: %v", err)
		}
	}
	cfg.OnStatus = func(st zvt.IntermediateStatus) {
		if j.lease != nil {
			phase := phaseOnMachine
			if j.asked != "" {
				phase = phaseCancelling
			}
			h.progress(j.op.Slot, j.lease, phase, st.Slug)
		}
	}
	cfg.OnTick = func(c *zvt.Client) {
		h.beat(j.op.Slot, j.lease)
		if !c.Accepted() {
			return
		}
		if j.lease != nil && j.lease.Phase == phaseNotOnMachine {
			h.progress(j.op.Slot, j.lease, phaseOnMachine, j.lease.Text)
		}
		if j.noStop {
			return
		}
		now := h.now()
		switch {
		case !j.abortAt.IsZero() && !now.Before(j.abortAt):
			j.abortAt = time.Time{} // once
			if j.asked == "" {
				j.asked = "time"
			}
		case now.Sub(j.checkedAt) < cancelPoll || (j.asked == "cancel" && now.Sub(j.askedAt) < abortRepeat):
			return
		default:
			j.checkedAt = now
			if !h.cancelWanted(j.op.Slot, j.op.ID) {
				return
			}
			j.asked = "cancel"
		}
		j.askedAt = now
		if err := c.Abort(); errors.Is(err, zvt.ErrApproved) {
			// The terminal approved and has our acknowledgement: a stop is not
			// sent (2.24 does not say what it would undo). The wait goes on.
			h.logf("zvt: %s approved already; no stop is sent (%s)", j.t.ReaderID(), j.asked)
			j.asked, j.noStop = "", true // nothing was asked: the end must not be read as a stop
			return
		} else if err != nil {
			h.logf("zvt: the stop request was not sent: %v", err)
			return
		}
		h.logf("zvt: asked %s to stop (%s)", j.t.ReaderID(), j.asked)
		if j.lease != nil {
			h.progress(j.op.Slot, j.lease, phaseCancelling, j.lease.Text)
		}
	}
	return cfg
}

// start connects, puts the command on file and sends it.
func (h Host) start(ctx context.Context, j *job, cfg zvt.Config, send func(*zvt.Client) (*zvt.Result, error)) ending {
	handle, c, printing, dc := h.connect(ctx, j.t, h.clientConfig(j, cfg), j.owner, j.end)
	if dc != "" {
		return ending{kind: endNotSent, code: dc}
	}
	stop := func(code string) ending {
		h.closeHandle(handle)
		return ending{kind: endNotSent, code: code}
	}
	if h.cancelWanted(j.op.Slot, j.op.ID) {
		return stop(declineCancelledByTill)
	}
	if ctx.Err() != nil {
		return stop(declineNoTime)
	}
	// A call that has already lost the reservation writes nothing: its first
	// write could replace the winner's record (review of 988aaa5, item 2).
	if j.lease != nil {
		if cur, _ := h.running(j.op.Slot); cur.Token != j.lease.Token {
			h.logf("zvt: not sent and nothing written, %s is reserved by another call", j.t.ReaderID())
			h.closeHandle(handle)
			return ending{}
		}
	}
	j.op.Addr, j.op.Handle, j.op.State, j.op.At, j.op.Print = j.t.Addr(), handle, statePending, h.unixNow(), printing
	if err := j.save(); errors.Is(err, errFinished) {
		// Another call of the same request id finished it since this one looked.
		// Nothing was sent; the answer stays unknown and its record stands.
		h.logf("zvt: not sent, another call of %s already finished it", j.op.ID)
		h.closeHandle(handle)
		return ending{}
	} else if err != nil {
		h.logf("zvt: not sent, the record was not kept: %v", err)
		return stop(declineStorage)
	}
	// Storage has no compare-and-set: two events can both believe they reserved
	// the terminal. Whoever wrote last holds it; everyone else stops here.
	if j.lease != nil {
		if cur, _ := h.running(j.op.Slot); cur.Token != j.lease.Token {
			// The other call may be this same request, and the record on file may be its
			// own: never dropped here. Nothing was sent, but this answer stays unknown.
			h.logf("zvt: not sent, %s is now reserved by another call", j.t.ReaderID())
			h.closeHandle(handle)
			return ending{}
		}
	}
	res, err := send(c)
	return h.finish(ctx, j, cfg, handle, c, res, err)
}

// goOn continues a command that is on file: it reads the socket it was left on,
// or asks the terminal for its last transaction. It never sends the command
// again, and nothing the terminal or the settings refuse here counts as an
// answer about the money.
func (h Host) goOn(ctx context.Context, j *job, cfg zvt.Config) ending {
	if j.op.State == statePending && h.owns(j.op.Handle, j.owner) {
		if j.t.Addr() == j.op.Addr {
			h.logf("zvt: going on with the open transaction on %s", j.t.ReaderID())
			_ = h.own(j.op.Handle, j.owner, j.end)
			prior := j.op.Seen.info()
			if prior != nil && !j.op.Seen.Acked {
				prior = nil // we never acknowledged it, so a completion does not make it final
			}
			c := zvt.Resume(handleConn{h, j.op.Handle}, h.clientConfig(j, cfg), prior, h.leftTooLong(j.op))
			if s := j.op.Seen; s != nil && s.Code == 0 {
				// An approval is on file. Our 80 00 may have gone out even if the
				// save saying so did not land: never ask the terminal to stop.
				c.NoStop()
			}
			res, err := c.Await(ctx)
			return h.finish(ctx, j, cfg, j.op.Handle, c, res, err)
		}
		h.closeHandle(j.op.Handle)
	}
	if j.op.State != stateUnknown {
		j.op.State, j.op.Handle = stateUnknown, 0
		if err := j.save(); err != nil {
			h.logf("zvt: could not update the record: %v", err)
		}
	}
	return h.settle(ctx, j, cfg)
}

// leftTooLong: nobody read the socket for longer than a terminal waits for an
// acknowledgement (T3, 5 s, less a margin; At is in whole seconds). An event the
// host stopped has the older At of its start, which errs on the safe side.
func (h Host) leftTooLong(a *attempt) bool {
	limit := h.LateAfter
	if limit <= 0 {
		limit = 3 * time.Second
	}
	return h.now().Sub(time.Unix(a.At, 0)) > limit
}

// finish turns the client's answer into an ending and settles the socket.
func (h Host) finish(ctx context.Context, j *job, cfg zvt.Config, handle int32, c *zvt.Client, res *zvt.Result, err error) ending {
	if errors.Is(err, zvt.ErrOutcomeUnknown) {
		h.logf("zvt: no clear answer from %s: %v", j.t.ReaderID(), err)
		if c.Pending() && c.Clean() {
			// Still running on the terminal: keep the socket for the next event.
			j.op.State, j.op.Handle, j.op.At = statePending, handle, h.unixNow()
			if h.own(handle, j.owner, h.now().Add(parkWindow)) == nil && j.save() == nil {
				return ending{}
			}
		}
		h.closeHandle(handle)
		j.op.State, j.op.Handle = stateUnknown, 0
		if err := j.save(); err != nil {
			h.logf("zvt: could not update the record: %v", err)
		}
		if ctx.Err() == nil && j.op.provable() {
			return h.settle(ctx, j, cfg)
		}
		return ending{}
	}
	h.closeHandle(handle)
	var neg *zvt.NegativeError
	switch {
	case errors.As(err, &neg):
		return ending{kind: endRefused, code: refusedCommand(neg.Code), raw: neg.Code}
	case err != nil:
		h.logf("zvt: nothing was sent to %s: %v", j.t.ReaderID(), err)
		return ending{kind: endNotSent, code: declineUnreachable}
	case res.Aborted:
		return ending{kind: endRefused, code: j.stopped(res.AbortCode), receipts: res.Receipts, raw: res.AbortCode}
	case !res.Approved:
		return ending{kind: endRefused, code: refusedPayment(res.Info.ResultCode), receipts: res.Receipts, raw: res.Info.ResultCode}
	}
	return ending{kind: endPaid, info: res.Info, receipts: res.Receipts}
}

// stopped names a 06 1E. "cancelled" and "reader_timeout" are only said when we
// asked for the stop and the terminal confirmed it.
func (j *job) stopped(code byte) string {
	if code != 0x6C { // 6C: abort via timeout or abort key
		return refusedPayment(code)
	}
	switch j.asked {
	case "cancel":
		return declineCancelledByTill
	case "time":
		return declineTimeout
	}
	return declineCancelled
}

// refusedPayment maps a chapter 10 code. The code itself goes to the log only.
func refusedPayment(code byte) string {
	switch code {
	case 0x6C:
		return declineCancelled
	case 0x66, 0x6B, 0x72, 0x7D, 0x83, 0x85, 0x89, 0x9A, 0x9B, 0x9C, 0xA0, 0xA1, 0xA3, 0xB1, 0xB2, 0xCC, 0xFF:
		return declineFailed // the terminal or its connection, not the card
	}
	return declineGeneric
}

// refusedCommand maps the 84 xx that answers the command itself.
func refusedCommand(code byte) string {
	switch code {
	case 0xCC:
		return declinePrinter
	case 0x6B:
		return declineRegistration
	}
	return declineTerminalBusy
}

func (h Host) ackGrace() time.Duration {
	if h.AckGrace > 0 {
		return h.AckGrace
	}
	return 8 * time.Second // the terminal's T3 of 5 s and a margin
}

// lastWrite is the last time this command or our acknowledgement went out.
func (a *attempt) lastWrite() time.Time {
	t := time.Unix(a.At, 0)
	if a.Seen != nil && a.Seen.AckedMs > 0 {
		if s := time.UnixMilli(a.Seen.AckedMs); s.After(t) {
			t = s
		}
	}
	return t
}

// provable: the terminal's last transaction could show what became of this one.
func (a *attempt) provable() bool {
	return a.Orig > 0 || (a.Seen != nil && a.Seen.Code == 0 && a.Seen.HasRcpt && a.Seen.Trace > 0)
}

// settle asks the terminal for its last transaction (06 20, 2.21) and compares.
func (h Host) settle(ctx context.Context, j *job, cfg zvt.Config) ending {
	if !h.settleByLast() {
		h.logf("zvt: the open transaction on %s stays unknown; the terminal is not asked (deciding from the last transaction is off)", j.t.ReaderID())
		return ending{}
	}
	// "Acknowledged" only means that our 80 00 left the till. If it did not arrive,
	// the terminal reverses after its own T3 (5 s, PA00P016 5.2.5; 2.2.8). Before
	// that its last transaction can still show an approval that will not stand.
	if left := h.ackGrace() - h.now().Sub(j.op.lastWrite()); left > 0 {
		h.logf("zvt: too early to ask %s about the open transaction; again in %v", j.t.ReaderID(), left.Round(time.Second))
		return ending{}
	}
	if j.op.Addr == "" || j.op.Addr != j.t.Addr() || h.checkTerminal(j.t) != "" {
		h.logf("zvt: the address of %s changed; the open transaction cannot be checked", j.t.ReaderID())
		return ending{}
	}
	if ctx.Err() != nil {
		return ending{}
	}
	cfg.OnInfo, cfg.OnStatus, cfg.OnTick = nil, nil, h.beating(j.op.Slot, j.lease)
	handle, c, _, dc := h.connect(ctx, j.t, cfg, "ask:"+j.op.ID, j.end)
	if dc != "" {
		return ending{}
	}
	defer h.closeHandle(handle)
	// "Acknowledged" means that our 80 00 left the till, not that it arrived. If it
	// did not, the terminal reverses, but only once the card is out (2.2.8). So its
	// last transaction is the last word only when it is ready again.
	ready := false
	if code, ok, err := c.Status(ctx); err != nil {
		h.logf("zvt: %s gave no status: %v", j.t.ReaderID(), err)
		return ending{}
	} else if ready = ok && code == 0; !ready {
		h.logf("zvt: %s is not ready (status %02X)", j.t.ReaderID(), code)
	}
	last, err := c.LastTransaction(ctx)
	if err != nil {
		h.logf("zvt: %s did not repeat its last transaction: %v", j.t.ReaderID(), err)
		return ending{}
	}
	e := judge(*j.op, last)
	if e.kind == endPaid && !ready {
		return ending{last: last}
	}
	if e.kind == endUnknown && last != nil {
		h.logf("zvt: the open transaction (%d) cannot be told from the last one on %s: receipt %d, trace %d, amount %d, result %02X, time %s",
			j.op.Amount, j.t.ReaderID(), last.Receipt, last.Trace, last.Amount, last.ResultCode, last.Time)
	}
	return e
}

// judge decides from the terminal's last transaction, and only when that is
// certainly ours or certainly the reversal of ours. ZVT carries no reference of
// the till, so an equal amount proves nothing: it can be another till's payment,
// one typed in on the terminal, or ours that the terminal is about to take back
// because it got no acknowledgement (2.2.8).
func judge(a attempt, last *zvtInfo) ending {
	if last == nil || !last.HasResult || last.ResultCode != 0 {
		return ending{last: last}
	}
	sameTerm := func(id string) bool { return id != "" && last.TerminalID == id }
	if a.Orig > 0 { // a reversal names the trace it reversed (BMP 37)
		if sameTerm(a.OrigID) && last.OrigTrace == a.Orig && last.Amount == a.Amount {
			return ending{kind: endPaid, info: last}
		}
		return ending{last: last}
	}
	s := a.Seen
	if !a.provable() || !sameTerm(s.TermID) || last.Amount != s.Amount {
		return ending{last: last}
	}
	if last.OrigTrace == s.Trace {
		return ending{kind: endRefused, code: declineFailed} // the terminal took it back
	}
	// Acknowledged, so final (2.2.8, 2.2.9). With print lines the payment is only
	// final after the last line, and whether that arrived is not known.
	if s.Acked && !a.Print && s.Date != "" && last.Date == s.Date && last.OrigTrace == 0 && last.HasReceipt && last.Receipt == s.Receipt && last.Trace == s.Trace {
		return ending{kind: endPaid, info: s.info()}
	}
	return ending{last: last}
}

// saleCard checks an approval against the asked amount and builds its
// reference. A tip the customer added on the terminal is inside the terminal's
// amount (1F36) and is told apart.
func (h Host) saleCard(si *zvtInfo, amount int64) (approvedCard, error) {
	tip := int64(0)
	if si.HasTip {
		tip = si.Tip
	}
	if si.Amount-tip != amount {
		return approvedCard{}, fmt.Errorf("the terminal approved %d (tip %d), asked for %d", si.Amount, tip, amount)
	}
	ref, err := zvt.BuildTransactionRef(si, h.now())
	if err != nil {
		return approvedCard{}, errors.New("the approval has no receipt number or terminal id")
	}
	return approvedCard{Ref: ref, Last4: si.PANLast4, TerminalID: si.TerminalID, Trace: si.Trace, Tip: tip}, nil
}

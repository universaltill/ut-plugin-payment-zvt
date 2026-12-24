package plugin

import (
	"errors"
	"strconv"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// The terminal's end-of-day (06 50) as part of the shop's day close
// (ut-docs#1011). Core has no hook for it yet: the shape below is this plugin's
// proposal, and nothing calls it.
//
//	-> {"op":"close","close_id":"<id of this day close>","eod_wait_seconds":120}
//	<- {"terminals":[{"reader_id","label","state","reason","total",
//	     "receipt_from","receipt_to","trace","date","time","terminal_id",
//	     "balanced","brands":[{"brand","count","amount"}]}]}
//
// state: done | busy | failed | unknown | needs_setup. Exactly one row per set
// up terminal, so a day close never leaves one out without a word. The hook
// always exits 0: a terminal that fails must not stop the day close.
type eodRow struct {
	ReaderID    string     `json:"reader_id"`
	Label       string     `json:"label,omitempty"`
	State       string     `json:"state"`
	Reason      string     `json:"reason,omitempty"`
	Total       int64      `json:"total"`
	ReceiptFrom int64      `json:"receipt_from,omitempty"`
	ReceiptTo   int64      `json:"receipt_to,omitempty"`
	Trace       int64      `json:"trace,omitempty"`
	TerminalID  string     `json:"terminal_id,omitempty"`
	Date        string     `json:"date,omitempty"` // MMDD, the terminal's clock
	Time        string     `json:"time,omitempty"` // HHMMSS
	Balanced    bool       `json:"balanced"`       // the card groups add up to the total
	Brands      []eodBrand `json:"brands"`
}

type eodBrand struct {
	Brand  string `json:"brand"`
	Count  int64  `json:"count"` // one byte on the wire: wrong above 255
	Amount int64  `json:"amount"`
}

const (
	eodDone       = "done"
	eodBusy       = "busy"
	eodFailed     = "failed"
	eodUnknown    = "unknown"
	eodNeedsSetup = "needs_setup"
)

type eodRec struct {
	CloseID string `json:"close_id"`
	Row     eodRow `json:"row"`
}

func eodKey(slot int) string { return "eod." + strconv.Itoa(slot) }

func (h Host) endOfDay(ev event) Result {
	rows := []eodRow{}
	end, ctx := h.times(ev.Payload.EodWaitSeconds)
	for _, t := range h.terminals() {
		if t.Configured() {
			row := h.eodTerminal(ctx, end, t, ev.Payload.CloseID)
			row.ReaderID, row.Label = t.ReaderID(), t.Label
			if row.Brands == nil {
				row.Brands = []eodBrand{}
			}
			rows = append(rows, row)
		}
	}
	return result(map[string]any{"terminals": rows}, exitOK)
}

// eodTerminal closes one terminal's batch once per close id. The totals are gone
// from the terminal after that, so a repeat answers from the record, and a cut
// whose answer was lost stays unknown: a second one would report an empty day.
func (h Host) eodTerminal(ctx clockCtx, end time.Time, t terminal, closeID string) eodRow {
	fail := func(state, why string) eodRow { return eodRow{State: state, Reason: why} }
	if closeID == "" {
		return fail(eodFailed, declineStorage)
	}
	if h.checkTerminal(t) != "" {
		return fail(eodNeedsSetup, h.checkTerminal(t))
	}
	pw, ok := h.password()
	if !ok {
		return fail(eodNeedsSetup, declineInvalidPassword)
	}
	ls, why := h.take(t.Slot, "eod:"+closeID, end)
	switch why {
	case "":
	case declineTerminalBusy:
		return fail(eodBusy, why)
	default:
		return fail(eodFailed, why)
	}
	defer h.release(t.Slot, ls)
	var rec eodRec
	if err := h.get(eodKey(t.Slot), &rec); err != nil {
		return fail(eodFailed, declineStorage)
	}
	if rec.CloseID == closeID {
		return rec.Row
	}
	if h.hasOpenLink(t.Slot) { // the customer may still be paying
		return fail(eodBusy, declineTerminalBusy)
	}
	cfg := h.config(0, pw)
	cfg.OnTick = h.beating(t.Slot, ls) // a day end can take minutes
	handle, c, _, dc := h.connect(ctx, t, cfg, "eod:"+closeID, end)
	if dc != "" {
		return fail(eodFailed, dc)
	}
	defer h.closeHandle(handle)
	if ctx.Err() != nil {
		return fail(eodFailed, declineNoTime)
	}
	save := func(row eodRow) error { return h.put(eodKey(t.Slot), eodRec{CloseID: closeID, Row: row}) }
	if err := save(fail(eodUnknown, declineOutcomeUnknown)); err != nil {
		return fail(eodFailed, declineStorage)
	}
	rep, err := c.EndOfDay(ctx)
	var neg *zvt.NegativeError
	var ab *zvt.AbortError
	switch {
	case errors.As(err, &neg), errors.As(err, &ab), errors.Is(err, zvt.ErrNotWritten):
		h.logf("zvt: end of day on %s: %v", t.ReaderID(), err)
		if err := h.put(eodKey(t.Slot), nil); err != nil { // nothing was closed: it may be tried again
			h.logf("zvt: could not clear the end-of-day record: %v", err)
		}
		return fail(eodFailed, declineFailed)
	case err != nil:
		h.logf("zvt: end of day on %s has no clear answer: %v", t.ReaderID(), err)
		return fail(eodUnknown, declineOutcomeUnknown)
	}
	row := eodRow{State: eodDone, Total: rep.Total, ReceiptFrom: rep.Split.ReceiptFrom, ReceiptTo: rep.Split.ReceiptTo, Trace: rep.Trace,
		TerminalID: rep.TerminalID, Date: rep.Date, Time: rep.Time, Balanced: rep.Verify() == nil}
	if row.TerminalID == "" {
		row.TerminalID = h.learned(t.Slot).TermID
	}
	for _, b := range rep.Split.Brands {
		row.Brands = append(row.Brands, eodBrand{Brand: b.Brand.String(), Count: b.Count, Amount: b.Amount})
	}
	if err := save(row); err != nil {
		h.logf("zvt: could not keep the end-of-day totals: %v", err)
	}
	return row
}

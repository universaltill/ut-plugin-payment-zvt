package plugin

// Plugin storage: three fixed keys, never a key per sale (the host caps a
// plugin at 1,024 keys and gives the guest no delete; ADR-0196 rule 3).
//
//	attempts           last 8 authorize attempts (resume, idempotency)
//	refunds            last 8 refund/reversal records (no double send)
//	last_receipt_sync  per terminal slot: last receipt number and terminal id
//	                   read from a 04 0F, plus the cached readers probe
//
// No card data is stored: the decoder keeps last four digits at most, and only
// the transaction_ref, last four, terminal id and trace are kept per approval.

import (
	"encoding/json"
	"strconv"
	"time"
)

const (
	attemptsKey = "attempts"
	refundsKey  = "refunds"
	syncKey     = "last_receipt_sync"
	maxRecords  = 8

	// resumeWindow bounds how long a pending attempt's stored handle number is
	// trusted. The host restarts handle numbering at 0 after a plugin reload or
	// a restart, so an old number can name another payment's socket: older than
	// a payment (T4 180 s plus the gate) is never resumed and never closed.
	resumeWindow = 4 * time.Minute
)

// Attempt states.
const (
	statePending  = "pending"  // terminal accepted, result not yet read; Handle is live
	stateApproved = "approved" // result read and approved (Card holds the reference)
	stateUnknown  = "unknown"  // outcome could not be read and cannot be resumed
)

type attempt struct {
	ID     string       `json:"id"`
	Slot   int          `json:"slot"`
	Handle int32        `json:"handle,omitempty"`
	State  string       `json:"state"`
	Amount int64        `json:"amount"`
	At     int64        `json:"at"`
	Card   approvedCard `json:"card,omitempty"`
}

func (h Host) loadAttempts() []attempt {
	var l []attempt
	_ = json.Unmarshal([]byte(h.KV.Get(attemptsKey)), &l)
	return l
}

func (h Host) findAttempt(id string) (attempt, bool) {
	if id == "" {
		return attempt{}, false
	}
	for _, a := range h.loadAttempts() {
		if a.ID == id {
			return a, true
		}
	}
	return attempt{}, false
}

// putAttempt upserts a (newest last, bounded). An evicted pending attempt's
// handle is closed: a handle is closed when its attempt leaves the list.
func (h Host) putAttempt(a attempt) {
	if a.ID == "" {
		return
	}
	list := make([]attempt, 0, maxRecords)
	for _, o := range h.loadAttempts() {
		if o.ID != a.ID {
			list = append(list, o)
		}
	}
	list = append(list, a)
	for len(list) > maxRecords {
		if ev := list[0]; h.live(ev) {
			h.TCP.Close(ev.Handle)
		}
		list = list[1:]
	}
	h.saveAttempts(list)
}

func (h Host) dropAttempt(id string) {
	var list []attempt
	for _, o := range h.loadAttempts() {
		if o.ID != id {
			list = append(list, o)
		}
	}
	h.saveAttempts(list)
}

func (h Host) saveAttempts(list []attempt) {
	if list == nil {
		list = []attempt{}
	}
	b, _ := json.Marshal(list)
	if err := h.KV.Put(attemptsKey, b); err != nil {
		h.logf("zvt: could not save the attempt record (%v); a retry of this sale may not resume", err)
	}
}

// closeStale closes every live handle of slot that belongs to another attempt
// (one live handle per terminal; the host allows 4 per plugin) and marks those
// attempts unknown: their outcome can no longer be read.
func (h Host) closeStale(slot int, keepID string) {
	list := h.loadAttempts()
	changed := false
	for i := range list {
		a := &list[i]
		if a.Slot == slot && a.ID != keepID && a.State == statePending {
			if h.live(*a) {
				h.TCP.Close(a.Handle)
			}
			a.State, a.Handle = stateUnknown, 0
			changed = true
		}
	}
	if changed {
		h.saveAttempts(list)
	}
}

// hasPending reports a live unresolved attempt on slot.
func (h Host) hasPending(slot int) bool {
	for _, a := range h.loadAttempts() {
		if a.Slot == slot && h.live(a) {
			return true
		}
	}
	return false
}

// live reports a pending attempt whose stored handle can still be trusted.
func (h Host) live(a attempt) bool {
	return a.State == statePending && a.Handle >= 0 && h.unixNow()-a.At < int64(resumeWindow.Seconds())
}

type slotState struct {
	Addr     string `json:"addr,omitempty"` // host:port the receipt and terminal id were read from
	Receipt  int64  `json:"receipt,omitempty"`
	TermID   string `json:"tid,omitempty"`
	ProbeAt  int64  `json:"probe_at,omitempty"`
	ProbeRes string `json:"probe,omitempty"`
	ProbeWhy string `json:"why,omitempty"`
}

func (h Host) loadSync() map[string]slotState {
	m := map[string]slotState{}
	_ = json.Unmarshal([]byte(h.KV.Get(syncKey)), &m)
	return m
}

func (h Host) updateSlot(slot int, f func(*slotState)) {
	m := h.loadSync()
	k := strconv.Itoa(slot)
	s := m[k]
	f(&s)
	m[k] = s
	b, _ := json.Marshal(m)
	if err := h.KV.Put(syncKey, b); err != nil {
		h.logf("zvt: could not save the terminal state (%v)", err)
	}
}

func (h Host) slot(slot int) slotState { return h.loadSync()[strconv.Itoa(slot)] }

// learned returns what was read from the terminal currently saved in slot:
// state read from another address (a manager moved the setting) is ignored.
func (h Host) learned(slot int) slotState {
	s := h.slot(slot)
	if t := h.terminalAt(slot); s.Addr == "" || s.Addr != t.Addr() {
		return slotState{ProbeAt: s.ProbeAt, ProbeRes: s.ProbeRes, ProbeWhy: s.ProbeWhy, Addr: ""}
	}
	return s
}

// rememberSale records what the PT last told us (04 0F): the receipt number
// for TLV 1F1F, and the terminal id that refunds and reversals are checked
// against.
func (h Host) rememberSale(slot int, receipt int64, termID string) {
	addr := h.terminalAt(slot).Addr()
	h.updateSlot(slot, func(s *slotState) { s.Addr, s.Receipt, s.TermID = addr, receipt, termID })
}

type legRec struct {
	Ref    string `json:"ref"`
	Amount int64  `json:"amount"`
	State  string `json:"state"` // "sending" | "done"
}

type refundRec struct {
	ID   string   `json:"id"`
	Legs []legRec `json:"legs"`
	At   int64    `json:"at"`
}

func (h Host) loadRefunds() []refundRec {
	var l []refundRec
	_ = json.Unmarshal([]byte(h.KV.Get(refundsKey)), &l)
	return l
}

func (h Host) findRefund(id string) (refundRec, bool) {
	if id == "" {
		return refundRec{}, false
	}
	for _, r := range h.loadRefunds() {
		if r.ID == id {
			return r, true
		}
	}
	return refundRec{}, false
}

func (h Host) putRefund(r refundRec) {
	if r.ID == "" {
		return // no id, no idempotency record (never shared between refunds)
	}
	out := make([]refundRec, 0, maxRecords)
	for _, o := range h.loadRefunds() {
		if o.ID != r.ID {
			out = append(out, o)
		}
	}
	out = append(out, r)
	if len(out) > maxRecords {
		out = out[len(out)-maxRecords:]
	}
	b, _ := json.Marshal(out)
	if err := h.KV.Put(refundsKey, b); err != nil {
		h.logf("zvt: could not save the refund record (%v); a retry of this refund may need the terminal", err)
	}
}

func (h Host) unixNow() int64 { return h.now().Unix() }

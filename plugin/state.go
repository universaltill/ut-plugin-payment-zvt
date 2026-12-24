package plugin

// Plugin storage: a fixed set of keys, never a key per sale (the host caps a
// plugin at 1,024 keys and gives the guest no delete; ADR-0196 rule 3).
//
//	attempts.<slot>    payments of one terminal (resume, idempotency)
//	refunds.<0..7>     refunds and reversals, spread by request id
//	lease.<slot>       which running event uses the terminal, and how far it is
//	cancel.<slot>      the payment the cashier wants to stop
//	handle.<0..63>     who owns a host socket (a number is reused after a restart)
//	probe.<slot>       last state shown on the reader picker
//	receipt.<slot>     receipt lines of the last approval (setting print_on_till)
//	eod.<slot>         last end-of-day of a terminal
//	last_receipt_sync  per slot: address and terminal id of the last approval
//	attempts, refunds  records of 0.1.x: read, never written
//
// Several events can run at once, so every key has one writer at a time: the
// holder of the slot's lease, or the hook the key belongs to. No card data is
// stored: the decoder keeps the last four digits at most.

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"strconv"
	"time"
)

const (
	oldAttemptsKey = "attempts"
	oldRefundsKey  = "refunds"
	syncKey        = "last_receipt_sync"
	maxRecords     = 40
	refundBuckets  = 8
	handleKeys     = 64

	// openRecordAge: an unsettled payment older than this may make room for a new
	// one. By then a manager has closed it on the till.
	openRecordAge = 24 * time.Hour
	// parkWindow is how long a socket is kept for a payment nobody reads.
	parkWindow = 10 * time.Minute
)

var errStorage = errors.New("the record was not kept")

func attemptsKey(slot int) string { return "attempts." + strconv.Itoa(slot) }

// Attempt states.
const (
	statePending  = "pending"  // written to the terminal, not ended; Handle may still be readable
	stateApproved = "approved" // approved (Card holds the reference)
	stateUnknown  = "unknown"  // the link is gone; only the terminal can tell
)

// seenInfo is the 04 0F of a payment that has not ended yet.
type seenInfo struct {
	Code    byte   `json:"code"`
	Amount  int64  `json:"amount"`
	Tip     int64  `json:"tip,omitempty"`
	Receipt int64  `json:"receipt"`
	HasRcpt bool   `json:"has_receipt"`
	Trace   int64  `json:"trace"`
	TermID  string `json:"tid"`
	Date    string `json:"date,omitempty"`
	Last4   string `json:"last4,omitempty"`
	Acked   bool   `json:"acked"` // our 80 00 went out: final on the terminal (2.2.8)
}

func seenOf(si *zvtInfo, acked bool) *seenInfo {
	return &seenInfo{Code: si.ResultCode, Amount: si.Amount, Tip: si.Tip, Receipt: si.Receipt, HasRcpt: si.HasReceipt,
		Trace: si.Trace, TermID: si.TerminalID, Date: si.Date, Last4: si.PANLast4, Acked: acked}
}

func (s *seenInfo) info() *zvtInfo {
	if s == nil {
		return nil
	}
	return &zvtInfo{HasResult: true, ResultCode: s.Code, Amount: s.Amount, Tip: s.Tip, HasTip: s.Tip > 0, Receipt: s.Receipt,
		HasReceipt: s.HasRcpt, Trace: s.Trace, TerminalID: s.TermID, Date: s.Date, PANLast4: s.Last4}
}

// attempt is one command that moves money: a payment, or one leg of a refund.
type attempt struct {
	ID     string       `json:"id"`
	Slot   int          `json:"slot"`
	Addr   string       `json:"addr,omitempty"`
	Handle int32        `json:"handle,omitempty"`
	State  string       `json:"state"`
	Amount int64        `json:"amount"`
	At     int64        `json:"at"`
	Seen   *seenInfo    `json:"seen,omitempty"`
	Print  bool         `json:"print,omitempty"` // the terminal hands its receipts to the till
	Orig   int64        `json:"orig,omitempty"`  // reversal: trace of the payment
	OrigID string       `json:"orig_tid,omitempty"`
	Card   approvedCard `json:"card,omitempty"`
}

// get reads one key as JSON. A value that cannot be read is an error, never "no
// record": taking a payment again on a storage fault would charge twice.
func (h Host) get(key string, v any) error {
	raw, err := h.KV.Get(key)
	if err != nil {
		return err
	}
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), v)
}

// put writes one key and reads it back. nil clears it, as the word null: the
// host refuses an empty value and has no delete.
func (h Host) put(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := h.KV.Put(key, b); err != nil {
		return err
	}
	got, err := h.KV.Get(key)
	if err != nil {
		return err
	}
	if got != string(b) {
		return errStorage
	}
	return nil
}

type attemptList struct {
	List    []attempt `json:"list"`
	Dropped bool      `json:"dropped,omitempty"` // older records made room: "no record" is no proof any more
}

func (h Host) loadAttempts(slot int) (attemptList, error) {
	var l attemptList
	err := h.get(attemptsKey(slot), &l)
	return l, err
}

// findAttempt looks for a payment on both terminals and in the 0.1.x records.
// complete reports that a payment which is not found was never sent.
func (h Host) findAttempt(id string) (a attempt, found, complete bool, err error) {
	complete = true
	for i := 1; i <= slots; i++ {
		l, err := h.loadAttempts(i)
		if err != nil {
			return a, false, false, err
		}
		complete = complete && !l.Dropped
		for _, a := range l.List {
			if a.ID == id {
				return a, true, true, nil
			}
		}
	}
	var old []attempt
	if err := h.get(oldAttemptsKey, &old); err != nil {
		return a, false, false, err
	}
	for _, a := range old {
		if a.ID == id {
			if a.State == statePending { // its socket is not ours to trust
				a.State = stateUnknown
			}
			return a, true, true, nil
		}
	}
	return a, false, complete, nil
}

// putAttempt stores a payment (newest last). An open one is only pushed out
// after openRecordAge; when there is no room the new one is refused.
func (h Host) putAttempt(a attempt) error {
	if a.ID == "" {
		return errStorage
	}
	l, err := h.loadAttempts(a.Slot)
	if err != nil {
		return err
	}
	list := make([]attempt, 0, maxRecords+1)
	for _, o := range l.List {
		if o.ID != a.ID {
			list = append(list, o)
		}
	}
	for len(list) >= maxRecords {
		i := firstOf(list, func(o attempt) bool { return o.State == stateApproved })
		if i < 0 {
			i = firstOf(list, func(o attempt) bool { return h.unixNow()-o.At > int64(openRecordAge.Seconds()) })
		}
		if i < 0 {
			return fmt.Errorf("%d payments are still open: %w", len(list), errStorage)
		}
		list = append(list[:i], list[i+1:]...)
		l.Dropped = true
	}
	l.List = append(list, a)
	return h.put(attemptsKey(a.Slot), l)
}

func (h Host) dropAttempt(a attempt) {
	l, err := h.loadAttempts(a.Slot)
	if err != nil {
		h.logf("zvt: could not read the payment records: %v", err)
		return
	}
	list := []attempt{}
	for _, o := range l.List {
		if o.ID != a.ID {
			list = append(list, o)
		}
	}
	l.List = list
	if err := h.put(attemptsKey(a.Slot), l); err != nil {
		h.logf("zvt: could not update the payment records: %v", err)
	}
}

func firstOf[T any](l []T, ok func(T) bool) int {
	for i, x := range l {
		if ok(x) {
			return i
		}
	}
	return -1
}

// letGo gives up the sockets of other unfinished payments on slot (the host
// allows four per plugin). The caller holds the lease, so nobody is reading
// them. Closing one ends that payment on the terminal (PA00P016 5.2.5).
func (h Host) letGo(slot int, keepID string) error {
	l, err := h.loadAttempts(slot)
	if err != nil {
		return err
	}
	for _, a := range l.List {
		if a.ID != keepID && a.State == statePending {
			h.closeOwned(a.Handle, saleOwner(a.ID))
			a.State, a.Handle = stateUnknown, 0
			if err := h.putAttempt(a); err != nil {
				return err
			}
		}
	}
	return nil
}

// hasOpenLink reports an unfinished payment on slot whose socket is still ours.
func (h Host) hasOpenLink(slot int) bool {
	l, err := h.loadAttempts(slot)
	if err != nil {
		return false
	}
	for _, a := range l.List {
		if a.State == statePending && h.owns(a.Handle, saleOwner(a.ID)) {
			return true
		}
	}
	return false
}

// --- sockets ---

func saleOwner(id string) string { return "sale:" + id }

// handleRec names the owner of a host handle. The host counts handles from 0
// again after a plugin reload, so a stored number alone can be another
// payment's socket.
type handleRec struct {
	H     int32  `json:"h"`
	Owner string `json:"o"`
	Until int64  `json:"until"` // after this nobody uses it any more
}

func handleKey(i int) string { return "handle." + strconv.Itoa(i%handleKeys) }

func (h Host) owns(handle int32, owner string) bool {
	var r handleRec
	return h.get(handleKey(int(handle)), &r) == nil && r.Owner == owner && r.H == handle && r.Until > h.unixNow()
}

func (h Host) own(handle int32, owner string, until time.Time) error {
	return h.put(handleKey(int(handle)), handleRec{H: handle, Owner: owner, Until: until.Unix()})
}

func (h Host) closeOwned(handle int32, owner string) {
	var r handleRec
	if h.get(handleKey(int(handle)), &r) == nil && r.Owner == owner && r.H == handle {
		h.closeHandle(handle)
	}
}

func (h Host) closeHandle(handle int32) {
	h.TCP.Close(handle)
	if err := h.put(handleKey(int(handle)), nil); err != nil {
		h.logf("zvt: could not clear the socket record: %v", err)
	}
}

// openLink opens a socket and writes down whose it is. Sockets an event left
// behind when the host stopped it are closed first: four of them would block
// the plugin until the till restarts.
func (h Host) openLink(t terminal, timeout time.Duration, owner string, until time.Time) (int32, error) {
	for i := 0; i < handleKeys; i++ {
		var r handleRec
		if h.get(handleKey(i), &r) == nil && r.Owner != "" && r.Until <= h.unixNow() {
			h.closeHandle(r.H)
		}
	}
	hd, err := h.TCP.Open(t.Host, t.Port, timeout)
	if err != nil {
		return -1, err
	}
	if err := h.own(hd, owner, until); err != nil {
		h.TCP.Close(hd)
		return -1, fmt.Errorf("%w: %v", errStorage, err)
	}
	return hd, nil
}

// --- lease ---

// Progress words of the contract (ut-docs payment contract, section A).
const (
	phaseNotOnMachine = "not_on_machine"
	phaseOnMachine    = "on_machine"
	phaseCancelling   = "cancelling"
)

// lease says which event is using a terminal. It ends by itself when the host
// has stopped that event.
type lease struct {
	ID    string `json:"id"`
	Token uint64 `json:"token"`
	Until int64  `json:"until"`
	Phase string `json:"phase,omitempty"`
	Text  string `json:"text,omitempty"` // slug of the terminal's last status message
}

func leaseKey(slot int) string { return "lease." + strconv.Itoa(slot) }

func (h Host) running(slot int) (lease, bool) {
	var l lease
	if err := h.get(leaseKey(slot), &l); err != nil {
		return lease{ID: "?"}, true
	}
	return l, l.Token != 0 && l.Until >= h.unixNow()
}

// take reserves a terminal for one event. why is "" on success, terminal_busy
// when another event has it, storage_error when that cannot be written down.
func (h Host) take(slot int, id string, until time.Time) (l *lease, why string) {
	if cur, busy := h.running(slot); cur.ID == "?" {
		return nil, declineStorage
	} else if busy {
		return nil, declineTerminalBusy
	}
	l = &lease{ID: id, Token: rand.Uint64() | 1, Until: until.Unix() + 1, Phase: phaseNotOnMachine}
	if err := h.put(leaseKey(slot), l); err != nil {
		h.logf("zvt: could not reserve %s: %v", slotKey(slot), err)
		return nil, declineStorage
	}
	return l, ""
}

func (h Host) release(slot int, l *lease) {
	if cur, _ := h.running(slot); cur.Token == l.Token {
		if err := h.put(leaseKey(slot), nil); err != nil {
			h.logf("zvt: could not release %s: %v", slotKey(slot), err)
		}
	}
}

func (h Host) progress(slot int, l *lease, phase, text string) {
	if l == nil || (l.Phase == phase && l.Text == text) {
		return
	}
	l.Phase, l.Text = phase, text
	b, _ := json.Marshal(l)
	_ = h.KV.Put(leaseKey(slot), b) // display only
}

// --- cancel ---

type cancelRec struct {
	ID string `json:"id"`
}

func cancelKey(slot int) string { return "cancel." + strconv.Itoa(slot) }

func (h Host) cancelWanted(slot int, id string) bool {
	var c cancelRec
	return id != "" && h.get(cancelKey(slot), &c) == nil && c.ID == id
}

// --- what is known about a terminal ---

type slotState struct {
	Addr   string `json:"addr,omitempty"` // host:port the terminal id was read from
	TermID string `json:"tid,omitempty"`
}

// learned returns the terminal id read from the terminal now saved in slot:
// one read from another address (a manager moved the setting) is ignored.
func (h Host) learned(slot int) slotState {
	m := map[string]slotState{}
	if err := h.get(syncKey, &m); err != nil {
		return slotState{}
	}
	s := m[strconv.Itoa(slot)]
	if s.Addr == "" || s.Addr != h.terminalAt(slot).Addr() {
		return slotState{}
	}
	return s
}

func (h Host) learn(slot int, termID string) {
	addr := h.terminalAt(slot).Addr()
	if termID == "" || h.learned(slot).TermID == termID {
		return
	}
	m := map[string]slotState{}
	if err := h.get(syncKey, &m); err != nil {
		m = map[string]slotState{}
	}
	m[strconv.Itoa(slot)] = slotState{Addr: addr, TermID: termID}
	if err := h.put(syncKey, m); err != nil {
		h.logf("zvt: could not save the terminal id: %v", err)
	}
}

// --- refunds ---

const (
	legSending = "sending"
	legDone    = "done"
)

type legRec struct {
	Ref    string   `json:"ref"`
	Amount int64    `json:"amount"`
	State  string   `json:"state"`
	Op     *attempt `json:"op,omitempty"` // while sending
}

type refundRec struct {
	ID   string   `json:"id"`
	Legs []legRec `json:"legs"`
	At   int64    `json:"at"`
}

func (r refundRec) open() bool {
	return firstOf(r.Legs, func(l legRec) bool { return l.State == legSending }) >= 0
}

func (r refundRec) anyDone() bool {
	return firstOf(r.Legs, func(l legRec) bool { return l.State == legDone }) >= 0
}

func refundsKey(id string) string {
	f := fnv.New32a()
	_, _ = f.Write([]byte(id))
	return "refunds." + strconv.Itoa(int(f.Sum32()%refundBuckets))
}

func (h Host) findRefund(id string) (refundRec, bool, error) {
	for _, key := range []string{refundsKey(id), oldRefundsKey} {
		var l []refundRec
		if err := h.get(key, &l); err != nil {
			return refundRec{}, false, err
		}
		for _, r := range l {
			if r.ID == id {
				return r, true, nil
			}
		}
	}
	return refundRec{}, false, nil
}

// putRefund stores a refund. One with an open leg is never pushed out, however
// old: ZVT has no idempotency key, so without the record a repeat pays twice.
func (h Host) putRefund(r refundRec) error {
	if r.ID == "" {
		return errStorage
	}
	key := refundsKey(r.ID)
	var l []refundRec
	if err := h.get(key, &l); err != nil {
		return err
	}
	out := make([]refundRec, 0, maxRecords+1)
	for _, o := range l {
		if o.ID != r.ID {
			out = append(out, o)
		}
	}
	for len(out) >= maxRecords {
		i := firstOf(out, func(o refundRec) bool { return !o.open() })
		if i < 0 {
			return fmt.Errorf("%d refunds are still open: %w", len(out), errStorage)
		}
		out = append(out[:i], out[i+1:]...)
	}
	return h.put(key, append(out, r))
}

func (h Host) unixNow() int64 { return h.now().Unix() }

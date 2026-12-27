package plugin

// Plugin storage: a fixed set of keys, never a key per sale (the host caps a
// plugin at 1,024 keys and gives the guest no delete; ADR-0196 rule 3).
//
//	attempts.<slot>.<0..15> payments of one terminal, spread by request id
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

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

const (
	oldAttemptsKey = "attempts"
	oldRefundsKey  = "refunds"
	syncKey        = "last_receipt_sync"
	attemptBuckets = 16
	refundBuckets  = 8
	handleKeys     = 64

	// keepAge: a record is kept at least this long, whatever comes after it. The
	// till asks again for up to 330 s, and a manager may retry the next day.
	// Records are never pushed out by count: a repeat whose record is gone would
	// be sent as a new payment.
	keepAge = 25 * time.Hour
	// parkWindow is how long a socket is kept for a payment nobody reads.
	parkWindow = 10 * time.Minute
)

var errStorage = errors.New("the record was not kept")

// maxKeyBytes keeps a value under the host's 64 KiB. A variable for tests.
var maxKeyBytes = 60 << 10

func bucketOf(id string, n int) int {
	f := fnv.New32a()
	_, _ = f.Write([]byte(id))
	return int(f.Sum32() % uint32(n))
}

func attemptsKey(slot int, id string) string {
	return "attempts." + strconv.Itoa(slot) + "." + strconv.Itoa(bucketOf(id, attemptBuckets))
}

func attemptsBucketKey(slot, b int) string {
	return "attempts." + strconv.Itoa(slot) + "." + strconv.Itoa(b)
}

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
	Acked   bool   `json:"acked"` // our 80 00 was handed to the host; whether it arrived is not known
	AckedMs int64  `json:"acked_ms,omitempty"`
}

func seenOf(si *zvtInfo, acked bool, now time.Time) *seenInfo {
	s := &seenInfo{Code: si.ResultCode, Amount: si.Amount, Tip: si.Tip, Receipt: si.Receipt, HasRcpt: si.HasReceipt,
		Trace: si.Trace, TermID: si.TerminalID, Date: si.Date, Last4: si.PANLast4, Acked: acked}
	if acked {
		s.AckedMs = now.UnixMilli()
	}
	return s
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

func (h Host) loadKey(key string) (attemptList, error) {
	var l attemptList
	err := h.get(key, &l)
	return l, err
}

// loadAttempts returns every payment of a terminal.
func (h Host) loadAttempts(slot int) (attemptList, error) {
	var all attemptList
	for b := 0; b < attemptBuckets; b++ {
		l, err := h.loadKey(attemptsBucketKey(slot, b))
		if err != nil {
			return all, err
		}
		all.List = append(all.List, l.List...)
		all.Dropped = all.Dropped || l.Dropped
	}
	return all, nil
}

// findAttempt looks for a payment on both terminals and in the 0.1.x records.
// complete reports that a payment which is not found was never sent.
func (h Host) findAttempt(id string) (a attempt, found, complete bool, err error) {
	complete = true
	for i := 1; i <= slots; i++ {
		l, err := h.loadKey(attemptsKey(i, id))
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

// putAttempt stores a payment (newest last). Only an approved record older than
// keepAge makes room; a pending or unknown one is kept until it is decided,
// however old. When there is no room the new one is refused, and nothing is sent.
func (h Host) putAttempt(a attempt) error { return h.putAttemptOver(a, true) }

// errFinished: the record on file for this id is already approved.
var errFinished = errors.New("another call already finished this payment")

// putAttemptOver with overApproved false refuses (errFinished) to replace an
// approved record of the same id: two calls of one request id may both reach
// their first write, and the loser's pending record must not hide the
// winner's approval. (No compare-and-set: the gap is this read and write.)
func (h Host) putAttemptOver(a attempt, overApproved bool) error {
	if a.ID == "" {
		return errStorage
	}
	key := attemptsKey(a.Slot, a.ID)
	l, err := h.loadKey(key)
	if err != nil {
		return err
	}
	list := make([]attempt, 0, len(l.List)+1)
	for _, o := range l.List {
		if o.ID == a.ID && o.State == stateApproved && !overApproved {
			return errFinished
		}
		if o.ID != a.ID {
			list = append(list, o)
		}
	}
	l.List = append(list, a)
	for {
		b, _ := json.Marshal(l)
		if len(b) <= maxKeyBytes {
			break
		}
		i := firstOf(l.List[:len(l.List)-1], func(o attempt) bool { return o.State == stateApproved && h.aged(o.At) })
		if i < 0 {
			return fmt.Errorf("%d payments of the last day fill the record: %w", len(l.List)-1, errStorage)
		}
		l.List = append(l.List[:i], l.List[i+1:]...)
		l.Dropped = true
	}
	return h.put(key, l)
}

func (h Host) aged(at int64) bool { return h.unixNow()-at > int64(keepAge.Seconds()) }

func (h Host) dropAttempt(a attempt) {
	key := attemptsKey(a.Slot, a.ID)
	l, err := h.loadKey(key)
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
	if err := h.put(key, l); err != nil {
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

// lease says which event is using a terminal. The event renews it every few
// seconds while it runs (Beat = its clock, Seq counts the renewals); a lease
// whose renewals stopped belongs to an event the host stopped or that crashed,
// and ends after leaseStale. A clock set back more than clockSlack cannot be
// judged by wall time: the lease then stays reserved until its Seq stood still
// for leaseStale, as seen by later calls (stillRenewed). Storage has no
// compare-and-set, so a renewal reads the lease first and never writes over
// another call's; once it saw another token it never writes again (lost).
type lease struct {
	ID    string `json:"id"`
	Token uint64 `json:"token"`
	Until int64  `json:"until"`
	Beat  int64  `json:"beat,omitempty"`
	Seq   uint64 `json:"seq,omitempty"`
	Phase string `json:"phase,omitempty"`
	Text  string `json:"text,omitempty"` // slug of the terminal's last status message

	lost bool // another call holds the terminal now: never write again
}

func leaseKey(slot int) string { return "lease." + strconv.Itoa(slot) }

func (h Host) running(slot int) (lease, bool) {
	var l lease
	if err := h.get(leaseKey(slot), &l); err != nil {
		return lease{ID: "?"}, true
	}
	now := h.unixNow()
	stale := int64(leaseStale.Seconds())
	alive := l.Token != 0 && now <= l.Until && now-l.Beat <= stale
	if alive && now < l.Beat-clockSlack {
		alive = h.stillRenewed(slot, l, now)
	}
	return l, alive
}

// watch is what a call saw of a lease while the clock stood behind its Beat.
type watch struct {
	Token uint64 `json:"token"`
	Seq   uint64 `json:"seq"`
	At    int64  `json:"at"`
}

func watchKey(slot int) string { return "lease_watch." + strconv.Itoa(slot) }

// stillRenewed judges a lease after the clock went back: reserved until the same
// renewal (token and Seq) has been seen, on the clock as it is now, for
// leaseStale. A running event renews within beatEvery of the step, so its Seq
// moves on and its Beat is wall time again.
func (h Host) stillRenewed(slot int, l lease, now int64) bool {
	var w watch
	if h.get(watchKey(slot), &w) == nil && w.Token == l.Token && w.Seq == l.Seq && w.At <= now {
		return now-w.At <= int64(leaseStale.Seconds())
	}
	if err := h.put(watchKey(slot), watch{Token: l.Token, Seq: l.Seq, At: now}); err != nil {
		h.logf("zvt: could not note the reservation of %s: %v", slotKey(slot), err)
	}
	return true
}

const (
	leaseStale = 20 * time.Second // no beat for this long: the event is gone
	beatEvery  = 3 * time.Second
	clockSlack = 5 // seconds a clock may step back before Seq, not wall time, decides
)

// beat shows that the event holding l is alive. It renews every beatEvery, and
// at once when the clock went back behind the last renewal.
func (h Host) beat(slot int, l *lease) {
	if l == nil {
		return
	}
	now := h.unixNow()
	if d := now - l.Beat; d >= 0 && d < int64(beatEvery.Seconds()) {
		return
	}
	l.Beat, l.Seq = now, l.Seq+1
	if err := h.rewrite(slot, l); err != nil {
		h.logf("zvt: could not renew the reservation of %s: %v", slotKey(slot), err)
	}
}

// rewrite writes l only while the lease on file is still l's own.
func (h Host) rewrite(slot int, l *lease) error {
	if l.lost {
		return nil
	}
	var cur lease
	if err := h.get(leaseKey(slot), &cur); err != nil {
		return err
	}
	if cur.Token != l.Token {
		l.lost = true
		h.logf("zvt: %s is reserved by another call; this one no longer renews it", slotKey(slot))
		return nil
	}
	b, _ := json.Marshal(l)
	return h.KV.Put(leaseKey(slot), b)
}

// beating is an OnTick that only keeps the lease alive.
func (h Host) beating(slot int, l *lease) func(*zvt.Client) {
	return func(*zvt.Client) { h.beat(slot, l) }
}

// freeTerminal ends a reservation that nobody renews any more. A manager's
// step; it is refused (errReserved) while a running call renews it: freeing it
// then lets the next sale close the running payment's socket.
func (h Host) freeTerminal(slot int) error {
	if _, alive := h.running(slot); alive {
		return errReserved
	}
	h.logf("zvt: %s freed by a manager", slotKey(slot))
	return h.put(leaseKey(slot), nil)
}

var errReserved = errors.New("a running call holds the terminal")

// take reserves a terminal for one event. why is "" on success, terminal_busy
// when another event has it, storage_error when that cannot be written down.
func (h Host) take(slot int, id string, until time.Time) (l *lease, why string) {
	if cur, busy := h.running(slot); cur.ID == "?" {
		return nil, declineStorage
	} else if busy {
		return nil, declineTerminalBusy
	}
	now := h.unixNow()
	l = &lease{ID: id, Token: rand.Uint64() | 1, Until: until.Unix() + 1, Beat: now, Phase: phaseNotOnMachine}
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
	_ = h.rewrite(slot, l) // display only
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
	// The terminal says the payment was cancelled earlier, not by this refund: the
	// customer has the money back, so no refund of it is sent any more, and a repeat
	// is no approval either (the till has no return for it).
	legBefore = "before"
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

func refundsKey(id string) string { return "refunds." + strconv.Itoa(bucketOf(id, refundBuckets)) }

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
	out := make([]refundRec, 0, len(l)+1)
	for _, o := range l {
		if o.ID != r.ID {
			out = append(out, o)
		}
	}
	out = append(out, r)
	for {
		b, _ := json.Marshal(out)
		if len(b) <= maxKeyBytes {
			break
		}
		i := firstOf(out[:len(out)-1], func(o refundRec) bool { return !o.open() && h.aged(o.At) })
		if i < 0 {
			return fmt.Errorf("%d refunds of the last day fill the record: %w", len(out)-1, errStorage)
		}
		out = append(out[:i], out[i+1:]...)
	}
	return h.put(key, out)
}

func (h Host) unixNow() int64 { return h.now().Unix() }

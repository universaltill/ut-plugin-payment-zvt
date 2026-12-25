package plugin

import (
	"encoding/json"
	"errors"
	"strconv"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

type readerState struct {
	ReaderID string `json:"reader_id"`
	State    string `json:"state"` // ready | busy | offline | needs_setup | unknown
	Reason   string `json:"reason,omitempty"`
}

const (
	maxStateReaders = 2
	// reasonAttention: the terminal answers, but asks for something first
	// (initialisation, diagnosis, a day end; chapter 11).
	reasonAttention = "terminal_needs_attention"
)

// readers answers payment.zvt.readers (op "state"): the state of the terminals
// the till's picker asks about. A terminal with an unresolved attempt is busy
// and is not probed (a second connection would disturb it). Otherwise the
// state is a Status Enquiry (05 01) on a short T3, cached for probeTTL so the
// picker cannot hammer the terminal. A terminal may use 05 01 to start its own
// timed work, such as an automatic end-of-day (2.58).
func (h Host) readers(ev event) Result {
	rows := []readerState{}
	refused := map[string]bool{}
	if ev.Payload.Op == "release" { // a manager frees terminals left reserved (no till button yet)
		for _, ref := range ev.Payload.Readers {
			if t, ok := h.terminalByReader(ref); ok {
				if err := h.freeTerminal(t.Slot); errors.Is(err, errReserved) {
					refused[ref] = true
					h.logf("zvt: %s not freed: a running call still renews its reservation", ref)
				} else if err != nil {
					h.logf("zvt: could not free %s: %v", ref, err)
				}
			}
		}
	}
	if ev.Payload.Op == "state" || ev.Payload.Op == "release" {
		refs := ev.Payload.Readers
		if len(refs) > maxStateReaders {
			refs = refs[:maxStateReaders]
		}
		for _, ref := range refs {
			rs := h.readerState(ref)
			if refused[ref] {
				rs.State, rs.Reason = "busy", declineTerminalBusy
			}
			rows = append(rows, rs)
		}
	}
	b, _ := json.Marshal(map[string]any{"readers": rows})
	return Result{Body: b, Exit: exitOK}
}

func (h Host) readerState(ref string) readerState {
	rs := readerState{ReaderID: ref, State: "unknown"}
	t, ok := h.terminalByReader(ref)
	switch {
	case !ok:
		rs.Reason = declineInvalidReader
		return rs
	case !t.Configured():
		rs.State, rs.Reason = "needs_setup", declineNotConfigured
		return rs
	case !t.Valid(), h.duplicateOf(t):
		rs.State, rs.Reason = "needs_setup", declineInvalidReader
		return rs
	}
	if _, on := h.running(t.Slot); on || h.hasOpenLink(t.Slot) {
		rs.State = "busy"
		return rs
	}
	key := "probe." + strconv.Itoa(t.Slot)
	var s probeRec
	if h.get(key, &s) == nil && s.Addr == t.Addr() && h.unixNow()-s.At >= 0 && h.unixNow()-s.At < int64(probeTTL.Seconds()) {
		rs.State, rs.Reason = s.State, s.Why
		return rs
	}
	rs.State, rs.Reason = h.probe(t)
	if err := h.put(key, probeRec{Addr: t.Addr(), At: h.unixNow(), State: rs.State, Why: rs.Reason}); err != nil {
		h.logf("zvt: could not keep the terminal state: %v", err)
	}
	return rs
}

type probeRec struct {
	Addr  string `json:"addr"`
	At    int64  `json:"at"`
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
}

func (h Host) probe(t terminal) (state, reason string) {
	hd, err := h.openLink(t, probeDial, "probe", h.now().Add(hookGate))
	if err != nil {
		if openDecline(err) == declineNotPermitted {
			return "needs_setup", declineNotPermitted
		}
		return "offline", declineUnreachable
	}
	defer h.closeHandle(hd)
	pw, ok := h.password()
	if !ok {
		pw = defaultPassword
	}
	cfg := h.config(0, pw)
	cfg.T3 = probeT3
	c := zvt.NewClient(handleConn{h, hd}, cfg)
	ctx := clockCtx{deadline: h.now().Add(2 * probeT3), now: h.now}
	code, ok, err := c.Status(ctx)
	var neg *zvt.NegativeError
	switch {
	case errors.As(err, &neg):
		return "busy", ""
	case errors.Is(err, zvt.ErrNoAck):
		return "unknown", declineNoReply
	case err != nil:
		return "unknown", ""
	case !ok, code == 0x00:
		return "ready", ""
	case code == 0x9C, code == 0xDC, code == 0xDF, code == 0xE1: // please wait, card inserted, busy
		return "busy", ""
	case code == 0xCC:
		return "unknown", declinePrinter
	}
	return "unknown", reasonAttention
}

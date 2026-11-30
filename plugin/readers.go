package plugin

import (
	"encoding/json"
	"errors"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

type readerState struct {
	ReaderID string `json:"reader_id"`
	State    string `json:"state"` // ready | busy | offline | needs_setup | unknown
	Reason   string `json:"reason,omitempty"`
}

const maxStateReaders = 2

// readers answers payment.zvt.readers (op "state"): the state of the terminals
// the till's picker asks about. A terminal with an unresolved attempt is busy
// and is not probed (a second connection would disturb it). Otherwise the
// state is a Status Enquiry (05 01) on a short T3, cached for probeTTL so the
// picker cannot hammer the terminal. UNVERIFIED: whether 05 01 has side
// effects on a real terminal.
func (h Host) readers(ev event) Result {
	rows := []readerState{}
	if ev.Payload.Op == "state" {
		refs := ev.Payload.Readers
		if len(refs) > maxStateReaders {
			refs = refs[:maxStateReaders]
		}
		for _, ref := range refs {
			rows = append(rows, h.readerState(ref))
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
	case h.hasPending(t.Slot):
		rs.State = "busy"
		return rs
	}
	s := h.slot(t.Slot)
	if s.ProbeRes != "" && h.unixNow()-s.ProbeAt >= 0 && h.unixNow()-s.ProbeAt < int64(probeTTL.Seconds()) {
		rs.State, rs.Reason = s.ProbeRes, s.ProbeWhy
		return rs
	}
	rs.State, rs.Reason = h.probe(t)
	h.updateSlot(t.Slot, func(s *slotState) { s.ProbeAt, s.ProbeRes, s.ProbeWhy = h.unixNow(), rs.State, rs.Reason })
	return rs
}

func (h Host) probe(t terminal) (state, reason string) {
	hd, err := h.TCP.Open(t.Host, t.Port, probeDial)
	if err != nil {
		var he *HostError
		if errors.As(err, &he) && he.Code == CodeDenied {
			return "needs_setup", declineNotPermitted
		}
		return "offline", declineUnreachable
	}
	defer h.TCP.Close(hd)
	pw, ok := h.password()
	if !ok {
		pw = defaultPassword
	}
	cfg := h.config(0, pw)
	cfg.T3 = probeT3
	c := zvt.NewClient(handleConn{h, hd}, cfg)
	ctx := clockCtx{deadline: h.now().Add(2 * probeT3), now: h.now}
	switch err := c.Status(ctx); {
	case err == nil:
		return "ready", ""
	case errors.Is(err, zvt.ErrNoAck):
		return "unknown", declineNoReply
	default:
		var neg *zvt.NegativeError
		if errors.As(err, &neg) {
			return "busy", ""
		}
		return "unknown", ""
	}
}

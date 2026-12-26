package plugin

import (
	"encoding/json"
	"strings"
)

// origPayment is one leg of the original sale as core reports it on a refund
// or reversal (`original_payments`, ut-docs#6438).
type origPayment struct {
	TransactionRef string `json:"transaction_ref"`
	Amount         int64  `json:"amount"`
	TipAmount      int64  `json:"tip_amount"`
	RefundAmount   *int64 `json:"refund_amount,omitempty"` // per-leg allocation (ut-docs#6603)
	ReaderID       string `json:"reader_id,omitempty"`
}

type payload struct {
	Amount             int64         `json:"amount"`
	Currency           string        `json:"currency"`
	Reversal           bool          `json:"reversal"`
	Void               bool          `json:"void"` // .refund: reverse the whole payment, never refund to the card (ut-docs#8965)
	AuthorizeRequestID string        `json:"authorize_request_id"`
	TransactionRef     string        `json:"transaction_ref"`
	ReaderID           string        `json:"reader_id"`
	Op                 string        `json:"op"`
	Readers            []string      `json:"readers"`
	OriginalPayments   []origPayment `json:"original_payments"`
	WaitSeconds        int64         `json:"authorize_wait_seconds"` // core's bounded value, >= 0.45.1
	Kind               string        `json:"kind"`                   // .status: authorize | capture | release
	CloseID            string        `json:"close_id"`               // .eod
	EodWaitSeconds     int64         `json:"eod_wait_seconds"`       // .eod
}

type event struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Payload payload `json:"payload"`
}

func parseEvent(raw []byte) event {
	var ev event
	_ = json.Unmarshal(raw, &ev)
	ev.Payload.TransactionRef = strings.TrimSpace(ev.Payload.TransactionRef)
	return ev
}

// Handle runs one hook. The event type picks it: .authorize, .refund
// (including reversal:true), .status, .cancel, .eod, .readers; .requested is a no-op (core already
// holds the transaction_ref, nothing is settled by the plugin).
func Handle(h Host, raw []byte) Result {
	ev := parseEvent(raw)
	switch {
	case strings.HasSuffix(ev.Type, ".requested"):
		return Result{Exit: exitOK}
	case strings.HasSuffix(ev.Type, ".readers"):
		return h.readers(ev)
	case strings.HasSuffix(ev.Type, ".status"):
		return h.status(ev)
	case strings.HasSuffix(ev.Type, ".cancel"):
		return h.cancel(ev)
	case strings.HasSuffix(ev.Type, ".eod"):
		return h.endOfDay(ev)
	case strings.HasSuffix(ev.Type, ".refund"):
		return h.refund(ev)
	case strings.HasSuffix(ev.Type, ".authorize"):
		return h.authorize(ev)
	}
	return declined(ev.Payload.Amount, ev.Payload.Currency, declineGeneric)
}

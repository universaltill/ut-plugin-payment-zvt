package plugin

import "encoding/json"

// Decline slugs. Each one is a cashier-visible decision, so each has a locale
// key (see slugKeys and the locale test): terminal text never reaches the
// cashier, only these.
const (
	declineOutcomeUnknown      = "outcome_unknown" // core's name: may have been charged
	declineRefundUnknown       = "refund_outcome_unknown"
	declineRefundNotSent       = "refund_not_sent"
	declineInvalidReader       = "invalid_reader"
	declineNotConfigured       = "not_configured"
	declineInvalidAmount       = "invalid_amount"
	declineInvalidPassword     = "invalid_password"
	declineCurrencyMismatch    = "currency_mismatch"
	declineCurrencyUnsupported = "currency_unsupported"
	declineUnknownOriginal     = "unknown_original_payment"
	declineInvalidRefund       = "invalid_refund_amount"
	declineUnreachable         = "terminal_unreachable"
	declineNoReply             = "no_reply"
	declineNotPermitted        = "not_permitted"
	declineRegistration        = "registration_failed"
	declineTerminalBusy        = "terminal_busy"
	declineCancelled           = "cancelled_on_terminal"
	declineGeneric             = "declined"
)

// slugKeys maps every decline slug the plugin can emit to its locale key.
var slugKeys = map[string]string{
	declineOutcomeUnknown:      "payment_zvt.pay.unknown_body",
	declineRefundUnknown:       "payment_zvt.err.refund_unknown",
	declineRefundNotSent:       "payment_zvt.err.refund_not_sent",
	declineInvalidReader:       "payment_zvt.err.invalid_reader",
	declineNotConfigured:       "payment_zvt.err.not_configured",
	declineInvalidAmount:       "payment_zvt.err.invalid_amount",
	declineInvalidPassword:     "payment_zvt.err.invalid_password",
	declineCurrencyMismatch:    "payment_zvt.err.currency_mismatch",
	declineCurrencyUnsupported: "payment_zvt.err.currency_unsupported",
	declineUnknownOriginal:     "payment_zvt.err.unknown_original_payment",
	declineInvalidRefund:       "payment_zvt.err.invalid_refund_amount",
	declineUnreachable:         "payment_zvt.pay.unreachable",
	declineNoReply:             "payment_zvt.pay.no_reply",
	declineNotPermitted:        "payment_zvt.err.not_permitted",
	declineRegistration:        "payment_zvt.err.registration_failed",
	declineTerminalBusy:        "payment_zvt.decline.terminal_busy",
	declineCancelled:           "payment_zvt.decline.cancelled_on_terminal",
	declineGeneric:             "payment_zvt.decline.generic",
}

// Result is what the hook prints and how it exits: Exit 0 approves (or a
// read-only hook succeeds), non-zero declines; an outcome_unknown answer also
// exits non-zero with its decline_code, which core reads as "may have been
// charged" (universal-till pos_api.go, ut-docs#6600).
type Result struct {
	Body []byte
	Exit int
}

const (
	exitOK       = 0
	exitDeclined = 2
)

func result(fields map[string]any, exit int) Result {
	b, _ := json.Marshal(fields)
	return Result{Body: b, Exit: exit}
}

func declined(amount int64, currency, code string) Result {
	return result(map[string]any{
		"provider": "zvt", "amount": amount, "currency": currency,
		"outcome": "declined", "decline_code": code,
	}, exitDeclined)
}

// approvedCard is the card-present part of an approval: brand-less, last four
// only. The decoder never hands the plugin more than that.
type approvedCard struct {
	Ref        string `json:"ref"`
	Last4      string `json:"last4,omitempty"`
	TerminalID string `json:"tid,omitempty"`
	Trace      int64  `json:"trace,omitempty"`
}

func approved(amount int64, currency string, c approvedCard) Result {
	f := map[string]any{
		"provider": "zvt", "amount": amount, "currency": currency,
		"outcome": "approved", "transaction_ref": c.Ref,
	}
	if c.Last4 != "" {
		f["masked_pan"] = "****" + c.Last4
	}
	if c.TerminalID != "" {
		f["terminal_id"] = c.TerminalID
	}
	if c.Trace > 0 {
		f["trace_id"] = c.Trace
	}
	return result(f, exitOK)
}

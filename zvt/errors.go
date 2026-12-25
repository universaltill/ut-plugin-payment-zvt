package zvt

import "errors"

var (
	ErrAmountRange   = errors.New("zvt: amount out of range for field")
	ErrBadBCD        = errors.New("zvt: invalid BCD")
	ErrFrameTooLarge = errors.New("zvt: frame data larger than 65535 bytes")
)

var (
	ErrTruncated = errors.New("zvt: truncated data")
	ErrBadTLV    = errors.New("zvt: malformed TLV")
	ErrBadField  = errors.New("zvt: invalid field")
)

var (
	// ErrNoAck: no 80 00 / 84 xx within T3. For a payment, refund, reversal or
	// end-of-day it comes wrapped in ErrOutcomeUnknown: only the answer may be lost.
	ErrNoAck = errors.New("zvt: terminal did not acknowledge the command within T3")
	// ErrOutcomeUnknown: the command was written and the sequence did not end with
	// a clear answer. Never an automatic decline and never an automatic approve.
	ErrOutcomeUnknown = errors.New("zvt: transaction outcome unknown")
	ErrNoPending      = errors.New("zvt: no transaction pending")
	// ErrApproved: Abort refused, because an approving 04 0F was already
	// acknowledged.
	ErrApproved     = errors.New("zvt: the terminal already approved and was acknowledged; no stop is sent")
	ErrStaleConn    = errors.New("zvt: connection is stale after an unresolved transaction; close it and dial again")
	ErrBusy         = errors.New("zvt: a transaction is already pending on this connection")
	ErrNoCompletion = errors.New("zvt: no completion from terminal")
	// ErrTimeout is what a Conn.Read returns when its timeout expires with no data.
	ErrTimeout = errors.New("zvt: read timeout")
	// ErrNotWritten is what a Conn.Write returns when it is certain that no byte
	// left. Any other write error of a payment command leaves its outcome unknown.
	ErrNotWritten = errors.New("zvt: nothing was written")
)

// NegativeError is an 84 xx response.
type NegativeError struct{ Code byte }

func (e *NegativeError) Error() string {
	return "zvt: terminal refused the command, code " + hexString([]byte{e.Code})
}

// AbortError is a 06 1E from the terminal in end-of-day. For authorisation,
// reversal and refund it is reported as a Result with Aborted set instead.
type AbortError struct{ Code byte }

func (e *AbortError) Error() string {
	return "zvt: terminal aborted, code " + hexString([]byte{e.Code})
}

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
	// ErrNoAck: no 80 00 / 84 xx within T3. The command was not accepted
	// as far as the ECR can tell; the caller closes the socket and retries
	// or fails (PA00P016 section 3.4).
	ErrNoAck = errors.New("zvt: terminal did not acknowledge the command within T3")
	// ErrOutcomeUnknown: the terminal accepted a transaction (80 00) but the
	// ECR never saw its result (no 04 0F). Never an automatic decline and
	// never an automatic approve (PA00P016 section 4).
	ErrOutcomeUnknown = errors.New("zvt: transaction outcome unknown")
	ErrNoPending      = errors.New("zvt: no transaction pending")
	ErrStaleConn      = errors.New("zvt: connection is stale after an unresolved transaction; close it and dial again")
	ErrBusy           = errors.New("zvt: a transaction is already pending on this connection")
	ErrNoCompletion   = errors.New("zvt: no completion from terminal")
	// ErrTimeout is what a Conn.Read returns when its timeout expires with no data.
	ErrTimeout = errors.New("zvt: read timeout")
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

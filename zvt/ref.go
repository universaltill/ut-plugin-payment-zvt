package zvt

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// BuildTransactionRef builds the design's transaction_ref:
// zvt1:<terminal_id>:<yyyymmdd>:<trace>:<receipt> (digits only, well under 128
// ASCII characters). The receipt number alone wraps at 9999, so terminal id,
// date and trace are part of the ref. The year comes from now because BMP 0D
// carries no year (UNVERIFIED format). A terminal that omitted its id or the
// receipt number yields an error, never a ref that cannot be parsed back.
func BuildTransactionRef(si *StatusInfo, now time.Time) (string, error) {
	if len(si.TerminalID) != 8 || !si.HasReceipt || si.Trace < 0 {
		return "", ErrBadField // no buildable reference: the caller answers outcome_unknown
	}
	date := now.Format("20060102")
	if len(si.Date) == 4 {
		// MMDD from the terminal; pick the latest year that is not after now.
		year := now.Year()
		if si.Date > now.Format("0102") {
			year--
		}
		date = fmt.Sprintf("%04d%s", year, si.Date)
	}
	return fmt.Sprintf("zvt1:%s:%s:%06d:%04d", si.TerminalID, date, si.Trace, si.Receipt), nil
}

// TxnRef is a parsed transaction_ref.
type TxnRef struct {
	TerminalID string
	Date       string
	Trace      int64
	Receipt    int64
}

// ParseTransactionRef is the inverse of BuildTransactionRef; anything that is
// not exactly a zvt1 ref is rejected (callers answer unknown_original_payment).
func ParseTransactionRef(s string) (TxnRef, bool) {
	p := strings.Split(s, ":")
	if len(p) != 5 || p[0] != "zvt1" || len(p[1]) != 8 || len(p[2]) != 8 {
		return TxnRef{}, false
	}
	tr, e1 := strconv.ParseInt(p[3], 10, 64)
	rc, e2 := strconv.ParseInt(p[4], 10, 64)
	if e1 != nil || e2 != nil || tr < 0 || rc < 0 || rc > 9999 || len(p[3]) < 6 || len(p[3]) > 12 || len(p[4]) != 4 {
		return TxnRef{}, false
	}
	for _, d := range p[1] + p[2] {
		if d < '0' || d > '9' {
			return TxnRef{}, false
		}
	}
	return TxnRef{p[1], p[2], tr, rc}, true
}

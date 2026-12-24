package zvt

import "errors"

// Brand is a card group of the end-of-day split, in the order PA00P015 3.1.3
// lists them.
type Brand byte

const (
	BrandGirocard   Brand = 1
	BrandJCB        Brand = 2
	BrandMastercard Brand = 3
	BrandAmex       Brand = 4
	BrandVisa       Brand = 5
	BrandDiners     Brand = 6
	BrandRemaining  Brand = 7
	brandCount            = 7
)

func (b Brand) String() string {
	switch b {
	case BrandGirocard:
		return "girocard"
	case BrandJCB:
		return "jcb"
	case BrandMastercard:
		return "mastercard"
	case BrandAmex:
		return "amex"
	case BrandVisa:
		return "visa"
	case BrandDiners:
		return "diners"
	case BrandRemaining:
		return "remaining"
	}
	return "unknown"
}

// BrandTotal is one card group of the terminal's turnover. Count is one byte on
// the wire: a group with more than 255 payments cannot be counted right.
type BrandTotal struct {
	Brand  Brand
	Count  int64
	Amount int64 // minor units
}

// DaySplit is BMP 60: the receipt range and the groups that had turnover.
type DaySplit struct {
	ReceiptFrom, ReceiptTo int64
	Brands                 []BrandTotal
}

const daySplitLen = 2 + 2 + brandCount*(1+6)

// ErrTotalMismatch is returned by EoDReport.Verify when the groups do not add
// up to the terminal's total.
var ErrTotalMismatch = errors.New("zvt: brand split does not sum to total")

// parseDaySplit reads BMP 60: two 2-byte BCD receipt numbers, then per group a
// one-byte binary count and a 6-byte BCD turnover.
func parseDaySplit(b []byte) (*DaySplit, error) {
	if len(b) != daySplitLen {
		return nil, ErrBadField
	}
	from, e1 := DecodeBCD(b[0:2])
	to, e2 := DecodeBCD(b[2:4])
	if e1 != nil || e2 != nil {
		return nil, ErrBadBCD
	}
	out := &DaySplit{ReceiptFrom: from, ReceiptTo: to}
	b = b[4:]
	for i := 0; i < brandCount; i++ {
		r := b[i*7 : i*7+7]
		amt, err := DecodeBCD(r[1:])
		if err != nil {
			return nil, err
		}
		if r[0] != 0 || amt != 0 {
			out.Brands = append(out.Brands, BrandTotal{Brand(i + 1), int64(r[0]), amt})
		}
	}
	return out, nil
}

// EoDReport is the result of 06 50 / 06 10.
type EoDReport struct {
	ResultCode byte
	Total      int64
	Split      DaySplit
	HasSplit   bool // the terminal sent a readable BMP 60
	Trace      int64
	TerminalID string
	Time, Date string
	Partial    bool // a field after the known ones could not be read
}

// Verify checks that the groups sum to the terminal's total. A day without
// turnover (no groups, total 0) is valid.
func (r *EoDReport) Verify() error {
	var sum int64
	for _, b := range r.Split.Brands {
		sum += b.Amount
	}
	if sum != r.Total {
		return ErrTotalMismatch
	}
	return nil
}

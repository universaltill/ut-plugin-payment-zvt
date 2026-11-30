package zvt

import "errors"

// Brand identifiers for the end-of-day split. The fixed set is the spec's
// (Girocard, JCB, Eurocard, Amex, VISA, Diners, remaining cards; PA00P015
// section 3.1.3 via the notes). UNVERIFIED: the numeric ids below are this
// package's own and are not taken from the spec; the on-the-wire record
// layout in parseBrandRecords is likewise UNVERIFIED.
type Brand byte

const (
	BrandGirocard  Brand = 1
	BrandJCB       Brand = 2
	BrandEurocard  Brand = 3
	BrandAmex      Brand = 4
	BrandVisa      Brand = 5
	BrandDiners    Brand = 6
	BrandRemaining Brand = 7
)

func (b Brand) String() string {
	switch b {
	case BrandGirocard:
		return "girocard"
	case BrandJCB:
		return "jcb"
	case BrandEurocard:
		return "eurocard"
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

// BrandTotal is one row of the terminal's per-brand turnover.
type BrandTotal struct {
	Brand       Brand
	Count       int64
	Amount      int64 // minor units
	ReceiptFrom int64
	ReceiptTo   int64
}

const brandRecordLen = 1 + 2 + 6 + 2 + 2

// ErrTotalMismatch is returned by EoDReport.Verify when the brand rows do not
// add up to the terminal's total.
var ErrTotalMismatch = errors.New("zvt: brand split does not sum to total")

func parseBrandRecords(b []byte) ([]BrandTotal, error) {
	if len(b)%brandRecordLen != 0 {
		return nil, ErrBadField
	}
	var out []BrandTotal
	for len(b) > 0 {
		r := b[:brandRecordLen]
		b = b[brandRecordLen:]
		cnt, e1 := DecodeBCD(r[1:3])
		amt, e2 := DecodeBCD(r[3:9])
		from, e3 := DecodeBCD(r[9:11])
		to, e4 := DecodeBCD(r[11:13])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			return nil, ErrBadBCD
		}
		out = append(out, BrandTotal{Brand(r[0]), cnt, amt, from, to})
	}
	return out, nil
}

// EoDReport is the result of 06 50 / 06 10.
type EoDReport struct {
	ResultCode byte
	Total      int64
	Brands     []BrandTotal
	Trace      int64
	Time, Date string
	Partial    bool // unparsed BMPs followed (for example BMP 9A, format UNVERIFIED)
}

// Verify checks that the brand rows sum to the terminal total. A zero-turnover
// day (no rows, total 0) is valid, not an error.
func (r *EoDReport) Verify() error {
	var sum int64
	for _, b := range r.Brands {
		sum += b.Amount
	}
	if sum != r.Total {
		return ErrTotalMismatch
	}
	return nil
}

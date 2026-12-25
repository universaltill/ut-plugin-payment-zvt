package zvt

import "errors"

// Registration config byte bits (PA00P015 section 2.1).
const (
	RegECRPrintsPayment    = 0x02
	RegECRPrintsAdmin      = 0x04
	RegIntermediateStatus  = 0x08
	RegECRControlsPayment  = 0x10
	RegECRControlsAdmin    = 0x20
	RegECRPrintsViaTextBlk = 0x80
)

// pwBCD packs the 6-digit ZVT password into 3 BCD bytes.
func pwBCD(p string) ([]byte, error) {
	if len(p) != 6 {
		return nil, errors.New("zvt: password must be 6 digits")
	}
	out := make([]byte, 3)
	for i := 0; i < 6; i++ {
		c := p[i]
		if c < '0' || c > '9' {
			return nil, errors.New("zvt: password must be 6 digits")
		}
		if i%2 == 0 {
			out[i/2] = (c - '0') << 4
		} else {
			out[i/2] |= c - '0'
		}
	}
	return out, nil
}

// Ack is the ECR's acknowledgement of a PT message: 80 00 00.
func Ack() APDU { return APDU{0x80, 0x00, nil} }

type RegistrationOpts struct {
	Password string // 6 digits
	Config   byte
	Currency uint16 // ISO 4217 numeric as BCD; 0 omits
}

// BuildRegistration builds 06 00. Layout from the notes:
// password(3) config(1) [currency(2)]. The optional service byte and TLV
// permitted-command list (tag 14 character set) are not sent: UNVERIFIED.
func BuildRegistration(o RegistrationOpts) (APDU, error) {
	pw, err := pwBCD(o.Password)
	if err != nil {
		return APDU{}, err
	}
	d := append(pw, o.Config)
	if o.Currency != 0 {
		cc, err := EncodeBCD(int64(o.Currency), 2)
		if err != nil {
			return APDU{}, err
		}
		d = append(d, cc...)
	}
	return APDU{0x06, 0x00, d}, nil
}

type AuthOpts struct {
	Amount          int64 // minor units, excluding tip
	Currency        uint16
	TipAmount       *int64 // slice 1 never sets this (design section 3)
	PartialApproval bool   // slice 1 never sets this (design section 3)
}

// BuildAuthorisation builds 06 01: BMP 04 amount, 49 currency, optional 06
// TLV container (1F36 tip, 1F70 partial). 1F1F is never sent: see TagReceiptSync.
func BuildAuthorisation(o AuthOpts) (APDU, error) {
	total := o.Amount
	if o.TipAmount != nil {
		if *o.TipAmount < 0 {
			return APDU{}, ErrAmountRange
		}
		total += *o.TipAmount // BMP 04 must be payment + tip (13.09)
	}
	amt, err := EncodeBCD(total, 6)
	if err != nil || o.Amount <= 0 {
		return APDU{}, ErrAmountRange
	}
	d := appendBMP(nil, BMPAmount, amt)
	if o.Currency != 0 {
		cc, err := EncodeBCD(int64(o.Currency), 2)
		if err != nil {
			return APDU{}, err
		}
		d = appendBMP(d, BMPCurrency, cc)
	}
	var tlvs []TLV
	if o.TipAmount != nil {
		tip, _ := EncodeBCD(*o.TipAmount, 6)
		tlvs = append(tlvs, TLV{TagTip, tip})
	}
	if o.PartialApproval {
		// UNVERIFIED: value of 1F70 (notes only say the tag signals support).
		tlvs = append(tlvs, TLV{TagPartialApproval, []byte{0x01}})
	}
	if len(tlvs) > 0 {
		enc, err := EncodeTLV(tlvs)
		if err != nil {
			return APDU{}, err
		}
		cont, err := tlvContainerBytes(enc)
		if err != nil {
			return APDU{}, err
		}
		d = appendBMP(d, BMPTLV, cont)
	}
	return APDU{0x06, 0x01, d}, nil
}

func tlvContainerBytes(enc []byte) ([]byte, error) {
	switch n := len(enc); {
	case n < 0x80:
		return append([]byte{byte(n)}, enc...), nil
	case n <= 0xFF:
		return append([]byte{0x81, byte(n)}, enc...), nil
	case n <= 0xFFFF:
		return append([]byte{0x82, byte(n >> 8), byte(n)}, enc...), nil
	}
	return nil, ErrBadTLV
}

type ReversalOpts struct {
	Password string
	Receipt  int64  // BMP 87, 0..9999
	Amount   *int64 // optional match amount
}

// BuildReversal builds 06 30: password, BMP 87 receipt number, optional BMP 04.
func BuildReversal(o ReversalOpts) (APDU, error) {
	pw, err := pwBCD(o.Password)
	if err != nil {
		return APDU{}, err
	}
	rn, err := EncodeBCD(o.Receipt, 2)
	if err != nil {
		return APDU{}, err
	}
	d := appendBMP(pw, BMPReceiptNo, rn)
	if o.Amount != nil {
		a, err := EncodeBCD(*o.Amount, 6)
		if err != nil {
			return APDU{}, err
		}
		d = appendBMP(d, BMPAmount, a)
	}
	return APDU{0x06, 0x30, d}, nil
}

type RefundOpts struct {
	Password string
	Amount   int64
	Currency uint16
}

// BuildRefund builds 06 31: password, BMP 04, optional BMP 49. It carries no
// link to an original payment (PA00P015 section 2.15).
func BuildRefund(o RefundOpts) (APDU, error) {
	pw, err := pwBCD(o.Password)
	if err != nil {
		return APDU{}, err
	}
	a, err := EncodeBCD(o.Amount, 6)
	if err != nil {
		return APDU{}, err
	}
	d := appendBMP(pw, BMPAmount, a)
	if o.Currency != 0 {
		cc, err := EncodeBCD(int64(o.Currency), 2)
		if err != nil {
			return APDU{}, err
		}
		d = appendBMP(d, BMPCurrency, cc)
	}
	return APDU{0x06, 0x31, d}, nil
}

// BuildEndOfDay builds 06 50 (password only).
func BuildEndOfDay(password string) (APDU, error) {
	pw, err := pwBCD(password)
	return APDU{0x06, 0x50, pw}, err
}

// BuildTurnoverTotals builds 06 10, Send Turnover Totals (section 2.43).
// UNVERIFIED: that it takes only the password.
func BuildTurnoverTotals(password string) (APDU, error) {
	pw, err := pwBCD(password)
	return APDU{0x06, 0x10, pw}, err
}

// BuildRepeatReceipt builds 06 20 with service byte 03: send the 04 0F of the
// last transaction, print nothing (2.21, table 5).
func BuildRepeatReceipt(password string) (APDU, error) {
	pw, err := pwBCD(password)
	return APDU{0x06, 0x20, append(pw, BMPService, 0x03)}, err
}

// BuildAbort builds 06 B0 (2.24). The PT is master during a payment, and
// whether it stops then "depends on the implementation of the PT".
func BuildAbort() APDU { return APDU{0x06, 0xB0, nil} }

// BuildStatusEnquiry builds 05 01 without data. A PT may use it to start its own
// timed work, such as an automatic end-of-day (2.58).
func BuildStatusEnquiry() APDU { return APDU{0x05, 0x01, nil} }

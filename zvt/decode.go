package zvt

import "strconv"

// StatusInfo is a decoded 04 0F. It deliberately has no field that can hold
// a full PAN, expiry, or raw bytes of those fields.
type StatusInfo struct {
	HasResult  bool
	ResultCode byte // BMP 27. UNVERIFIED: 00 = success is assumed; other values are passed through
	Amount     int64
	Trace      int64
	OrigTrace  int64
	Receipt    int64
	HasReceipt bool
	TerminalID string // 8 digits
	Time       string // HHMMSS
	Date       string // MMDD, UNVERIFIED format
	Currency   int64
	CardType   byte // BMP 8A, raw: name mapping UNVERIFIED
	NetCard    byte // BMP 8C, raw
	PANLast4   string
	AID        string // hex of BMP 3B, UNVERIFIED length
	Tip        int64
	HasTip     bool
	Tippable   bool // TLV 1F3B bit 0x01
	SyncRcpt   string
	Brands     []BrandTotal // end-of-day, BMP 60
	// Unparsed is set when an unknown BMP stopped parsing. Only its tag is
	// kept: the bytes after it could hold the PAN and are dropped.
	Unparsed    bool
	UnparsedTag byte
}

// DecodeStatusInfo parses the data block of 04 0F.
func DecodeStatusInfo(data []byte) (*StatusInfo, error) {
	fields, rest, err := ParseBMPs(data)
	if err != nil {
		return nil, err
	}
	si := &StatusInfo{}
	if len(rest) > 0 {
		si.Unparsed, si.UnparsedTag = true, rest[0]
	}
	for _, f := range fields {
		var err error
		switch f.Tag {
		case BMPResult:
			si.HasResult, si.ResultCode = true, f.Value[0]
		case BMPAmount:
			si.Amount, err = DecodeBCD(f.Value)
		case BMPTrace:
			si.Trace, err = DecodeBCD(f.Value)
		case BMPOrigTrace:
			si.OrigTrace, err = DecodeBCD(f.Value)
		case BMPReceiptNo:
			si.Receipt, err = DecodeBCD(f.Value)
			si.HasReceipt = err == nil
		case BMPTerminalID:
			var v int64
			if v, err = DecodeBCD(f.Value); err == nil {
				si.TerminalID = pad(v, 8)
			}
		case BMPTime:
			var v int64
			if v, err = DecodeBCD(f.Value); err == nil {
				si.Time = pad(v, 6)
			}
		case BMPDate:
			var v int64
			if v, err = DecodeBCD(f.Value); err == nil {
				si.Date = pad(v, 4)
			}
		case BMPCurrency:
			si.Currency, err = DecodeBCD(f.Value)
		case BMPCardType:
			si.CardType = f.Value[0]
		case BMPNetCardType:
			si.NetCard = f.Value[0]
		case BMPPAN:
			si.PANLast4 = last4(f.Value) // the rest is dropped here
		case BMPAID:
			si.AID = hexString(f.Value)
		case BMPTLV:
			err = si.applyTLV(f.Value)
		case BMPSingleAmts:
			si.Brands, err = parseBrandRecords(f.Value)
		}
		// BMP 0E (expiry), 19, 01-03 are consumed and ignored.
		if err != nil {
			return nil, err
		}
	}
	return si, nil
}

func (si *StatusInfo) applyTLV(b []byte) error {
	tlvs, err := ParseTLV(b)
	if err != nil {
		return err
	}
	for _, t := range tlvs {
		switch t.Tag {
		case TagTip:
			v, err := DecodeBCD(t.Value)
			if err != nil {
				return err
			}
			si.Tip, si.HasTip = v, true
		case TagTippable:
			si.Tippable = len(t.Value) > 0 && t.Value[0]&0x01 != 0
		case TagReceiptSync:
			si.SyncRcpt = string(t.Value) // UNVERIFIED: ASCII
		}
	}
	return nil
}

func pad(v int64, n int) string {
	s := strconv.FormatInt(v, 10)
	for len(s) < n {
		s = "0" + s
	}
	return s
}

const hexDigits = "0123456789ABCDEF"

func hexString(b []byte) string {
	out := make([]byte, 0, len(b)*2)
	for _, x := range b {
		out = append(out, hexDigits[x>>4], hexDigits[x&0x0F])
	}
	return string(out)
}

// last4 returns the last four digits of a BCD PAN field (trailing F padding
// stripped). Masked fields (E nibbles) yield "". Nothing else is kept.
func last4(b []byte) string {
	var nib []byte
	for _, x := range b {
		nib = append(nib, x>>4, x&0x0F)
	}
	for len(nib) > 0 && nib[len(nib)-1] == 0x0F {
		nib = nib[:len(nib)-1]
	}
	if len(nib) < 4 {
		return ""
	}
	out := make([]byte, 4)
	for i, n := range nib[len(nib)-4:] {
		if n > 9 {
			return ""
		}
		out[i] = '0' + n
	}
	return string(out)
}

// IntermediateStatus is a decoded 04 FF.
type IntermediateStatus struct {
	Code      byte
	Slug      string
	T4Minutes int // 0 = not supplied
}

var intermediateSlugs = map[byte]string{
	0x00: "waiting_amount_confirmation", 0x01: "watch_pin_pad", 0x02: "watch_pin_pad",
	0x03: "not_accepted", 0x04: "waiting_host", 0x05: "auto_reversal",
	0x06: "post_bookings", 0x07: "card_not_admitted", 0x08: "card_unknown",
	0x09: "card_expired", 0x0A: "insert_card", 0x0B: "remove_card",
	0x0C: "card_not_readable", 0x0D: "processing_error", 0x0E: "please_wait",
	0x0F: "auto_end_of_day",
	// Codes above 0x0F: table not transcribed (the notes list 0..0x0F only).
}

// DecodeIntermediate parses 04 FF data: status byte and, UNVERIFIED layout,
// an optional T4 timeout byte in minutes. Unknown codes get the neutral slug.
func DecodeIntermediate(data []byte) (IntermediateStatus, error) {
	if len(data) == 0 {
		return IntermediateStatus{}, ErrTruncated
	}
	st := IntermediateStatus{Code: data[0], Slug: "follow_terminal"}
	if s, ok := intermediateSlugs[data[0]]; ok {
		st.Slug = s
	}
	if len(data) > 1 {
		st.T4Minutes = int(data[1])
	}
	return st, nil
}

package zvt

import "strconv"

// StatusInfo is a decoded 04 0F. It deliberately has no field that can hold
// a full PAN, expiry, or raw bytes of those fields.
type StatusInfo struct {
	HasResult  bool
	ResultCode byte // BMP 27: 00 = no error (chapter 10)
	Amount     int64
	Trace      int64
	OrigTrace  int64
	Receipt    int64
	HasReceipt bool
	TerminalID string // 8 digits
	Time       string // HHMMSS
	Date       string // MMDD
	Currency   int64
	CardType   byte // BMP 8A, raw: name mapping UNVERIFIED
	NetCard    byte // BMP 8C, raw
	PANLast4   string
	AID        string // hex of BMP 3B
	Tip        int64
	HasTip     bool
	Tippable   bool      // TLV 1F3B bit 0x01
	Split      *DaySplit // end-of-day, BMP 60
	SplitBad   bool      // BMP 60 came but could not be read
	TLVBad     bool      // the TLV container could not be read to its end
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
		// Result, amount, receipt, trace and terminal id identify the money: bad
		// data there is an error. Everything else must not lose the decision.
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
			if v, e := DecodeBCD(f.Value); e == nil {
				si.Time = pad(v, 6)
			}
		case BMPDate:
			if v, e := DecodeBCD(f.Value); e == nil {
				si.Date = pad(v, 4)
			}
		case BMPCurrency:
			si.Currency, _ = DecodeBCD(f.Value)
		case BMPCardType:
			si.CardType = f.Value[0]
		case BMPNetCardType:
			si.NetCard = f.Value[0]
		case BMPPAN:
			si.PANLast4 = last4(f.Value) // the rest is dropped here
		case BMPAID:
			si.AID = hexString(f.Value)
		case BMPTLV:
			si.applyTLV(f.Value)
		case BMPSingleAmts:
			var e error
			si.Split, e = parseDaySplit(f.Value)
			si.SplitBad = e != nil
		}
		// BMP 0E (expiry), 19, 01-03 are consumed and ignored.
		if err != nil {
			return nil, err
		}
	}
	return si, nil
}

func (si *StatusInfo) applyTLV(b []byte) {
	tlvs, err := ParseTLV(b)
	si.TLVBad = err != nil
	for _, t := range tlvs {
		switch t.Tag {
		case TagTip:
			if v, err := DecodeBCD(t.Value); err == nil {
				si.Tip, si.HasTip = v, true
			} else {
				si.TLVBad = true
			}
		case TagTippable:
			si.Tippable = len(t.Value) > 0 && t.Value[0]&0x01 != 0
		case TagLongTrace:
			if v, err := DecodeBCD(t.Value); err == nil && si.Trace == 0 {
				si.Trace = v
			}
		}
	}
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

// intermediateSlugs covers table 17 (3.7) for a payment. 41..5D repeat 01..1D
// with "please remove card" added.
var intermediateSlugs = map[byte]string{
	0x00: "waiting_amount_confirmation", 0x01: "watch_pin_pad", 0x02: "watch_pin_pad",
	0x03: "not_accepted", 0x04: "waiting_host", 0x05: "auto_reversal",
	0x06: "post_bookings", 0x07: "card_not_admitted", 0x08: "card_unknown",
	0x09: "card_expired", 0x0A: "insert_card", 0x0B: "remove_card",
	0x0C: "card_not_readable", 0x0D: "processing_error", 0x0E: "please_wait",
	0x0F: "auto_end_of_day", 0x10: "card_not_admitted", 0x12: "processing_error",
	0x13: "not_accepted", 0x14: "not_accepted", 0x15: "wrong_pin", 0x16: "not_accepted",
	0x17: "please_wait", 0x18: "wrong_pin", 0x19: "card_not_readable", 0x1D: "not_accepted",
	0x28: "please_wait", 0x29: "please_wait", 0x2B: "please_wait", 0x2C: "please_wait",
	0x4B: "remove_card", 0x68: "please_wait", 0x6A: "watch_pin_pad", 0x6B: "watch_pin_pad",
	0x6C: "watch_pin_pad", 0x6D: "watch_pin_pad", 0xC8: "waiting_cashier",
	0xD2: "waiting_host", 0xD3: "waiting_host",
}

// DecodeIntermediate parses 04 FF data (3.7): status byte, then optionally the
// new T4 in minutes (one BCD byte) and a TLV container. The spec's own examples
// leave the minutes out in front of the container, so a 06 followed by a
// length that fits the rest is read as the container. Unknown codes get the neutral slug.
func DecodeIntermediate(data []byte) (IntermediateStatus, error) {
	if len(data) == 0 {
		return IntermediateStatus{}, ErrTruncated
	}
	st := IntermediateStatus{Code: data[0], Slug: "follow_terminal"}
	s, ok := intermediateSlugs[data[0]]
	if !ok && data[0] >= 0x41 && data[0] <= 0x5D {
		s, ok = intermediateSlugs[data[0]-0x40]
	}
	if ok {
		st.Slug = s
	}
	container := len(data) > 2 && data[1] == BMPTLV && int(data[2]) == len(data)-3
	if len(data) > 1 && !container {
		if m, err := DecodeBCD(data[1:2]); err == nil {
			st.T4Minutes = int(m)
		}
	}
	return st, nil
}

// decodeTerminalStatus reads the 06 0F of a Status Enquiry (2.58.5):
// [<SW-version LLLVAR>] <terminal status code> [06 <TLV>]. ok is false when no
// code is there.
func decodeTerminalStatus(d []byte) (code byte, ok bool) {
	if len(d) > 3 && d[0]&0xF0 == 0xF0 && d[1]&0xF0 == 0xF0 && d[2]&0xF0 == 0xF0 {
		n := int(d[0]&0x0F)*100 + int(d[1]&0x0F)*10 + int(d[2]&0x0F)
		if len(d) <= 3+n {
			return 0, false
		}
		d = d[3+n:]
	}
	if len(d) == 0 {
		return 0, false
	}
	return d[0], true
}

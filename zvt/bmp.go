package zvt

// BMP tags (PA00P015 section 3.1). Each is a one-byte tag followed by data
// whose length is fixed or LLVAR/LLLVAR. Lengths marked UNVERIFIED are not
// confirmed by the public notes in docs/zvt-spec-notes.md.
const (
	BMPTimeout     = 0x01
	BMPMaxStatus   = 0x02
	BMPService     = 0x03
	BMPAmount      = 0x04 // 6-byte BCD, minor units
	BMPTLV         = 0x06 // TLV container
	BMPTrace       = 0x0B // 3-byte BCD
	BMPTime        = 0x0C // 3 bytes HHMMSS
	BMPDate        = 0x0D // UNVERIFIED: 2 bytes MMDD (BMP 0D format unconfirmed)
	BMPExpiry      = 0x0E // UNVERIFIED: 2 bytes YYMM; always dropped
	BMPPaymentType = 0x19
	BMPPAN         = 0x22 // LLVAR BCD; card data, reduced to last4 immediately
	BMPResult      = 0x27
	BMPTerminalID  = 0x29 // 4-byte BCD
	BMPOrigTrace   = 0x37 // UNVERIFIED: 3-byte BCD
	BMPAID         = 0x3B // UNVERIFIED: 8 bytes
	BMPCurrency    = 0x49 // 2-byte BCD
	BMPSingleAmts  = 0x60 // end-of-day brand split; UNVERIFIED record layout
	BMPReceiptNo   = 0x87 // 2-byte BCD, wraps at 9999
	BMPCardType    = 0x8A
	BMPNetCardType = 0x8C
)

type bmpKind int

const (
	fixed bmpKind = iota
	llvar
	lllvar
	tlvContainer
)

type bmpSpec struct {
	kind bmpKind
	n    int
}

var bmpTable = map[byte]bmpSpec{
	BMPTimeout: {fixed, 1}, BMPMaxStatus: {fixed, 1}, BMPService: {fixed, 1},
	BMPAmount: {fixed, 6}, BMPTLV: {tlvContainer, 0}, BMPTrace: {fixed, 3},
	BMPTime: {fixed, 3}, BMPDate: {fixed, 2}, BMPExpiry: {fixed, 2},
	BMPPaymentType: {fixed, 1}, BMPPAN: {llvar, 0}, BMPResult: {fixed, 1},
	BMPTerminalID: {fixed, 4}, BMPOrigTrace: {fixed, 3}, BMPAID: {fixed, 8},
	BMPCurrency: {fixed, 2}, BMPSingleAmts: {lllvar, 0}, BMPReceiptNo: {fixed, 2},
	BMPCardType: {fixed, 1}, BMPNetCardType: {fixed, 1},
}

// Field is one decoded bitmap element.
type Field struct {
	Tag   byte
	Value []byte
}

// ParseBMPs walks a BMP sequence. An unknown tag cannot be skipped (its
// length is unknown), so parsing stops and the remaining bytes, tag included,
// are returned as rest. A known tag whose data is cut short is an error.
func ParseBMPs(b []byte) (fields []Field, rest []byte, err error) {
	for len(b) > 0 {
		tag := b[0]
		spec, ok := bmpTable[tag]
		if !ok {
			return fields, b, nil
		}
		body := b[1:]
		var n, hdr int
		switch spec.kind {
		case fixed:
			n = spec.n
		case llvar, lllvar:
			digits := 2
			if spec.kind == lllvar {
				digits = 3
			}
			if len(body) < digits {
				return fields, nil, ErrTruncated
			}
			for i := 0; i < digits; i++ { // length digits are F0..F9 bytes
				if body[i]&0xF0 != 0xF0 || body[i]&0x0F > 9 {
					return fields, nil, ErrBadField
				}
				n = n*10 + int(body[i]&0x0F)
			}
			hdr = digits
		case tlvContainer:
			if len(body) < 1 {
				return fields, nil, ErrTruncated
			}
			n, hdr = int(body[0]), 1
			switch {
			case body[0] == 0x81 && len(body) >= 2:
				n, hdr = int(body[1]), 2
			case body[0] == 0x82 && len(body) >= 3:
				n, hdr = int(body[1])<<8|int(body[2]), 3
			case body[0] >= 0x81:
				return fields, nil, ErrTruncated
			}
		}
		if len(body) < hdr+n {
			return fields, nil, ErrTruncated
		}
		fields = append(fields, Field{tag, append([]byte(nil), body[hdr:hdr+n]...)})
		b = body[hdr+n:]
	}
	return fields, nil, nil
}

// appendBMP writes tag + fixed-size data.
func appendBMP(dst []byte, tag byte, data []byte) []byte {
	return append(append(dst, tag), data...)
}

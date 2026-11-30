package zvt

// TLV is one tag-length-value element. Tags are one byte, or two bytes when
// the first byte's low five bits are 1F (1F1F, 1F36, 1F3B, 1F70, ...).
// UNVERIFIED: the BER-style length (short form, 81 nn, 82 nn nn) is taken
// from general ZVT practice; PA00P015 13.09 notes only name the tags.
type TLV struct {
	Tag   uint16
	Value []byte
}

// Tags this package knows. Value encodings other than the BCD tip amount are
// UNVERIFIED (see docs/zvt-spec-notes.md).
const (
	TagReceiptSync     = 0x1F1F // ECR/PT receipt number sync (PA00P015 section 4)
	TagTip             = 0x1F36 // tip amount, BCD (13.09)
	TagTippable        = 0x1F3B // bit 0x01: tippable transaction (13.09)
	TagPartialApproval = 0x1F70 // ECR can handle partial approval (13.07+)
)

// EncodeTLV serialises elements back to back.
func EncodeTLV(in []TLV) ([]byte, error) {
	var out []byte
	for _, e := range in {
		if e.Tag > 0xFF {
			out = append(out, byte(e.Tag>>8), byte(e.Tag))
		} else {
			out = append(out, byte(e.Tag))
		}
		switch n := len(e.Value); {
		case n < 0x80:
			out = append(out, byte(n))
		case n <= 0xFF:
			out = append(out, 0x81, byte(n))
		case n <= 0xFFFF:
			out = append(out, 0x82, byte(n>>8), byte(n))
		default:
			return nil, ErrBadTLV
		}
		out = append(out, e.Value...)
	}
	return out, nil
}

// ParseTLV parses a complete TLV sequence; anything malformed is an error.
func ParseTLV(b []byte) ([]TLV, error) {
	var out []TLV
	for len(b) > 0 {
		tag := uint16(b[0])
		i := 1
		if b[0]&0x1F == 0x1F {
			if len(b) < 2 {
				return nil, ErrBadTLV
			}
			tag = tag<<8 | uint16(b[1])
			i = 2
		}
		if len(b) <= i {
			return nil, ErrBadTLV
		}
		n := int(b[i])
		i++
		switch {
		case n == 0x81:
			if len(b) < i+1 {
				return nil, ErrBadTLV
			}
			n = int(b[i])
			i++
			if n < 0x80 {
				return nil, ErrBadTLV
			}
		case n == 0x82:
			if len(b) < i+2 {
				return nil, ErrBadTLV
			}
			n = int(b[i])<<8 | int(b[i+1])
			i += 2
		case n > 0x82:
			return nil, ErrBadTLV
		}
		if len(b) < i+n {
			return nil, ErrBadTLV
		}
		out = append(out, TLV{tag, append([]byte(nil), b[i:i+n]...)})
		b = b[i+n:]
	}
	return out, nil
}

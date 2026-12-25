package zvt

// TLV is one tag-length-value element (PA00P015 chapter 9). A tag is one byte;
// when its low five bits are 1F another byte follows, and one more for as long
// as the top bit of the last byte is set (1F36, 1F8001). Lengths are BER style:
// one byte, 81 nn or 82 nn nn.
type TLV struct {
	Tag   uint32
	Value []byte
}

// Tags this package knows.
const (
	TagTextLine        = 0x07
	TagAttribute       = 0x09
	TagPrintTexts      = 0x25
	TagReceiptType     = 0x1F07
	TagLongTrace       = 0x1F2B // trace numbers above six digits; BMP 0B is then 000000
	TagTip             = 0x1F36 // tip amount, BCD (13.09)
	TagTippable        = 0x1F3B // bit 0x01: tippable transaction (13.09)
	TagPartialApproval = 0x1F70 // ECR can handle partial approval (13.07+)
	// TagReceiptSync (1F1F) is only named so that a test can prove it is never
	// sent: it makes a terminal reverse its last payment when the number is one
	// behind (chapter 4.2), whoever made that payment.
	TagReceiptSync = 0x1F1F
)

// EncodeTLV serialises elements back to back.
func EncodeTLV(in []TLV) ([]byte, error) {
	var out []byte
	for _, e := range in {
		switch {
		case e.Tag > 0xFFFF:
			out = append(out, byte(e.Tag>>16), byte(e.Tag>>8), byte(e.Tag))
		case e.Tag > 0xFF:
			out = append(out, byte(e.Tag>>8), byte(e.Tag))
		default:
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

// ParseTLV parses a TLV sequence. On malformed data it returns what it read up
// to there together with ErrBadTLV.
func ParseTLV(b []byte) ([]TLV, error) {
	var out []TLV
	for len(b) > 0 {
		tag, i := uint32(b[0]), 1
		if b[0]&0x1F == 0x1F {
			for {
				if i >= len(b) || i > 2 {
					return out, ErrBadTLV
				}
				tag = tag<<8 | uint32(b[i])
				i++
				if b[i-1]&0x80 == 0 {
					break
				}
			}
		}
		if len(b) <= i {
			return out, ErrBadTLV
		}
		n := int(b[i])
		i++
		switch {
		case n == 0x81 && len(b) > i:
			n = int(b[i])
			i++
		case n == 0x82 && len(b) > i+1:
			n = int(b[i])<<8 | int(b[i+1])
			i += 2
		case n >= 0x80:
			return out, ErrBadTLV
		}
		if len(b) < i+n {
			return out, ErrBadTLV
		}
		out = append(out, TLV{tag, append([]byte(nil), b[i:i+n]...)})
		b = b[i+n:]
	}
	return out, nil
}

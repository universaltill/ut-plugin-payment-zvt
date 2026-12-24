package zvt

// APDU is one ZVT application protocol data unit: control field (CLASS,
// INSTR) and a data block. Over TCP it is sent bare, with no DLE/STX/ETX/CRC
// (PA00P016 section 5.2).
type APDU struct {
	Class, Instr byte
	Data         []byte
}

// DefaultMaxData is the largest data block the Decoder buffers. The spec
// allows 65535; larger Print-Text-Block frames are skipped, not allocated.
const DefaultMaxData = 8 * 1024

// Marshal encodes the frame: length 0..254 in one byte, otherwise FF plus a
// 2-byte little-endian extended length.
func (a APDU) Marshal() ([]byte, error) {
	n := len(a.Data)
	if n > 0xFFFF {
		return nil, ErrFrameTooLarge
	}
	out := make([]byte, 0, n+5)
	out = append(out, a.Class, a.Instr)
	if n <= 254 {
		out = append(out, byte(n))
	} else {
		out = append(out, 0xFF, byte(n), byte(n>>8))
	}
	return append(out, a.Data...), nil
}

// IsPositive reports a positive acknowledgement: 80 00, or 84 00 which
// PA00P016 5.2 says may also be positive.
func (a APDU) IsPositive() bool {
	return a.Instr == 0x00 && (a.Class == 0x80 || a.Class == 0x84)
}

// IsNegative reports 84 xx with xx != 00.
func (a APDU) IsNegative() bool { return a.Class == 0x84 && a.Instr != 0x00 }

// Decoder reassembles APDUs from an arbitrarily fragmented byte stream.
type Decoder struct {
	max     int
	buf     []byte
	skip    int
	skipHdr [2]byte
	skipped int
}

// NewDecoder returns a decoder whose frames carry at most maxData bytes of
// data (0 selects DefaultMaxData).
func NewDecoder(maxData int) *Decoder {
	if maxData <= 0 {
		maxData = DefaultMaxData
	}
	return &Decoder{max: maxData}
}

// Pending is the number of buffered bytes of an incomplete frame.
func (d *Decoder) Pending() int { return len(d.buf) }

// Skipped counts oversize frames dropped without being buffered.
func (d *Decoder) Skipped() int { return d.skipped }

// Feed consumes p and returns every complete frame; an oversize one comes
// without its data. It never fails and
// never buffers more than maxData plus a header.
func (d *Decoder) Feed(p []byte) []APDU {
	d.buf = append(d.buf, p...)
	var out []APDU
	for {
		if d.skip > 0 {
			n := min(d.skip, len(d.buf))
			d.buf = d.buf[n:]
			d.skip -= n
			if d.skip > 0 {
				break
			}
			// The PT waits for an answer to this message too: hand out its header.
			out = append(out, APDU{d.skipHdr[0], d.skipHdr[1], nil})
			continue
		}
		if len(d.buf) < 3 {
			break
		}
		hdr, n := 3, int(d.buf[2])
		if d.buf[2] == 0xFF {
			if len(d.buf) < 5 {
				break
			}
			hdr, n = 5, int(d.buf[3])|int(d.buf[4])<<8
		}
		if n > d.max {
			d.skipped++
			d.skip, d.skipHdr = n, [2]byte{d.buf[0], d.buf[1]}
			d.buf = d.buf[hdr:]
			continue
		}
		if len(d.buf) < hdr+n {
			break
		}
		data := make([]byte, n)
		copy(data, d.buf[hdr:hdr+n])
		out = append(out, APDU{d.buf[0], d.buf[1], data})
		d.buf = d.buf[hdr+n:]
	}
	if len(d.buf) == 0 {
		d.buf = nil
	}
	return out
}

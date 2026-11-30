package zvt

// EncodeBCD packs a non-negative value into n bytes of packed BCD (two
// digits per byte, big-endian digit order). Amounts are minor units; there is
// no float anywhere in this package.
func EncodeBCD(v int64, n int) ([]byte, error) {
	if v < 0 || n <= 0 {
		return nil, ErrAmountRange
	}
	out := make([]byte, n)
	for i := n - 1; i >= 0; i-- {
		lo := byte(v % 10)
		v /= 10
		hi := byte(v % 10)
		v /= 10
		out[i] = hi<<4 | lo
	}
	if v != 0 {
		return nil, ErrAmountRange
	}
	return out, nil
}

// DecodeBCD is the inverse of EncodeBCD. Any nibble above 9 is rejected, and
// more than 18 digits (would not fit int64) is rejected.
func DecodeBCD(b []byte) (int64, error) {
	if len(b) == 0 || len(b) > 9 {
		return 0, ErrBadBCD
	}
	var v int64
	for _, x := range b {
		hi, lo := x>>4, x&0x0F
		if hi > 9 || lo > 9 {
			return 0, ErrBadBCD
		}
		v = v*100 + int64(hi)*10 + int64(lo)
	}
	return v, nil
}

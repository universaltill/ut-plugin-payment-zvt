package zvt

import (
	"bytes"
	"testing"
)

// BCD amounts: 6-byte, minor units (PA00P015 section 2.2 BMP 04).
func TestEncodeBCD(t *testing.T) {
	cases := []struct {
		name string
		v    int64
		n    int
		want []byte
		err  error
	}{
		{"zero", 0, 6, []byte{0, 0, 0, 0, 0, 0}, nil},
		{"one", 1, 6, []byte{0, 0, 0, 0, 0, 0x01}, nil},
		{"1999", 1999, 6, []byte{0, 0, 0, 0, 0x19, 0x99}, nil},
		{"max 12 digits", 999999999999, 6, []byte{0x99, 0x99, 0x99, 0x99, 0x99, 0x99}, nil},
		{"overflow 13 digits", 1000000000000, 6, nil, ErrAmountRange},
		{"negative", -1, 6, nil, ErrAmountRange},
		{"receipt 4 digits in 2 bytes", 9999, 2, []byte{0x99, 0x99}, nil},
		{"receipt overflow", 10000, 2, nil, ErrAmountRange},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := EncodeBCD(c.v, c.n)
			if err != c.err {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if !bytes.Equal(got, c.want) {
				t.Fatalf("got % X, want % X", got, c.want)
			}
		})
	}
}

func TestDecodeBCD(t *testing.T) {
	cases := []struct {
		in   []byte
		want int64
		err  error
	}{
		{[]byte{0, 0, 0, 0, 0, 0}, 0, nil},
		{[]byte{0, 0, 0, 0, 0x19, 0x99}, 1999, nil},
		{[]byte{0x99, 0x99, 0x99, 0x99, 0x99, 0x99}, 999999999999, nil},
		{[]byte{0x1A}, 0, ErrBadBCD},
		{[]byte{0x0F}, 0, ErrBadBCD},
		{nil, 0, ErrBadBCD},
		{make([]byte, 10), 0, ErrBadBCD}, // 20 digits cannot fit int64 safely
	}
	for _, c := range cases {
		got, err := DecodeBCD(c.in)
		if err != c.err || got != c.want {
			t.Errorf("DecodeBCD(% X) = %d, %v; want %d, %v", c.in, got, err, c.want, c.err)
		}
	}
}

func TestBCDRoundTrip(t *testing.T) {
	for _, v := range []int64{0, 1, 99, 100, 1999, 81750, 999999999999} {
		b, err := EncodeBCD(v, 6)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeBCD(b)
		if err != nil || got != v {
			t.Errorf("round trip %d -> % X -> %d, %v", v, b, got, err)
		}
	}
}

package zvt

import (
	"bytes"
	"math/rand"
	"testing"
)

// Golden vectors are hand-built from the framing rules in PA00P016 section
// 5.2 (CLASS, INSTR, 1-byte length 0..254 or FF + 2-byte little-endian
// extended length, data). They are not copied from the spec.
func TestAPDUMarshalGolden(t *testing.T) {
	long254 := bytes.Repeat([]byte{0xAB}, 254)
	long255 := bytes.Repeat([]byte{0xCD}, 255)
	cases := []struct {
		name string
		a    APDU
		want []byte
	}{
		{"ack", APDU{0x80, 0x00, nil}, []byte{0x80, 0x00, 0x00}},
		{"one byte data", APDU{0x06, 0x0F, []byte{0x01}}, []byte{0x06, 0x0F, 0x01, 0x01}},
		{"254 stays short", APDU{0x04, 0x0F, long254}, append([]byte{0x04, 0x0F, 0xFE}, long254...)},
		{"255 uses FF extended LE", APDU{0x04, 0x0F, long255}, append([]byte{0x04, 0x0F, 0xFF, 0xFF, 0x00}, long255...)},
		{"256 extended LE", APDU{0x04, 0x0F, make([]byte, 256)}, append([]byte{0x04, 0x0F, 0xFF, 0x00, 0x01}, make([]byte, 256)...)},
	}
	for _, c := range cases {
		got, err := c.a.Marshal()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !bytes.Equal(got, c.want) {
			t.Errorf("%s: got % X, want % X", c.name, got[:min(len(got), 8)], c.want[:min(len(c.want), 8)])
		}
	}
	if _, err := (APDU{0x04, 0x0F, make([]byte, 65536)}).Marshal(); err != ErrFrameTooLarge {
		t.Errorf("65536 bytes: err = %v, want ErrFrameTooLarge", err)
	}
}

func TestDecoderSplitAndCoalesced(t *testing.T) {
	a1, _ := APDU{0x80, 0x00, nil}.Marshal()
	a2, _ := APDU{0x04, 0xFF, []byte{0x0A, 0x01}}.Marshal()
	all := append(append([]byte{}, a1...), a2...)

	t.Run("coalesced in one read", func(t *testing.T) {
		d := NewDecoder(0)
		got := d.Feed(all)
		if len(got) != 2 || got[0].Class != 0x80 || got[1].Instr != 0xFF || !bytes.Equal(got[1].Data, []byte{0x0A, 0x01}) {
			t.Fatalf("got %+v", got)
		}
		if d.Pending() != 0 {
			t.Errorf("pending = %d", d.Pending())
		}
	})
	t.Run("split at every byte", func(t *testing.T) {
		d := NewDecoder(0)
		var got []APDU
		for _, b := range all {
			got = append(got, d.Feed([]byte{b})...)
		}
		if len(got) != 2 {
			t.Fatalf("got %d frames", len(got))
		}
	})
	t.Run("split inside FF extended length", func(t *testing.T) {
		big, _ := APDU{0x04, 0x0F, bytes.Repeat([]byte{1}, 300)}.Marshal()
		d := NewDecoder(0)
		g1 := d.Feed(big[:4])
		g2 := d.Feed(big[4:])
		if len(g1) != 0 || len(g2) != 1 || len(g2[0].Data) != 300 {
			t.Fatalf("g1=%d g2=%d", len(g1), len(g2))
		}
	})
	t.Run("truncated frame stays pending", func(t *testing.T) {
		d := NewDecoder(0)
		got := d.Feed(a2[:3])
		if len(got) != 0 || d.Pending() != 3 {
			t.Fatalf("frames=%d pending=%d", len(got), d.Pending())
		}
	})
}

func TestDecoderOversizeIsSkippedNotAllocated(t *testing.T) {
	big, _ := APDU{0x06, 0xD3, bytes.Repeat([]byte{7}, 20000)}.Marshal()
	small, _ := APDU{0x06, 0x0F, nil}.Marshal()
	d := NewDecoder(8192)
	var got []APDU
	// Feed in 1000-byte slices: the oversize body must never be buffered.
	stream := append(append([]byte{}, big...), small...)
	for i := 0; i < len(stream); i += 1000 {
		got = append(got, d.Feed(stream[i:min(i+1000, len(stream))])...)
		if d.Pending() > 8192+8 {
			t.Fatalf("buffered %d bytes of an oversize frame", d.Pending())
		}
	}
	// the oversize one comes without data, so that it can still be acknowledged
	if len(got) != 2 || got[0].Instr != 0xD3 || got[0].Data != nil || got[1].Instr != 0x0F {
		t.Fatalf("got %+v, want the empty text block and the completion", got)
	}
	if d.Skipped() != 1 {
		t.Errorf("skipped = %d, want 1", d.Skipped())
	}
}

func TestDecoderGarbageNeverPanicsAndStaysBounded(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	d := NewDecoder(1024)
	for i := 0; i < 2000; i++ {
		buf := make([]byte, r.Intn(300))
		r.Read(buf)
		d.Feed(buf)
		if d.Pending() > 1024+8 {
			t.Fatalf("pending grew to %d", d.Pending())
		}
	}
}

func TestIsPositive(t *testing.T) {
	cases := []struct {
		a    APDU
		want bool
	}{
		{APDU{0x80, 0x00, nil}, true},
		{APDU{0x84, 0x00, nil}, true}, // PA00P016 5.2: 84 00 may also be positive
		{APDU{0x84, 0x9C, nil}, false},
		{APDU{0x06, 0x0F, nil}, false},
	}
	for _, c := range cases {
		if c.a.IsPositive() != c.want {
			t.Errorf("%+v positive = %v", c.a, !c.want)
		}
	}
}

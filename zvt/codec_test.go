package zvt

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func h(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

func ptr[T any](v T) *T { return &v }

func dump(v any) string { return fmt.Sprintf("%+v", v) }

// TLV: tag 1 or 2 bytes (1F xx), BER length (PA00P015 notes: 1F1F, 1F36, 1F3B, 1F70).
func TestTLVRoundTrip(t *testing.T) {
	in := []TLV{{0x1F1F, nil}, {0x1F36, h("000000000100")}, {0x14, []byte{0x01}}}
	enc, err := EncodeTLV(in)
	if err != nil {
		t.Fatal(err)
	}
	want := h("1F1F00 1F3606000000000100 140101")
	if !bytes.Equal(enc, want) {
		t.Fatalf("got % X want % X", enc, want)
	}
	got, err := ParseTLV(enc)
	if err != nil || len(got) != 3 || got[0].Tag != 0x1F1F || len(got[0].Value) != 0 || got[1].Tag != 0x1F36 || got[2].Tag != 0x14 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestTLVLongLengthAndErrors(t *testing.T) {
	v := bytes.Repeat([]byte{9}, 200)
	enc, _ := EncodeTLV([]TLV{{0x1F2B, v}})
	if !bytes.HasPrefix(enc, h("1F2B81C8")) {
		t.Fatalf("long form header % X", enc[:5])
	}
	got, err := ParseTLV(enc)
	if err != nil || len(got[0].Value) != 200 {
		t.Fatalf("%v", err)
	}
	for _, bad := range []string{"1F", "1F1F", "1F1F05AA", "1F1F83000000", "1F1F81", "1F80", "1F808080"} {
		if _, err := ParseTLV(h(bad)); err == nil {
			t.Errorf("ParseTLV(%s) accepted malformed input", bad)
		}
	}
}

func TestRegistrationGolden(t *testing.T) {
	// pw 123456, config = wants intermediate status (0x08), currency EUR 0978
	// (PA00P015 section 2.1).
	a, err := BuildRegistration(RegistrationOpts{Password: "123456", Config: RegIntermediateStatus, Currency: 978})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := a.Marshal(); !bytes.Equal(got, h("0600 06 123456 08 0978")) {
		t.Errorf("got % X", got)
	}
	a, _ = BuildRegistration(RegistrationOpts{Password: "000000", Config: 0})
	if got, _ := a.Marshal(); !bytes.Equal(got, h("0600 04 000000 00")) {
		t.Errorf("got % X", got)
	}
	if _, err := BuildRegistration(RegistrationOpts{Password: "12345"}); err == nil {
		t.Error("5-digit password accepted")
	}
	if _, err := BuildRegistration(RegistrationOpts{Password: "12a456"}); err == nil {
		t.Error("non-digit password accepted")
	}
}

func TestAuthorisationGolden(t *testing.T) {
	cases := []struct {
		name string
		o    AuthOpts
		want string
	}{
		{"plain EUR 19.99", AuthOpts{Amount: 1999, Currency: 978}, "0601 0A 04000000001999 490978"},
		{"no currency", AuthOpts{Amount: 1}, "0601 07 04000000000001"},
		{"partial approval flag", AuthOpts{Amount: 500, PartialApproval: true}, "0601 0D 04000000000500 06041F700101"},
		{"tip: BMP 04 is payment+tip, tag 1F36 carries tip", AuthOpts{Amount: 1000, TipAmount: ptr(int64(100)), Currency: 978}, "0601 15 04000000001100 490978 06091F3606000000000100"},
	}
	for _, c := range cases {
		a, err := BuildAuthorisation(c.o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, _ := a.Marshal()
		if !bytes.Equal(got, h(c.want)) {
			t.Errorf("%s:\n got % X\nwant % X", c.name, got, h(c.want))
		}
	}
	for _, bad := range []int64{-1, 1000000000000} {
		if _, err := BuildAuthorisation(AuthOpts{Amount: bad}); err != ErrAmountRange {
			t.Errorf("amount %d: err = %v, want ErrAmountRange", bad, err)
		}
	}
}

func TestOtherCommandsGolden(t *testing.T) {
	rev, err := BuildReversal(ReversalOpts{Password: "123456", Receipt: 123})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := rev.Marshal(); !bytes.Equal(got, h("0630 06 123456 870123")) {
		t.Errorf("reversal % X", got)
	}
	rev, _ = BuildReversal(ReversalOpts{Password: "123456", Receipt: 9999, Amount: ptr(int64(1999))})
	if got, _ := rev.Marshal(); !bytes.Equal(got, h("0630 0D 123456 879999 04000000001999")) {
		t.Errorf("reversal+amount % X", got)
	}
	if _, err := BuildReversal(ReversalOpts{Password: "123456", Receipt: 10000}); err == nil {
		t.Error("receipt 10000 accepted: BMP 87 is 2-byte BCD")
	}
	ref, _ := BuildRefund(RefundOpts{Password: "123456", Amount: 500, Currency: 978})
	if got, _ := ref.Marshal(); !bytes.Equal(got, h("0631 0D 123456 04000000000500 490978")) {
		t.Errorf("refund % X", got)
	}
	eod, _ := BuildEndOfDay("123456")
	if got, _ := eod.Marshal(); !bytes.Equal(got, h("0650 03 123456")) {
		t.Errorf("eod % X", got)
	}
	tot, _ := BuildTurnoverTotals("123456")
	if got, _ := tot.Marshal(); !bytes.Equal(got, h("0610 03 123456")) {
		t.Errorf("totals % X", got)
	}
	if got, _ := BuildAbort().Marshal(); !bytes.Equal(got, h("06B000")) {
		t.Errorf("abort % X", got)
	}
	if got, _ := BuildStatusEnquiry().Marshal(); !bytes.Equal(got, h("050100")) {
		t.Errorf("status % X", got)
	}
	if got, _ := Ack().Marshal(); !bytes.Equal(got, h("800000")) {
		t.Errorf("ack % X", got)
	}
}

// A full 04 0F built by hand (PA00P015 section 3.1.1 BMP list). The PAN is a
// published scheme test number; the decoder must keep last4 only.
const testPAN = "4111111111111111"

func statusInfoFixture() []byte {
	return h("27 00 04 000000001999 0B 000042 0C 123456 0D 1130 0E 2812 29 12345678 49 0978 87 0123 8A 05 " +
		"22 F0F8 4111111111111111 06091F3606000000000100")
}

func TestDecodeStatusInfo(t *testing.T) {
	si, err := DecodeStatusInfo(statusInfoFixture())
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"result", si.ResultCode, byte(0)},
		{"has result", si.HasResult, true},
		{"amount", si.Amount, int64(1999)},
		{"trace", si.Trace, int64(42)},
		{"receipt", si.Receipt, int64(123)},
		{"terminal id", si.TerminalID, "12345678"},
		{"time", si.Time, "123456"},
		{"date MMDD", si.Date, "1130"},
		{"currency", si.Currency, int64(978)},
		{"card type", si.CardType, byte(5)},
		{"last4", si.PANLast4, "1111"},
		{"tip", si.Tip, int64(100)},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if si.Unparsed {
		t.Errorf("unparsed tag %02X", si.UnparsedTag)
	}
}

func TestDecodeStatusInfoNeverKeepsPAN(t *testing.T) {
	si, _ := DecodeStatusInfo(statusInfoFixture())
	if strings.Contains(dump(si), testPAN) {
		t.Fatalf("PAN present in decoded struct: %s", dump(si))
	}
}

// Real terminals send BMPs this table does not know (here FE). Parsing
// stops there, but the bytes after it (which may hold the PAN) must not be kept.
func TestUnknownBMPBeforePANDoesNotRetainPAN(t *testing.T) {
	si, err := DecodeStatusInfo(h("27 00 FE F0F3 414243 22 F0F8 4111111111111111"))
	if err != nil {
		t.Fatal(err)
	}
	if !si.Unparsed || si.UnparsedTag != 0xFE || si.PANLast4 != "" {
		t.Errorf("%+v", si)
	}
	if strings.Contains(dump(si), "4111") || strings.Contains(dump(si), "65 17") {
		t.Fatalf("PAN reachable: %s", dump(si))
	}
}

// Data the money does not depend on never destroys the decision.
func TestDecodeStatusInfoSurvivesBadSideData(t *testing.T) {
	for name, bad := range map[string]string{"tlv": "06 03 1F3609", "time": "0C 9A9999", "split": "60 F0F0F2 0101"} {
		si, err := DecodeStatusInfo(h("27 00 04 000000001999 0B 000042 87 0123 29 12345678 " + bad))
		if err != nil || !si.HasResult || si.Amount != 1999 || si.Receipt != 123 {
			t.Errorf("%s: %+v %v", name, si, err)
		}
	}
}

// Fields of chapter 13 that real terminals send in front of the ones we read.
func TestDecodeStatusInfoReadsPastEveryListedField(t *testing.T) {
	si, err := DecodeStatusInfo(h("27 00 17 0001 2A 313233343536373839303132333435 3B 4141414141414141 3C F0F0F2 4142 " +
		"8B F0F5 5649534100 A0 00 BA 0000000001 88 000001 AA 261224 04 000000001999 0B 000000 87 0123 29 12345678 06 0A 1F2B 04 01234567 14 01 01"))
	if err == nil && si.Unparsed {
		t.Fatalf("stopped at %02X", si.UnparsedTag)
	}
	if err != nil || si.Amount != 1999 || si.Trace != 1234567 {
		t.Fatalf("%+v %v", si, err)
	}
}

func TestDecodeTerminalStatus(t *testing.T) {
	for in, want := range map[string]int{"": -1, "00": 0, "F0": 0xF0, "F0F0F3 414243 9C": 0x9C, "F0F0F3 414243": -1, "F0F0F2 4142 00 06 00": 0} {
		c, ok := decodeTerminalStatus(h(in))
		if ok != (want >= 0) || (ok && int(c) != want) {
			t.Errorf("%q: %02X %v", in, c, ok)
		}
	}
}

func TestReceiptLines(t *testing.T) {
	var p printer
	for _, l := range []string{"40 48 8E 4E 44 4C 45 52", "00 4B 61 72 74 65 20 34 31 31 31 20 31 31 31 31 20 31 31 31 31 20 31 31 31 31", "FF 02", "81 45 6E 64 65",
		"00 4B 75 6E 64 65"} {
		p.feedLine(h(l))
	}
	r := p.all()
	if len(r) != 2 || r[0].Text() != "HÄNDLER\nKarte **** **** **** 1111\n\n\nEnde" || r[1].Text() != "Kunde" {
		t.Fatalf("%q", r)
	}
	// 06 D3: container 06 with 1F07 type, 25 { 07 line, 07 line, 09 end }
	var q printer
	q.feedBlock(h("06 0F 1F07 01 02 25 09 07 02 4F 4B 07 00 09 01 81"))
	if r := q.all(); len(r) != 1 || r[0].Type != 2 || len(r[0].Lines) != 2 || r[0].Lines[0] != "OK" {
		t.Fatalf("%+v", r)
	}
}

func TestMaskPANLeavesOtherNumbersAlone(t *testing.T) {
	for in, want := range map[string]string{
		"4111111111111111": "************1111", "T-ID 12345678 VU 4556677889": "T-ID 12345678 VU 4556677889",
		"24.12.2026 12:34": "24.12.2026 12:34", "1234567890123456": "1234567890123456",
	} {
		if got := maskPAN(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

func TestDecodeStatusInfoTruncatedAndUnknownBMP(t *testing.T) {
	if _, err := DecodeStatusInfo(h("27 00 04 0000")); err == nil {
		t.Error("truncated amount accepted")
	}
	si, err := DecodeStatusInfo(h("27 00 FE AABB"))
	if err != nil || !si.Unparsed || si.UnparsedTag != 0xFE || !si.HasResult {
		t.Errorf("unknown BMP: %+v %v", si, err)
	}
}

func TestDecodeIntermediate(t *testing.T) {
	st, err := DecodeIntermediate(h("0A"))
	if err != nil || st.Code != 0x0A || st.Slug != "insert_card" || st.T4Minutes != 0 {
		t.Errorf("%+v %v", st, err)
	}
	st, _ = DecodeIntermediate(h("04 03"))
	if st.Slug != "waiting_host" || st.T4Minutes != 3 {
		t.Errorf("%+v", st)
	}
	for in, want := range map[string]IntermediateStatus{
		"4A":                   {Code: 0x4A, Slug: "insert_card"},
		"55":                   {Code: 0x55, Slug: "wrong_pin"},
		"17 06 04 24 02 0700":  {Code: 0x17, Slug: "please_wait"}, // no minutes in front of the container
		"17 06":                {Code: 0x17, Slug: "please_wait", T4Minutes: 6},
		"17 15 06 04 24020700": {Code: 0x17, Slug: "please_wait", T4Minutes: 15}, // BCD
	} {
		if st, err := DecodeIntermediate(h(in)); err != nil || st != want {
			t.Errorf("%s: %+v %v", in, st, err)
		}
	}
	st, _ = DecodeIntermediate(h("7E"))
	if st.Slug != "follow_terminal" {
		t.Errorf("unknown code slug = %q", st.Slug)
	}
	if _, err := DecodeIntermediate(nil); err == nil {
		t.Error("empty accepted")
	}
}

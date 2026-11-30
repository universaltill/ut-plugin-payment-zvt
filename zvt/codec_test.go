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
	for _, bad := range []string{"1F", "1F1F", "1F1F05AA", "1F1F83000000", "1F1F8100"} {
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
		{"empty 1F1F on fresh install", AuthOpts{Amount: 1999, Currency: 978, ReceiptSync: ptr("")}, "0601 0F 04000000001999 490978 06031F1F00"},
		{"1F1F mirrors last receipt", AuthOpts{Amount: 1999, Currency: 978, ReceiptSync: ptr("0123")}, "0601 13 04000000001999 490978 06071F1F04 30313233"},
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

// Real terminals send BMPs this table does not know (for example 8B). Parsing
// stops there, but the bytes after it (which may hold the PAN) must not be kept.
func TestUnknownBMPBeforePANDoesNotRetainPAN(t *testing.T) {
	si, err := DecodeStatusInfo(h("27 00 8B F0F3 414243 22 F0F8 4111111111111111"))
	if err != nil {
		t.Fatal(err)
	}
	if !si.Unparsed || si.UnparsedTag != 0x8B || si.PANLast4 != "" {
		t.Errorf("%+v", si)
	}
	if strings.Contains(dump(si), "4111") || strings.Contains(dump(si), "65 17") {
		t.Fatalf("PAN reachable: %s", dump(si))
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
	st, _ = DecodeIntermediate(h("7E"))
	if st.Slug != "follow_terminal" {
		t.Errorf("unknown code slug = %q", st.Slug)
	}
	if _, err := DecodeIntermediate(nil); err == nil {
		t.Error("empty accepted")
	}
}

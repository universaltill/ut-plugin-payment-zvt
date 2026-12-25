package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

const testPAN = "4111111111111111"

func noCardNumber(t *testing.T, s string) {
	t.Helper()
	for _, bad := range []string{testPAN, "41 11 11 11", "4111", "11 11 11 11"} {
		if strings.Contains(s, bad) {
			t.Fatalf("printed %q:\n%s", bad, s)
		}
	}
}

// A 04 0F loses fields 22, 23, 24, 2D, 2E, A7 and AF before it is printed; the
// rest stays readable for the real-terminal tests.
func TestAResultLosesItsCardFields(t *testing.T) {
	var d []byte
	d = append(d, 0x27, 0x00)                                                       // result
	d = append(d, 0x04, 0x00, 0x00, 0x00, 0x00, 0x10, 0x00)                         // amount
	d = append(d, 0x22, 0xF0, 0xF8, 0x41, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11, 0x11) // card number
	d = append(d, 0x23, 0xF0, 0xF3, 0x41, 0x11, 0x11)                               // card or track data
	d = append(d, 0x24, 0xF0, 0xF0, 0xF2, 0x41, 0x11)                               // card or track data
	d = append(d, 0x2D, 0xF0, 0xF2, 0x41, 0x11)                                     // card or track data
	d = append(d, 0x2E, 0xF0, 0xF0, 0xF1, 0x41)                                     // card or track data
	d = append(d, 0xA7, 0xF0, 0xF2, 0x41, 0x11)                                     // chip data, EF_ID (LL-Var, 13.14 chapter 13)
	d = append(d, 0xAF, 0xF0, 0xF0, 0xF2, 0x41, 0x11)                               // EF_Info (LLL-Var)
	d = append(d, 0x0B, 0x00, 0x00, 0x42)                                           // trace
	d = append(d, 0x06, 0x04, 0x1F, 0x1F, 0x01, 0x07)                               // TLV 1F1F
	s := redacted(zvt.APDU{Class: 0x04, Instr: 0x0F, Data: d})
	noCardNumber(t, s)
	for _, want := range []string{"04 0F", "27 00", "04 00 00 00 00 10 00", "22 [dropped", "23 [dropped", "24 [dropped", "2D [dropped",
		"2E [dropped", "A7 [dropped", "AF [dropped", "0B 00 00 42", "1F1F 07"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in %s", want, s)
		}
	}
}

// Receipt lines are printed with every digit masked.
func TestReceiptLinesAreMasked(t *testing.T) {
	line := redacted(zvt.APDU{Class: 0x06, Instr: 0xD1, Data: append([]byte{0x00}, "Karte "+testPAN...)})
	noCardNumber(t, line)
	if !strings.Contains(line, "Karte XXXXXXXXXXXXXXXX") {
		t.Errorf("line: %s", line)
	}
	text := append([]byte{0x07, 0x15}, "Karte "+testPAN[:15]...)
	block := append([]byte{0x25, byte(len(text))}, text...)
	s := redacted(zvt.APDU{Class: 0x06, Instr: 0xD3, Data: append([]byte{0x06, byte(len(block))}, block...)})
	noCardNumber(t, s)
	if !strings.Contains(s, "Karte XXXXXXXXXXXXXXX") {
		t.Errorf("block: %s", s)
	}
}

// What cannot be walked is not printed: a field of unknown length, a TLV value
// that holds a long run of digits.
func TestWhatCannotBeReadIsHidden(t *testing.T) {
	s := redacted(zvt.APDU{Class: 0x04, Instr: 0x0F, Data: []byte{0x27, 0x00, 0xFE, 0x41, 0x11, 0x11, 0x11}})
	noCardNumber(t, s)
	if !strings.Contains(s, "27 00") || !strings.Contains(s, "hidden") {
		t.Errorf("unknown field: %s", s)
	}
	s = redacted(zvt.APDU{Class: 0x04, Instr: 0x0F, Data: []byte{0x06, 0x0A, 0x1F, 0x50, 0x07, '4', '1', '1', '1', '1', '1', '1', '1'}})
	noCardNumber(t, s)
	s = redacted(zvt.APDU{Class: 0x04, Instr: 0xFF, Data: []byte{0x0A, 0x41, 0x11, 0x11, 0x11}})
	noCardNumber(t, s)
	s = redacted(zvt.APDU{Class: 0x06, Instr: 0x99, Data: []byte{0x41, 0x11, 0x11, 0x11}})
	noCardNumber(t, s)
}

// The simulator sends its test card number in 04 0F and on the slips: none of
// it reaches the output.
func TestTheScriptPrintsNoCardNumber(t *testing.T) {
	_, addr := serveSim(t, sim.Config{Outcome: sim.Approved, Password: "123456"})
	var out bytes.Buffer
	if err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Amount2: 200, Mode: "second", After: 100 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	noCardNumber(t, out.String())
	if !strings.Contains(out.String(), "22 [dropped") {
		t.Fatalf("output:\n%s", out.String())
	}
}

// Round 5, item 5: every field left is walked for digit runs, 3C (additional
// text) included, so a card number in a field this tool does not know is not
// printed either.
func TestDigitRunsAreMaskedInEveryField(t *testing.T) {
	var d []byte
	d = append(d, 0x27, 0x00)
	d = append(d, 0x3C, 0xF0, 0xF1, 0xF6) // LLL-Var 16 bytes of text
	d = append(d, []byte("PAN "+testPAN[:12])...)
	d = append(d, 0x8B, 0xF1, 0xF2) // LL-Var 12 bytes: a field this tool prints as bytes
	d = append(d, []byte(testPAN[:12])...)
	d = append(d, 0x0B, 0x00, 0x00, 0x42)
	s := redacted(zvt.APDU{Class: 0x04, Instr: 0x0F, Data: d})
	noCardNumber(t, s)
	if strings.Contains(s, "411111111111") || strings.Contains(s, "31 31 31 31") || !strings.Contains(s, "0B 00 00 42") ||
		!strings.Contains(s, `3C "PAN XXXXXXXXXXXX"`) || !strings.Contains(s, "8B [masked 12 bytes]") {
		t.Fatalf("%s", s)
	}
}

// What the tool sends is printed without the terminal password.
func TestWhatIsSentHidesThePassword(t *testing.T) {
	for _, build := range []func() (zvt.APDU, error){
		func() (zvt.APDU, error) {
			return zvt.BuildRegistration(zvt.RegistrationOpts{Password: "987654", Config: 0x8E, Currency: 978})
		},
		func() (zvt.APDU, error) { return zvt.BuildEndOfDay("987654") },
		func() (zvt.APDU, error) { return zvt.BuildRepeatReceipt("987654") },
		func() (zvt.APDU, error) { return zvt.BuildRefund(zvt.RefundOpts{Password: "987654", Amount: 500}) },
	} {
		a, err := build()
		if err != nil {
			t.Fatal(err)
		}
		if s := sentRedacted(a); strings.Contains(s, "98 76 54") || strings.Contains(s, "987654") || !strings.Contains(s, "password hidden") {
			t.Errorf("%02X %02X: %s", a.Class, a.Instr, s)
		}
	}
	a, _ := zvt.BuildAuthorisation(zvt.AuthOpts{Amount: 1000, Currency: 978})
	if s := sentRedacted(a); !strings.Contains(s, "04 00 00 00 00 10 00") {
		t.Errorf("payment: %s", s)
	}
}

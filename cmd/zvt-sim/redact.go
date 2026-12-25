package main

// redacted prints a terminal message without card data, for the scripted ECR
// that runs against real terminals. Fields that carry the card number, track
// data or chip data (22, 23, 24, 2D, 2E, A7, AF; PA00P015 13.14 chapter 13)
// are dropped, receipt lines and additional text (3C) are printed with every
// digit masked, any other field holding a run of 8 or more digits is masked
// unless it is a known plain number (amount, trace, date, terminal id...), and
// what cannot be walked is not printed at all. What the tool sends is printed
// without the terminal password.

import (
	"fmt"
	"strings"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// cardFields are dropped before printing.
var cardFields = map[byte]bool{0x22: true, 0x23: true, 0x24: true, 0x2D: true, 0x2E: true, 0xA7: true, 0xAF: true}

// plainFields are fixed-length numbers that are no card data and that the
// real-terminal tests read (13.14 chapter 13): amount, trace, time, date,
// terminal id, original trace, currency, receipt number, turnover number,
// card type. Every other field is masked when it holds a run of digits.
var plainFields = map[byte]bool{0x04: true, 0x0B: true, 0x0C: true, 0x0D: true, 0x29: true, 0x37: true,
	0x49: true, 0x87: true, 0x88: true, 0x8A: true, 0x19: true, 0x27: true}

// extraVar are card fields the codec does not walk: chip data EF_ID (A7,
// LL-Var) and EF_Info (AF, LLL-Var), 13.14 chapter 13 list of BMPs.
var extraVar = map[byte]int{0xA7: 2, 0xAF: 3}

func redacted(a zvt.APDU) string {
	head := fmt.Sprintf("%02X %02X len %d", a.Class, a.Instr, len(a.Data))
	d := a.Data
	switch {
	case len(d) == 0:
		return head
	case a.Class == 0x06 && a.Instr == 0xD1: // print line: attribute, text
		return head + fmt.Sprintf(": attr %02X %q", d[0], maskDigits(string(d[1:])))
	case a.Class == 0x06 && a.Instr == 0xD3: // text block: BMP 06 with text lines
		return head + ": " + walkBMPs(d, true)
	case a.Class == 0x04 && a.Instr == 0x0F, a.Class == 0x06 && a.Instr == 0x0F:
		return head + ": " + walkBMPs(d, false)
	case a.Class == 0x04 && a.Instr == 0xFF, a.Class == 0x06 && a.Instr == 0x1E: // status or result byte, then BMPs
		if len(d) == 1 {
			return head + fmt.Sprintf(": %02X", d[0])
		}
		return head + fmt.Sprintf(": %02X ", d[0]) + walkBMPs(d[1:], false)
	case (a.Class == 0x80 || a.Class == 0x84) && !digitRun(d):
		return head + fmt.Sprintf(": % X", d)
	}
	return head + fmt.Sprintf(" [%d bytes hidden]", len(d))
}

// withPassword are the commands this repo builds that start with the 3-byte
// terminal password (BuildRegistration, BuildRefund, BuildReversal,
// BuildEndOfDay, BuildTurnoverTotals, BuildRepeatReceipt).
var withPassword = map[[2]byte]bool{{0x06, 0x00}: true, {0x06, 0x31}: true, {0x06, 0x30}: true,
	{0x06, 0x50}: true, {0x06, 0x10}: true, {0x06, 0x20}: true}

// sentRedacted prints what the tool sends without the terminal password; the
// fields after it are walked like a terminal's.
func sentRedacted(a zvt.APDU) string {
	head := fmt.Sprintf("%02X %02X len %d", a.Class, a.Instr, len(a.Data))
	d := a.Data
	switch {
	case len(d) == 0:
		return head
	case withPassword[[2]byte{a.Class, a.Instr}]:
		if len(d) < 3 {
			return head + fmt.Sprintf(" [%d bytes hidden]", len(d))
		}
		rest := d[3:]
		if a.Class == 0x06 && a.Instr == 0x00 && len(rest) > 0 { // config byte, then BMPs or the currency
			return head + fmt.Sprintf(": [password hidden] config %02X [%d bytes hidden]", rest[0], len(rest)-1)
		}
		if len(rest) == 0 {
			return head + ": [password hidden]"
		}
		return head + ": [password hidden] " + walkBMPs(rest, false)
	case a.Class == 0x06 && a.Instr == 0x01:
		return head + ": " + walkBMPs(d, false)
	case a.Class == 0x80 && !digitRun(d):
		return head + fmt.Sprintf(": % X", d)
	}
	return head + fmt.Sprintf(" [%d bytes hidden]", len(d))
}

func walkBMPs(b []byte, text bool) string {
	var out []string
	for len(b) > 0 {
		fields, rest, err := zvt.ParseBMPs(b)
		for _, f := range fields {
			switch {
			case cardFields[f.Tag]:
				out = append(out, fmt.Sprintf("%02X [dropped %d bytes]", f.Tag, len(f.Value)))
			case f.Tag == zvt.BMPTLV:
				out = append(out, "06 {"+walkTLV(f.Value, text)+"}")
			case f.Tag == 0x3C: // additional text (LLL-Var)
				out = append(out, fmt.Sprintf("3C %q", maskDigits(string(f.Value))))
			case !plainFields[f.Tag] && digitRun(f.Value):
				out = append(out, fmt.Sprintf("%02X [masked %d bytes]", f.Tag, len(f.Value)))
			default:
				out = append(out, fmt.Sprintf("%02X % X", f.Tag, f.Value))
			}
		}
		if err != nil {
			return strings.Join(append(out, fmt.Sprintf("[rest hidden: %v]", err)), " ")
		}
		if len(rest) == 0 {
			break
		}
		n, skip := varLen(rest)
		if !skip {
			out = append(out, fmt.Sprintf("[%d bytes hidden from unknown field %02X]", len(rest), rest[0]))
			break
		}
		out = append(out, fmt.Sprintf("%02X [dropped %d bytes]", rest[0], n))
		b = rest[1+extraVar[rest[0]]+n:]
	}
	return strings.Join(out, " ")
}

// varLen reads the length of an A7 or AF field; skip is false when the field
// is another unknown one or its length cannot be read.
func varLen(b []byte) (n int, skip bool) {
	digits, ok := extraVar[b[0]]
	if !ok || len(b) < 1+digits {
		return 0, false
	}
	for _, c := range b[1 : 1+digits] {
		if c&0xF0 != 0xF0 || c&0x0F > 9 {
			return 0, false
		}
		n = n*10 + int(c&0x0F)
	}
	return n, len(b) >= 1+digits+n
}

func walkTLV(v []byte, text bool) string {
	tl, err := zvt.ParseTLV(v)
	if err != nil {
		return fmt.Sprintf("[%d bytes hidden: %v]", len(v), err)
	}
	var out []string
	for _, t := range tl {
		first := byte(t.Tag)
		for x := t.Tag; x > 0xFF; x >>= 8 {
			first = byte(x >> 8)
		}
		switch {
		case first&0x20 != 0: // constructed: holds more TLV
			out = append(out, fmt.Sprintf("%X {%s}", t.Tag, walkTLV(t.Value, text)))
		case text || t.Tag == zvt.TagTextLine:
			out = append(out, fmt.Sprintf("%X %q", t.Tag, maskDigits(string(t.Value))))
		case digitRun(t.Value):
			out = append(out, fmt.Sprintf("%X [masked %d bytes]", t.Tag, len(t.Value)))
		default:
			out = append(out, fmt.Sprintf("%X % X", t.Tag, t.Value))
		}
	}
	return strings.Join(out, " ")
}

// digitRun: eight or more digits in a row, as text or as BCD, which could be
// part of a card number.
func digitRun(v []byte) bool {
	ascii, bcd := 0, 0
	for _, c := range v {
		if c >= '0' && c <= '9' {
			ascii++
		} else {
			ascii = 0
		}
		if c>>4 <= 9 && c&0x0F <= 9 {
			bcd += 2
		} else {
			bcd = 0
		}
		if ascii >= 8 || bcd >= 8 {
			return true
		}
	}
	return false
}

func maskDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'X'
		}
		return r
	}, s)
}

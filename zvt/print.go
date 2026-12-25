package zvt

import "strings"

// Receipt lines the PT sends when the ECR registered as the printer: Print Line
// (06 D1, 3.5) and Print Text-Block (06 D3, 3.6).

// cp437 maps 0x80..0xFF of CP437, the default character set (tag 14 value FF).
// UNVERIFIED: section 14's 7-bit ZVT set with umlauts is not handled.
var cp437 = []rune("ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜ¢£¥₧ƒáíóúñÑªº¿⌐¬½¼¡«»░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀αßΓπΣσµτΦΘΩδ∞φε∩≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0")

func decodeText(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c >= 0x80:
			sb.WriteRune(cp437[c-0x80])
		case c >= 0x20 && c != 0x7F:
			sb.WriteByte(c)
		}
	}
	return strings.TrimRight(maskPAN(sb.String()), " ")
}

// maskPAN hides card numbers: a run of 13 to 19 digits (single spaces allowed
// inside) that passes the Luhn check keeps its last four. Terminal, merchant
// and trace numbers are shorter or fail the check.
func maskPAN(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); {
		if b[i] < '0' || b[i] > '9' {
			i++
			continue
		}
		var pos []int
		j := i
		for ; j < len(b); j++ {
			if b[j] >= '0' && b[j] <= '9' {
				pos = append(pos, j)
			} else if b[j] != ' ' || j+1 >= len(b) || b[j+1] < '0' || b[j+1] > '9' {
				break
			}
		}
		if n := len(pos); n >= 13 && n <= 19 && luhn(b, pos) {
			for _, p := range pos[:n-4] {
				b[p] = '*'
			}
		}
		i = j + 1
	}
	return string(b)
}

func luhn(b []byte, pos []int) bool {
	sum := 0
	for k := range pos {
		d := int(b[pos[len(pos)-1-k]] - '0')
		if k%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// Receipt is one printed copy.
type Receipt struct {
	Type  byte // 1 merchant, 2 customer, 3 admin (tag 1F07); 0 = not told
	Lines []string
}

func (r Receipt) Text() string { return strings.TrimRight(strings.Join(r.Lines, "\n"), "\n") }

const maxPrintLines = 400 // a payment prints two short slips; more is not kept

type printer struct {
	done  []Receipt
	cur   Receipt
	lines int
}

func (p *printer) add(line string) {
	if p.lines++; p.lines <= maxPrintLines {
		p.cur.Lines = append(p.cur.Lines, line)
	}
}

func (p *printer) end() {
	if len(p.cur.Lines) > 0 {
		p.done = append(p.done, p.cur)
	}
	p.cur = Receipt{}
}

func endsReceipt(attr byte) bool { return attr&0x80 != 0 && attr != 0x80 && attr != 0xFF }

func (p *printer) feedLine(d []byte) {
	if len(d) == 0 {
		return
	}
	if d[0] == 0xFF {
		n := 1
		if len(d) > 1 {
			n = min(int(d[1]), 10)
		}
		for ; n > 0; n-- {
			p.add("")
		}
		return
	}
	p.add(decodeText(d[1:]))
	if endsReceipt(d[0]) {
		p.end()
	}
}

func (p *printer) feedBlock(d []byte) {
	fields, _, err := ParseBMPs(d)
	if err != nil {
		return
	}
	for _, f := range fields {
		if f.Tag != BMPTLV {
			continue
		}
		tl, _ := ParseTLV(f.Value)
		for _, t := range tl {
			if t.Tag == TagReceiptType && len(t.Value) > 0 {
				p.cur.Type = t.Value[len(t.Value)-1]
			}
		}
		for _, t := range tl {
			if t.Tag != TagPrintTexts {
				continue
			}
			in, _ := ParseTLV(t.Value)
			for _, x := range in {
				switch {
				case x.Tag == TagTextLine:
					p.add(decodeText(x.Value))
				case x.Tag == TagAttribute && len(x.Value) == 1 && endsReceipt(x.Value[0]):
					p.end()
				}
			}
		}
	}
}

func (p *printer) all() []Receipt {
	p.end()
	return p.done
}

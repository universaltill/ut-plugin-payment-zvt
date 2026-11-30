package sim

import (
	"net"
	"time"
)

// --- own wire helpers (deliberately not shared with package zvt) ---

func frame(class, instr byte, data []byte) []byte {
	out := []byte{class, instr}
	if len(data) < 255 {
		out = append(out, byte(len(data)))
	} else {
		out = append(out, 0xFF, byte(len(data)&0xFF), byte(len(data)>>8))
	}
	return append(out, data...)
}

func bcd(v int64, n int) []byte {
	out := make([]byte, n)
	for i := n - 1; i >= 0; i-- {
		d := v % 100
		v /= 100
		out[i] = byte(d/10)<<4 | byte(d%10)
	}
	return out
}

func unbcd(b []byte) int64 {
	var v int64
	for _, x := range b {
		v = v*100 + int64(x>>4)*10 + int64(x&0xF)
	}
	return v
}

func berLen(n int) []byte {
	switch {
	case n < 128:
		return []byte{byte(n)}
	case n < 256:
		return []byte{0x81, byte(n)}
	}
	return []byte{0x82, byte(n >> 8), byte(n)}
}

func tlv(tag []byte, val []byte) []byte {
	return append(append(append([]byte{}, tag...), berLen(len(val))...), val...)
}

type frameIn struct {
	class, instr byte
	data         []byte
}

// readFrames parses an incoming byte stream independently of package zvt.
func readFrames(c net.Conn, out chan<- frameIn, log func(string, []byte)) {
	defer close(out)
	var buf []byte
	tmp := make([]byte, 4096)
	for {
		n, err := c.Read(tmp)
		buf = append(buf, tmp[:n]...)
		for len(buf) >= 3 {
			l, h := int(buf[2]), 3
			if buf[2] == 0xFF {
				if len(buf) < 5 {
					break
				}
				l, h = int(buf[3])|int(buf[4])<<8, 5
			}
			if len(buf) < h+l {
				break
			}
			if log != nil {
				log("ECR->PT", buf[:h+l])
			}
			out <- frameIn{buf[0], buf[1], append([]byte(nil), buf[h:h+l]...)}
			buf = buf[h+l:]
		}
		if err != nil {
			return
		}
	}
}

type bmpSet struct {
	amount   int64
	hasAmt   bool
	tlvs     map[uint16][]byte
	receipt  int64
	hasRcpt  bool
	password []byte
}

// parseReq reads the request BMPs this terminal understands. pwFirst: the
// command starts with a 3-byte password.
func parseReq(d []byte, pwFirst bool) (b bmpSet, ok bool) {
	b.tlvs = map[uint16][]byte{}
	if pwFirst {
		if len(d) < 3 {
			return b, false
		}
		b.password, d = d[:3], d[3:]
	}
	for len(d) > 0 {
		tag := d[0]
		d = d[1:]
		var n int
		switch tag {
		case 0x04:
			n = 6
		case 0x49, 0x87:
			n = 2
		case 0x19, 0x01, 0x02, 0x03:
			n = 1
		case 0x06:
			if len(d) < 1 {
				return b, false
			}
			n = int(d[0])
			d = d[1:]
			if n == 0x81 && len(d) >= 1 {
				n, d = int(d[0]), d[1:]
			} else if n == 0x82 && len(d) >= 2 {
				n, d = int(d[0])<<8|int(d[1]), d[2:]
			}
			if len(d) < n {
				return b, false
			}
			b.readTLV(d[:n])
			d = d[n:]
			continue
		default:
			return b, false
		}
		if len(d) < n {
			return b, false
		}
		switch tag {
		case 0x04:
			b.amount, b.hasAmt = unbcd(d[:n]), true
		case 0x87:
			b.receipt, b.hasRcpt = unbcd(d[:n]), true
		}
		d = d[n:]
	}
	return b, true
}

func (b *bmpSet) readTLV(d []byte) {
	for len(d) >= 2 {
		tag := uint16(d[0])
		i := 1
		if d[0]&0x1F == 0x1F {
			tag = tag<<8 | uint16(d[1])
			i = 2
		}
		if len(d) <= i {
			return
		}
		n := int(d[i])
		i++
		if n == 0x81 && len(d) > i {
			n, i = int(d[i]), i+1
		}
		if len(d) < i+n {
			return
		}
		b.tlvs[tag] = d[i : i+n]
		d = d[i+n:]
	}
}

func (s *session) pwOK(pw []byte) bool {
	want := s.t.cfg.Password
	if len(want) != 6 || len(pw) != 3 {
		return false
	}
	for i := 0; i < 6; i++ {
		var nib byte
		if i%2 == 0 {
			nib = pw[i/2] >> 4
		} else {
			nib = pw[i/2] & 0xF
		}
		if nib != want[i]-'0' {
			return false
		}
	}
	return true
}

// --- session ---

type session struct {
	t        *Terminal
	c        net.Conn
	in       chan frameIn
	intermed bool
	partial  bool
}

// ServeConn runs one ECR session until the connection ends.
func (t *Terminal) ServeConn(c net.Conn) {
	defer c.Close()
	s := &session{t: t, c: c, in: make(chan frameIn, 16)}
	go readFrames(c, s.in, t.cfg.Log)
	for f := range s.in {
		if !s.handle(f) {
			return
		}
	}
}

func (s *session) send(class, instr byte, data []byte) bool {
	b := frame(class, instr, data)
	if s.t.cfg.Log != nil {
		s.t.cfg.Log("PT->ECR", b)
	}
	_, err := s.c.Write(b)
	return err == nil
}

func (s *session) ack() bool { return s.send(0x80, 0x00, nil) }

func (s *session) handle(f frameIn) bool {
	switch {
	case f.class == 0x80: // ECR ack of a PT message
		return true
	case f.class == 0x06 && f.instr == 0x00:
		r, ok := parseRegistration(f.data)
		if !ok || !s.pwOK(r) {
			return s.send(0x84, 0x6C, nil) // UNVERIFIED code
		}
		s.intermed = f.data[3]&0x08 != 0
		return s.ack() && s.send(0x06, 0x0F, nil)
	case f.class == 0x05 && f.instr == 0x01:
		return s.ack() && s.send(0x06, 0x0F, nil)
	case f.class == 0x06 && f.instr == 0xB0:
		return s.ack() && s.send(0x06, 0x0F, nil)
	case f.class == 0x06 && f.instr == 0x01:
		return s.authorise(f.data)
	case f.class == 0x06 && f.instr == 0x30:
		return s.reverse(f.data)
	case f.class == 0x06 && f.instr == 0x31:
		return s.refund(f.data)
	case f.class == 0x06 && (f.instr == 0x50 || f.instr == 0x10):
		return s.endOfDay(f.data, f.instr == 0x50)
	}
	return s.send(0x84, 0x83, nil) // UNVERIFIED: unknown command
}

func parseRegistration(d []byte) ([]byte, bool) {
	if len(d) < 4 {
		return nil, false
	}
	return d[:3], true
}

func (s *session) status(code byte) {
	if s.intermed {
		s.send(0x04, 0xFF, []byte{code})
	}
}

func (s *session) authorise(d []byte) bool {
	req, ok := parseReq(d, false)
	if !ok || !req.hasAmt {
		return s.send(0x84, 0x9C, nil) // UNVERIFIED code
	}
	t := s.t
	t.mu.Lock()
	t.authReqs++
	out := t.cfg.Outcome
	if out == Auto {
		out = outcomeForAmount(req.amount)
	}
	// ECR/PT sync (PA00P015 section 4): a sale whose result the ECR never saw
	// is confirmed when the ECR mirrors its receipt in 1F1F, else reversed.
	if t.lost != 0 {
		if sync, has := req.tlvs[0x1F1F]; !has || string(sync) != digits(t.lost) {
			for i := range t.sales {
				if t.sales[i].Receipt == t.lost && !t.sales[i].Closed {
					t.sales[i].Reversed = true
				}
			}
		}
		t.lost = 0
	}
	_, askedPartial := req.tlvs[0x1F70]
	cfg := t.cfg
	t.mu.Unlock()

	if out == Offline {
		return false
	}
	if !s.ack() {
		return false
	}
	switch out {
	case Timeout:
		return true // silence; the session lives until the ECR closes
	case Abort:
		s.status(0x0A)
		s.send(0x06, 0x1E, []byte{cfg.AbortCode})
		return true
	case Declined:
		s.status(0x04)
		s.sleep(cfg.Delay)
		return s.send(0x04, 0x0F, []byte{0x27, cfg.DeclineCode}) && s.send(0x06, 0x0F, nil)
	case LostStatus:
		t.mu.Lock()
		sale := t.bookLocked(req.amount, cfg.Brand)
		t.lost = sale.Receipt
		t.mu.Unlock()
		return false // close without 04 0F
	case Slow:
		for i := 0; i < cfg.SlowSteps; i++ {
			s.status(0x0E)
			if aborted := s.waitOrAbort(cfg.SlowDelay, cfg); aborted {
				return s.send(0x06, 0x1E, []byte{cfg.AbortCode})
			}
		}
	default:
		s.status(0x0A)
		s.status(0x04)
	}
	s.sleep(cfg.Delay)
	amt, tip := req.amount, int64(0)
	if out == Partial && askedPartial {
		amt = req.amount / 2
	}
	if out == Tip {
		tip = cfg.TipAmount
	}
	t.mu.Lock()
	sale := t.bookLocked(amt+tip, cfg.Brand)
	t.mu.Unlock()
	return s.send(0x04, 0x0F, s.statusInfo(sale, cfg, tip, out == Tip)) && s.send(0x06, 0x0F, nil)
}

func digits(v int64) string {
	b := []byte("0000")
	for i := 3; i >= 0; i-- {
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b)
}

// waitOrAbort waits d, consuming incoming frames; it reports true if a 06 B0
// arrived and the terminal honours it.
func (s *session) waitOrAbort(d time.Duration, cfg Config) bool {
	tm := time.NewTimer(d)
	defer tm.Stop()
	for {
		select {
		case <-tm.C:
			return false
		case f, ok := <-s.in:
			if !ok {
				return false
			}
			if f.class == 0x06 && f.instr == 0xB0 && cfg.HonourAbort {
				s.ack()
				return true
			}
		}
	}
}

func (s *session) sleep(d time.Duration) {
	if d > 0 {
		time.Sleep(d)
	}
}

func (s *session) statusInfo(sale Sale, cfg Config, tip int64, tipped bool) []byte {
	now := cfg.Now()
	pan := cfg.PAN
	panBCD := make([]byte, (len(pan)+1)/2)
	for i := range panBCD {
		hi := pan[2*i] - '0'
		lo := byte(0xF)
		if 2*i+1 < len(pan) {
			lo = pan[2*i+1] - '0'
		}
		panBCD[i] = hi<<4 | lo
	}
	d := []byte{0x27, 0x00}
	d = append(d, 0x04)
	d = append(d, bcd(sale.Amount, 6)...)
	d = append(d, 0x0B)
	d = append(d, bcd(sale.Trace, 3)...)
	d = append(d, 0x0C)
	d = append(d, bcd(int64(now.Hour())*10000+int64(now.Minute())*100+int64(now.Second()), 3)...)
	d = append(d, 0x0D)
	d = append(d, bcd(int64(now.Month())*100+int64(now.Day()), 2)...)
	d = append(d, 0x29)
	d = append(d, bcd(atoi(cfg.TerminalID), 4)...)
	d = append(d, 0x49, 0x09, 0x78)
	d = append(d, 0x87)
	d = append(d, bcd(sale.Receipt, 2)...)
	d = append(d, 0x8A, cfg.CardType)
	d = append(d, 0x22, 0xF0+byte(len(panBCD)/10), 0xF0+byte(len(panBCD)%10))
	d = append(d, panBCD...)
	if tipped {
		inner := tlv([]byte{0x1F, 0x36}, bcd(tip, 6))
		inner = append(inner, tlv([]byte{0x1F, 0x3B}, []byte{0x01})...)
		d = append(d, 0x06)
		d = append(d, berLen(len(inner))...)
		d = append(d, inner...)
	}
	return d
}

func atoi(s string) int64 {
	var v int64
	for _, c := range s {
		v = v*10 + int64(c-'0')
	}
	return v
}

func (s *session) reverse(d []byte) bool {
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) || !req.hasRcpt {
		return s.send(0x84, 0x6C, nil)
	}
	t := s.t
	t.mu.Lock()
	var hit *Sale
	for i := len(t.sales) - 1; i >= 0; i-- {
		x := &t.sales[i]
		if x.Receipt == req.receipt && !x.Reversed && !x.Closed {
			hit = x
			break
		}
	}
	var sale Sale
	if hit != nil {
		hit.Reversed = true
		sale = *hit
	}
	cfg := t.cfg
	t.mu.Unlock()
	if !s.ack() {
		return false
	}
	if hit == nil {
		// Not in the open batch (unknown, already reversed, or batch closed).
		return s.send(0x06, 0x1E, []byte{0x64}) // UNVERIFIED code
	}
	return s.send(0x04, 0x0F, s.statusInfo(sale, cfg, 0, false)) && s.send(0x06, 0x0F, nil)
}

func (s *session) refund(d []byte) bool {
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) || !req.hasAmt {
		return s.send(0x84, 0x6C, nil)
	}
	t := s.t
	t.mu.Lock()
	t.refunds = append(t.refunds, req.amount)
	t.receipt = t.receipt%9999 + 1
	t.trace++
	sale := Sale{Receipt: t.receipt, Trace: t.trace, Amount: req.amount, Brand: t.cfg.Brand}
	cfg := t.cfg
	t.mu.Unlock()
	return s.ack() && s.send(0x04, 0x0F, s.statusInfo(sale, cfg, 0, false)) && s.send(0x06, 0x0F, nil)
}

// Refunds returns the refund amounts the terminal processed.
func (t *Terminal) Refunds() []int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int64(nil), t.refunds...)
}

func (s *session) endOfDay(d []byte, close bool) bool {
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) {
		return s.send(0x84, 0x6C, nil)
	}
	t := s.t
	t.mu.Lock()
	type row struct {
		n        int64
		sum      int64
		from, to int64
	}
	rows := map[byte]*row{}
	var total int64
	for i := range t.sales {
		x := &t.sales[i]
		if x.Reversed || x.Closed {
			continue
		}
		r := rows[x.Brand]
		if r == nil {
			r = &row{from: x.Receipt, to: x.Receipt}
			rows[x.Brand] = r
		}
		r.n++
		r.sum += x.Amount
		r.from, r.to = min(r.from, x.Receipt), max(r.to, x.Receipt)
		total += x.Amount
		if close {
			x.Closed = true
		}
	}
	t.trace++
	trace := t.trace
	cfg := t.cfg
	t.mu.Unlock()

	var recs []byte
	for b := byte(1); b <= 7; b++ { // fixed brand set, in order
		if r := rows[b]; r != nil {
			recs = append(recs, b)
			recs = append(recs, bcd(r.n, 2)...)
			recs = append(recs, bcd(r.sum, 6)...)
			recs = append(recs, bcd(r.from, 2)...)
			recs = append(recs, bcd(r.to, 2)...)
		}
	}
	now := cfg.Now()
	out := []byte{0x27, 0x00, 0x04}
	out = append(out, bcd(total, 6)...)
	if len(recs) > 0 {
		out = append(out, 0x60, 0xF0+byte(len(recs)/100), 0xF0+byte(len(recs)/10%10), 0xF0+byte(len(recs)%10))
		out = append(out, recs...)
	}
	out = append(out, 0x0B)
	out = append(out, bcd(trace, 3)...)
	out = append(out, 0x0C)
	out = append(out, bcd(int64(now.Hour())*10000+int64(now.Minute())*100+int64(now.Second()), 3)...)
	out = append(out, 0x0D)
	out = append(out, bcd(int64(now.Month())*100+int64(now.Day()), 2)...)
	if !s.ack() {
		return false
	}
	s.status(0x0E)
	return s.send(0x04, 0x0F, out) && s.send(0x06, 0x0F, nil)
}

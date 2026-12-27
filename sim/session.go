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
	service  byte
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
		case 0x19, 0x01, 0x02, 0x03, 0x05:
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
		case 0x03:
			b.service = d[0]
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
	want := s.t.config().Password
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
	regCfg   byte // config byte of the last registration on this link
	abortReq bool // a 06 B0 arrived during the running transaction
	gone     bool // the ECR closed the link
}

// ServeConn runs one ECR session until the connection ends.
func (t *Terminal) ServeConn(c net.Conn) {
	defer c.Close()
	s := &session{t: t, c: c, in: make(chan frameIn, 16)}
	go readFrames(c, s.in, t.config().Log)
	for f := range s.in {
		if !s.handle(f) {
			return
		}
	}
}

func (s *session) send(class, instr byte, data []byte) bool {
	b := frame(class, instr, data)
	if l := s.t.config().Log; l != nil {
		l("PT->ECR", b)
	}
	_, err := s.c.Write(b)
	return err == nil
}

func (s *session) ack() bool { return s.send(0x80, 0x00, nil) }

// say sends one PT message and waits for the ECR's 80 00: the PT is master and
// never sends the next message before the last one is acknowledged.
func (s *session) say(class, instr byte, data []byte) bool {
	return s.send(class, instr, data) && s.awaitAck()
}

func (s *session) awaitAck() bool {
	tm := time.NewTimer(s.t.config().AckWait)
	defer tm.Stop()
	for {
		select {
		case <-tm.C:
			return false
		case f, ok := <-s.in:
			if !ok {
				s.gone = true
				return false
			}
			switch {
			case f.class == 0x80:
				return true
			case f.class == 0x06 && f.instr == 0xB0:
				s.note(f)
				s.abortReq = true
			case f.class == 0x84:
				return false
			}
		}
	}
}

func (s *session) note(f frameIn) {
	s.t.mu.Lock()
	s.t.seen = append(s.t.seen, int(f.class)<<8|int(f.instr))
	s.t.mu.Unlock()
}

func (s *session) handle(f frameIn) bool {
	if f.class == 0x80 || f.class == 0x84 { // answer to a PT message
		return true
	}
	s.note(f)
	cfg := s.t.config()
	switch {
	case f.class == 0x06 && f.instr == 0x00:
		r, ok := parseRegistration(f.data)
		if !ok || !s.pwOK(r) || cfg.RefuseRegistration {
			return s.send(0x84, 0x6C, nil) // UNVERIFIED code
		}
		s.regCfg = f.data[3]
		return s.ack() && s.send(0x06, 0x0F, nil)
	case f.class == 0x05 && f.instr == 0x01:
		// [<SW-version LLLVAR>] <terminal status code>
		return s.ack() && s.send(0x06, 0x0F, append([]byte{0xF0, 0xF0, 0xF4, 'S', 'I', 'M', '1'}, cfg.StatusCode))
	case f.class == 0x06 && f.instr == 0xB0:
		return s.ack() // nothing is running
	case f.class == 0x06 && f.instr == 0x20:
		return s.repeat(f.data, cfg)
	}
	s.t.mu.Lock()
	if cfg.Exclusive && s.t.active > 0 {
		s.t.mu.Unlock()
		return s.send(0x84, 0x9C, nil)
	}
	s.t.active++
	s.t.mu.Unlock()
	defer func() { s.t.mu.Lock(); s.t.active--; s.t.mu.Unlock() }()
	switch {
	case f.class == 0x06 && f.instr == 0x01:
		return s.authorise(f.data)
	case f.class == 0x06 && f.instr == 0x30:
		return s.reverse(f.data)
	case f.class == 0x06 && f.instr == 0x31:
		return s.refund(f.data)
	case f.class == 0x06 && (f.instr == 0x50 || f.instr == 0x10):
		return s.endOfDay(f.data, f.instr == 0x50)
	}
	return s.send(0x84, 0x83, nil) // 83: function not possible
}

func parseRegistration(d []byte) ([]byte, bool) {
	if len(d) < 4 {
		return nil, false
	}
	return d[:3], true
}

func (s *session) status(code byte) {
	if s.regCfg&0x08 != 0 {
		s.say(0x04, 0xFF, []byte{code})
	}
}

// repeat answers 06 20 (2.21): the 04 0F of the last transaction, whoever
// started it, and the last receipt unless the ECR said not to print.
func (s *session) repeat(d []byte, cfg Config) bool {
	if cfg.SilentRepeat {
		return true
	}
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) {
		return s.send(0x84, 0x6C, nil)
	}
	if cfg.RepeatCode != 0 {
		return s.send(0x84, cfg.RepeatCode, nil)
	}
	if cfg.NoRepeat {
		return s.send(0x84, 0x83, nil)
	}
	s.t.mu.Lock()
	l := s.t.last
	s.t.mu.Unlock()
	if !s.ack() {
		return false
	}
	if l == nil {
		return s.send(0x06, 0x1E, []byte{0x83}) // UNVERIFIED code
	}
	if req.service&0x01 != 0 && !s.say(0x04, 0x0F, s.statusInfo(*l, cfg)) {
		return !s.gone
	}
	return s.send(0x06, 0x0F, nil)
}

func (s *session) authorise(d []byte) bool {
	req, ok := parseReq(d, false)
	if !ok || !req.hasAmt {
		return s.send(0x84, 0x9A, nil)
	}
	t := s.t
	t.mu.Lock()
	t.authReqs++
	out := t.cfg.Outcome
	if out == Auto {
		out = outcomeForAmount(req.amount)
	}
	t.syncLocked(req)
	_, askedPartial := req.tlvs[0x1F70]
	cfg := t.cfg
	t.mu.Unlock()
	amt, tip := req.amount, int64(0)
	if out == Partial && askedPartial {
		amt = req.amount / 2
	}
	if out == Tip {
		tip = cfg.TipAmount
	}
	return s.perform(out, cfg, func() last {
		return last{Sale: t.bookLocked(amt+tip, cfg.Brand), tip: tip, tipped: out == Tip}
	}, func(l last) {
		for i := range t.sales {
			if t.sales[i].Trace == l.Trace {
				t.sales[i].Reversed = true
			}
		}
	})
}

// syncLocked counts TLV 1F1F and does what chapter 4.2 allows: a receipt
// number one behind the terminal's reverses the terminal's last payment.
func (t *Terminal) syncLocked(req bmpSet) {
	v, has := req.tlvs[0x1F1F]
	if !has {
		return
	}
	t.syncs++
	if len(v) > 0 && atoi(string(v)) == t.receipt-1 && len(t.sales) > 0 {
		t.sales[len(t.sales)-1].Reversed = true
	}
}

// perform runs the sequence of 2.2 for a payment, refund or reversal: 80 00,
// 04 FF..., 04 0F, print lines, 06 0F or 06 1E. book books it (lock held);
// undo takes it back.
func (s *session) perform(out Outcome, cfg Config, book func() last, undo func(last)) bool {
	t := s.t
	s.abortReq = false
	commit := func() last {
		t.mu.Lock()
		defer t.mu.Unlock()
		l := book()
		t.last = &l
		return l
	}
	unbook := func(l last) {
		t.mu.Lock()
		defer t.mu.Unlock()
		undo(l)
		t.trace++
		r := l
		r.origTrace, r.Trace = l.Trace, t.trace
		t.last = &r // the terminal's last transaction is now the reversal
	}
	refuse := func(code byte) last {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.trace++
		l := last{Sale: Sale{Receipt: t.receipt, Trace: t.trace, Amount: -1}, result: code}
		t.last = &l
		return l
	}
	switch out {
	case Busy:
		return s.send(0x84, 0x9C, nil)
	case PaperOut:
		return s.send(0x84, 0xCC, nil)
	case Offline:
		return false
	case NoAck:
		commit()
		return true
	}
	if !s.ack() {
		return false
	}
	aborted := func() bool {
		s.send(0x06, 0x1E, []byte{0x6C})
		return true
	}
	switch out {
	case Locked:
		return s.send(0x06, 0x1E, []byte{cfg.AbortCode})
	case Timeout:
		if s.waitOrAbort(time.Hour, cfg) {
			return aborted()
		}
		return !s.gone
	case Abort:
		s.status(0x0A)
		return s.send(0x06, 0x1E, []byte{cfg.AbortCode})
	case Declined:
		s.status(0x04)
		if s.waitOrAbort(cfg.Delay, cfg) {
			return aborted()
		}
		refuse(cfg.DeclineCode)
		return s.say(0x04, 0x0F, []byte{0x27, cfg.DeclineCode}) && s.send(0x06, 0x0F, nil)
	case LostStatus:
		if s.waitOrAbort(cfg.Delay, cfg) {
			return aborted()
		}
		l := commit()
		if cfg.AutoReverse {
			unbook(l)
		}
		return false // the link dies before 04 0F
	case WrongPIN:
		refuse(55)
		if !s.say(0x04, 0x0F, []byte{0x27, 55}) {
			return false
		}
		s.status(0x15)
	case Slow:
		for i := 0; i < cfg.SlowSteps; i++ {
			s.status(0x0E)
			if s.waitOrAbort(cfg.SlowDelay, cfg) {
				return aborted()
			}
		}
	default:
		s.status(0x0A)
		s.status(0x04)
	}
	if s.waitOrAbort(cfg.Delay, cfg) {
		return aborted()
	}
	if s.gone {
		return false // the ECR closed the link: the process is aborted (PA00P016 5.2.5)
	}
	l := commit()
	final := s.say(0x04, 0x0F, s.statusInfo(l, cfg))
	if final && out == LostCompletion {
		return false
	}
	if final && out == SilentAfterStatus {
		quiet := cfg
		quiet.HonourAbort = false
		for !s.gone {
			s.waitOrAbort(time.Second, quiet)
		}
		return false
	}
	if final && s.regCfg&0x82 == 0x82 {
		final = s.printReceipts(l, cfg)
	}
	if !final { // 2.2.8: not acknowledged
		if cfg.AutoReverse {
			unbook(l)
		}
		return false
	}
	if out == AbortAfterStatus {
		unbook(l)
		return s.send(0x06, 0x1E, []byte{0x66})
	}
	return s.send(0x06, 0x0F, nil)
}

// printReceipts sends the merchant copy and then the customer copy line by
// line (3.5). An attribute with the top bit set ends a receipt.
func (s *session) printReceipts(l last, cfg Config) bool {
	for _, copyName := range []string{"H\x8eNDLERBELEG", "KUNDENBELEG"} { // CP437: 8E is A-umlaut
		for _, ln := range []struct {
			attr byte
			text string
		}{{0x40, copyName}, {0x00, "Terminal " + cfg.TerminalID}, {0x00, "Karte " + cfg.PAN}, {0x00, "Beleg " + digits(l.Receipt)}} {
			if !s.say(0x06, 0xD1, append([]byte{ln.attr}, ln.text...)) {
				return false
			}
		}
		if !s.say(0x06, 0xD1, []byte{0xFF, 0x02}) || !s.say(0x06, 0xD1, append([]byte{0x81}, "Danke"...)) {
			return false
		}
	}
	return true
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
		if s.abortReq {
			s.abortReq = false
			if cfg.HonourAbort {
				s.ack()
				return true
			}
			s.send(0x84, 0x83, nil)
		}
		select {
		case <-tm.C:
			return false
		case f, ok := <-s.in:
			if !ok {
				s.gone = true
				return false
			}
			if f.class == 0x06 && f.instr == 0xB0 {
				s.note(f)
				s.abortReq = true
			}
		}
	}
}

func (s *session) statusInfo(l last, cfg Config) []byte {
	if l.result != 0 {
		d := []byte{0x27, l.result, 0x0B}
		d = append(d, bcd(l.Trace, 3)...)
		if l.origTrace != 0 { // a refused reversal may name the payment it was for
			d = append(append(d, 0x04), bcd(l.Amount, 6)...)
			d = append(append(d, 0x37), bcd(l.origTrace, 3)...)
			d = append(append(d, 0x29), bcd(atoi(cfg.TerminalID), 4)...)
		}
		return d
	}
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
	d = append(d, bcd(l.Amount, 6)...)
	d = append(d, 0x0B)
	d = append(d, bcd(l.Trace, 3)...)
	d = append(d, 0x0C)
	d = append(d, bcd(int64(now.Hour())*10000+int64(now.Minute())*100+int64(now.Second()), 3)...)
	d = append(d, 0x0D)
	d = append(d, bcd(int64(now.Month())*100+int64(now.Day()), 2)...)
	d = append(d, 0x29)
	d = append(d, bcd(atoi(cfg.TerminalID), 4)...)
	if l.origTrace != 0 {
		d = append(d, 0x37)
		d = append(d, bcd(l.origTrace, 3)...)
	}
	d = append(d, 0x49, 0x09, 0x78)
	d = append(d, 0x87)
	d = append(d, bcd(l.Receipt, 2)...)
	d = append(d, 0x8A, cfg.CardType)
	d = append(d, 0x22, 0xF0+byte(len(panBCD)/10), 0xF0+byte(len(panBCD)%10))
	d = append(d, panBCD...)
	if l.tipped {
		inner := tlv([]byte{0x1F, 0x36}, bcd(l.tip, 6))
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
	hit, code := -1, byte(0xB5) // B5: reversal not possible
	for i := len(t.sales) - 1; i >= 0; i-- {
		x := t.sales[i]
		if x.Receipt == req.receipt && !x.Reversed && !x.Closed && (!req.hasAmt || x.Amount == req.amount) {
			hit = i
			break
		}
		if x.Receipt == req.receipt && x.Reversed && !x.Closed {
			code = 0xB4 // already reversed
			if t.cfg.ReversedCode != 0 {
				code = t.cfg.ReversedCode
			}
			break
		}
	}
	cfg := t.cfg
	t.mu.Unlock()
	if hit < 0 {
		// Not in the open batch (unknown, already reversed, or batch closed).
		return s.ack() && s.send(0x06, 0x1E, []byte{code})
	}
	return s.perform(cfg.RefundOutcome, cfg, func() last {
		t.sales[hit].Reversed = true
		t.trace++
		l := last{Sale: t.sales[hit], origTrace: t.sales[hit].Trace}
		l.Trace = t.trace
		return l
	}, func(last) { t.sales[hit].Reversed = false })
}

func (s *session) refund(d []byte) bool {
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) || !req.hasAmt {
		return s.send(0x84, 0x6C, nil)
	}
	t := s.t
	cfg := t.config()
	return s.perform(cfg.RefundOutcome, cfg, func() last {
		t.refunds = append(t.refunds, req.amount)
		t.receipt = t.receipt%9999 + 1
		t.trace++
		return last{Sale: Sale{Receipt: t.receipt, Trace: t.trace, Amount: req.amount, Brand: cfg.Brand}}
	}, func(last) { t.refunds = t.refunds[:len(t.refunds)-1] })
}

// Refunds returns the refund amounts the terminal processed.
func (t *Terminal) Refunds() []int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int64(nil), t.refunds...)
}

// EndOfDays counts the 06 50 commands the terminal carried out.
func (t *Terminal) EndOfDays() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.eods
}

// endOfDay answers 06 50 and 06 10. BMP 60 is one record (3.1.3): first and
// last receipt number, then for each of the seven card groups a one-byte
// binary count and a six-byte BCD turnover.
func (s *session) endOfDay(d []byte, close bool) bool {
	req, ok := parseReq(d, true)
	if !ok || !s.pwOK(req.password) {
		return s.send(0x84, 0x6C, nil)
	}
	t := s.t
	t.mu.Lock()
	var n [8]int
	var sum [8]int64
	var total, from, to int64
	for i := range t.sales {
		x := &t.sales[i]
		if x.Reversed || x.Closed {
			continue
		}
		n[x.Brand]++
		sum[x.Brand] += x.Amount
		total += x.Amount
		if from == 0 {
			from = x.Receipt
		}
		to = x.Receipt
		x.Closed = x.Closed || close
	}
	if close {
		t.eods++
	}
	t.trace++
	trace := t.trace
	cfg := t.cfg
	t.mu.Unlock()

	now := cfg.Now()
	out := []byte{0x27, 0x00, 0x04}
	out = append(out, bcd(total, 6)...)
	if to != 0 {
		out = append(out, 0x60, 0xF0, 0xF5, 0xF3) // 2+2+7*(1+6) = 53
		out = append(append(out, bcd(from, 2)...), bcd(to, 2)...)
		for b := 1; b <= 7; b++ {
			out = append(append(out, byte(n[b])), bcd(sum[b], 6)...)
		}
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
	if s.waitOrAbort(cfg.Delay, cfg) {
		return s.send(0x06, 0x1E, []byte{0x6C})
	}
	if cfg.Outcome == LostStatus {
		return false
	}
	return s.say(0x04, 0x0F, out) && s.send(0x06, 0x0F, nil)
}

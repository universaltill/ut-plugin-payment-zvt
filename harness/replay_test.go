//go:build zvtrows

package harness

// Replay terminals for the simulator test of 2026-12-24.
//
// Each "personality" sends the frames and the message order of one independent,
// public ZVT terminal simulator, transcribed from its source (read in full):
//
//	portalum: Portalum/Portalum.Zvt, src/Portalum.Zvt.TerminalSimulator/Program.cs
//	          at ed877cb (MIT). Frames are byte for byte from that file.
//	panda:    kaplanerkan/kotlin-zvt-library, panda-zvt-simulator at 3f5ca86 (MIT).
//	          Frames built as its builders build them.
//	minlux:   minlux/zvt, zvt_simulator at 7904a3d (Apache-2.0). The ORDER of
//	          messages is from its source; the field bytes are encoded here from
//	          its field list, so only the order is independent evidence.
//
// The simulators themselves were not executed: each needs prebuilt third-party
// packages that were not read. This file is the test's own code and is not part
// of the plugin. Faults (close, silence, stall) are added by this file and are
// marked as such in the log.
//
// The wire log never holds a card number field or a password: status
// information and print frames are logged as a description only.

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var logDir = func() string {
	if d := os.Getenv("ZVT_SIM_LOGDIR"); d != "" {
		return d
	}
	return filepath.Join(os.TempDir(), "zvt-sim-rows")
}()

type rframe struct {
	cls, ins byte
	data     []byte
}

type rstep struct {
	b       []byte
	note    string
	kind    string        // ack | interm | status | print | completion | abort | nack
	pre     time.Duration // sleep before sending
	waitAck bool          // minlux: write_packet_with_ack
	hide    bool          // do not log the bytes
}

type rtxn struct {
	typ                      string
	amount                   int64
	trace, receipt, turnover int
	at                       time.Time
}

type replay struct {
	t    *testing.T
	kind string
	ln   net.Listener
	host string
	port int

	mu    sync.Mutex
	seen  map[string]int
	logf  *os.File
	start time.Time
	conns int

	// knobs of the original simulators
	ackTimeout  time.Duration // panda ackTimeoutMs (default 5000)
	forced      int           // panda errorSimulation.forcedErrorCode, -1 = off
	skipPayType bool          // minlux: behave as if BMP 19 = 40 had been sent
	specEnding  bool          // TEST'S OWN, in no simulator: a refused payment ends 04 0F (27 xx), then 06 1E xx (PA00P015 2.2.9)

	// faults added by the test (not part of any simulator)
	fault    map[string]string        // step kind -> close | silence, on 06 01 / 06 30 / 06 31
	stall    map[string]time.Duration // command -> pause before the first answer
	cardWait time.Duration            // pause before the status information of 06 01

	// panda state
	trace, receipt, turnover int
	last                     *rtxn
	batch                    []rtxn
	// minlux state
	registered bool
}

func startReplay(t *testing.T, kind string) *replay {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(logDir, 0o755)
	name := strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())
	f, err := os.Create(filepath.Join(logDir, name+"."+kind+".wire.log"))
	if err != nil {
		t.Fatal(err)
	}
	a := ln.Addr().(*net.TCPAddr)
	r := &replay{t: t, kind: kind, ln: ln, host: a.IP.String(), port: a.Port, seen: map[string]int{}, logf: f, start: time.Now(),
		ackTimeout: 5 * time.Second, forced: -1, fault: map[string]string{}, stall: map[string]time.Duration{},
		trace: 1, receipt: 1, turnover: 1}
	r.log("replay terminal %q listening (loopback only)", kind)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			r.mu.Lock()
			r.conns++
			id := r.conns
			r.mu.Unlock()
			go r.serve(c, id)
		}
	}()
	t.Cleanup(func() { ln.Close(); r.log("end of test"); f.Close() })
	return r
}

func (r *replay) log(format string, a ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintf(r.logf, "%8.3fs  %s\n", time.Since(r.start).Seconds(), fmt.Sprintf(format, a...))
}

func (r *replay) count(cmd string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seen[cmd]
}

func (r *replay) set(f func(*replay)) {
	r.mu.Lock()
	f(r)
	r.mu.Unlock()
}

func hexs(b []byte) string { return strings.ToUpper(fmt.Sprintf("% x", b)) }

// describeIn logs an ECR frame without its password bytes.
func describeIn(f rframe) string {
	cmd := fmt.Sprintf("%02X %02X", f.cls, f.ins)
	d := f.data
	switch cmd {
	case "06 00", "06 30", "06 31", "06 50", "06 20", "06 10":
		if len(d) >= 3 {
			return cmd + " len=" + fmt.Sprint(len(d)) + " [password: 3 bytes not logged] " + hexs(d[3:])
		}
	case "05 01":
		if len(d) >= 3 {
			return cmd + " len=" + fmt.Sprint(len(d)) + " [password: 3 bytes not logged] " + hexs(d[3:])
		}
	}
	return cmd + " len=" + fmt.Sprint(len(d)) + " " + hexs(d)
}

type rconn struct {
	c       net.Conn
	id      int
	in      chan rframe
	pending []rframe
}

func (r *replay) serve(c net.Conn, id int) {
	defer c.Close()
	rc := &rconn{c: c, id: id, in: make(chan rframe, 64)}
	r.log("conn %d: opened by the till", id)
	go func() {
		defer close(rc.in)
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
				fr := rframe{buf[0], buf[1], append([]byte(nil), buf[h:h+l]...)}
				switch fr.cls { // logged when it arrives, not when the terminal gets to it
				case 0x80:
					r.log("conn %d: ECR->PT 80 00 00 (acknowledgement)", id)
				case 0x84:
					r.log("conn %d: ECR->PT 84 %02X (negative acknowledgement)", id, fr.ins)
				default:
					r.log("conn %d: ECR->PT %s", id, describeIn(fr))
				}
				rc.in <- fr
				buf = buf[h+l:]
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		var f rframe
		if len(rc.pending) > 0 {
			f, rc.pending = rc.pending[0], rc.pending[1:]
		} else {
			var ok bool
			f, ok = <-rc.in
			if !ok {
				r.log("conn %d: closed by the till", id)
				return
			}
		}
		if !r.dispatch(rc, f) {
			return
		}
	}
}

func (r *replay) write(rc *rconn, s rstep) bool {
	if s.hide {
		r.log("conn %d: PT->ECR %02X %02X len=%d  (%s; bytes not logged)", rc.id, s.b[0], s.b[1], len(s.b)-3, s.note)
	} else {
		r.log("conn %d: PT->ECR %s  (%s)", rc.id, hexs(s.b), s.note)
	}
	_, err := rc.c.Write(s.b)
	if err != nil {
		r.log("conn %d: write failed: the till has closed the link", rc.id)
	}
	return err == nil
}

// dispatch answers one ECR frame. false ends the connection.
func (r *replay) dispatch(rc *rconn, f rframe) bool {
	if f.cls == 0x80 || f.cls == 0x84 {
		return true
	}
	cmd := fmt.Sprintf("%02X %02X", f.cls, f.ins)
	r.log("conn %d: the terminal takes up %s", rc.id, cmd)
	r.mu.Lock()
	r.seen[cmd]++
	stall := r.stall[cmd]
	fault := map[string]string{}
	if cmd == "06 01" || cmd == "06 30" || cmd == "06 31" {
		for k, v := range r.fault {
			fault[k] = v
		}
	}
	cardWait := r.cardWait
	r.mu.Unlock()
	if stall > 0 {
		r.log("conn %d: TEST FAULT: the terminal waits %v before it answers %s", rc.id, stall, cmd)
		time.Sleep(stall)
	}
	var steps []rstep
	switch r.kind {
	case "portalum":
		steps = r.portalum(f)
	case "panda":
		steps = r.panda(f)
	case "minlux":
		steps = r.minlux(f)
	}
	if steps == nil {
		r.log("conn %d: no answer (this simulator does not know %s)", rc.id, cmd)
		return true
	}
	for i, s := range steps {
		if a := fault[s.kind]; a != "" {
			if a == "close" {
				r.log("conn %d: TEST FAULT: socket closed by the terminal before its %s message", rc.id, s.kind)
				return false
			}
			r.log("conn %d: TEST FAULT: the terminal sends nothing more (before its %s message), socket stays open", rc.id, s.kind)
			for f := range rc.in { // stay silent until the till closes
				r.mu.Lock()
				if f.cls != 0x80 && f.cls != 0x84 {
					r.seen[fmt.Sprintf("%02X %02X", f.cls, f.ins)]++
				}
				r.mu.Unlock()
			}
			r.log("conn %d: closed by the till", rc.id)
			return false
		}
		if s.kind == "status" && cmd == "06 01" && cardWait > 0 {
			r.log("conn %d: TEST: the customer takes %v", rc.id, cardWait)
			time.Sleep(cardWait)
		}
		if s.pre > 0 {
			time.Sleep(s.pre)
		}
		if !r.write(rc, s) {
			return false
		}
		switch r.kind {
		case "panda":
			// ClientSession.handleApdu: wait for an acknowledgement after every
			// response except the last, then betweenResponsesMs.
			if i < len(steps)-1 {
				if !r.pandaWaitAck(rc) {
					r.log("conn %d: ECR did not send ACK, continuing anyway (the simulator's own words)", rc.id)
				}
			}
			time.Sleep(100 * time.Millisecond)
		case "minlux":
			if s.waitAck {
				g, ok := <-rc.in
				switch {
				case !ok:
					r.log("conn %d: closed by the till while the terminal waited for an acknowledgement", rc.id)
					return false
				case g.cls == 0x80:
				default:
					// write_packet_with_ack returns an error; the handler ends, the
					// frame is consumed, nothing more is sent for this command.
					r.log("conn %d: %02X %02X came instead of an acknowledgement: the handler stops, nothing more is sent", rc.id, g.cls, g.ins)
					r.mu.Lock()
					if g.cls != 0x84 {
						r.seen[fmt.Sprintf("%02X %02X", g.cls, g.ins)]++
					}
					r.mu.Unlock()
					return true
				}
			}
			if s.kind == "interm" {
				time.Sleep(500 * time.Millisecond)
			}
		}
	}
	return true
}

func (r *replay) pandaWaitAck(rc *rconn) bool {
	r.mu.Lock()
	d := r.ackTimeout
	r.mu.Unlock()
	select {
	case f, ok := <-rc.in:
		if !ok {
			return false
		}
		if f.cls == 0x80 && f.ins == 0x00 {
			return true
		}
		r.log("conn %d: %02X %02X came while waiting for an acknowledgement: kept for later", rc.id, f.cls, f.ins)
		rc.pending = append(rc.pending, f)
		return false
	case <-time.After(d):
		return false
	}
}

// ---------- shared encoders (the test's own) ----------

func rpkt(cls, ins byte, data []byte) []byte {
	out := []byte{cls, ins}
	if len(data) <= 0xFE {
		out = append(out, byte(len(data)))
	} else {
		out = append(out, 0xFF, byte(len(data)), byte(len(data)>>8))
	}
	return append(out, data...)
}

func rbcd(v int64, n int) []byte {
	out := make([]byte, n)
	for i := n - 1; i >= 0; i-- {
		d := v % 100
		v /= 100
		out[i] = byte(d/10)<<4 | byte(d%10)
	}
	return out
}

func runbcd(b []byte) int64 {
	var v int64
	for _, x := range b {
		v = v*100 + int64(x>>4)*10 + int64(x&0xF)
	}
	return v
}

var rack = rstep{b: []byte{0x80, 0x00, 0x00}, note: "positive acknowledgement", kind: "ack"}

func rdone() rstep { return rstep{b: []byte{0x06, 0x0F, 0x00}, note: "completion", kind: "completion"} }

func rinterm(code byte) rstep {
	return rstep{b: []byte{0x04, 0xFF, 0x01, code}, note: fmt.Sprintf("intermediate status %02X", code), kind: "interm"}
}

// ---------- portalum ----------

// The 04 0F of Program.cs, unchanged (119 data bytes). It always says 20.40 EUR.
var portalumStatus = []byte{0x04, 0x0F, 0x77, 0x27, 0x00, 0x04, 0x00, 0x00, 0x00, 0x00, 0x20, 0x40, 0x0B, 0x00, 0x04, 0x70, 0x0C, 0x22, 0x39, 0x53, 0x0D, 0x10, 0x06, 0x0E, 0x25, 0x12, 0x17, 0x00, 0x01, 0x19, 0x70, 0x22, 0xF0, 0xF8, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0x47, 0x71, 0x29, 0x28, 0x00, 0x48, 0x69, 0x2A, 0x31, 0x30, 0x30, 0x34, 0x36, 0x31, 0x37, 0x36, 0x33, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x3B, 0x36, 0x31, 0x31, 0x38, 0x30, 0x34, 0x00, 0x00, 0x3C, 0xF0, 0xF1, 0xF4, 0x47, 0x45, 0x4E, 0x2E, 0x4E, 0x52, 0x2E, 0x3A, 0x36, 0x31, 0x31, 0x38, 0x30, 0x34, 0x49, 0x09, 0x78, 0x87, 0x04, 0x70, 0x88, 0x00, 0x04, 0x70, 0x8A, 0x2E, 0x8B, 0xF1, 0xF7, 0x44, 0x65, 0x62, 0x69, 0x74, 0x20, 0x4D, 0x61, 0x73, 0x74, 0x65, 0x72, 0x63, 0x61, 0x72, 0x64, 0x00}

func (r *replay) portalum(f rframe) []rstep {
	ack := rack
	ack.pre = 500 * time.Millisecond
	switch {
	case f.cls == 0x06 && f.ins == 0x00:
		d := rdone()
		d.pre = time.Second
		return []rstep{ack, d}
	case f.cls == 0x06 && f.ins == 0x01:
		ic := rinterm(0x0A)
		ic.pre = time.Second
		st := rstep{b: portalumStatus, note: "status information as in Program.cs: result 00, amount 2040, trace 470, receipt 470, date 1006, BMP 0E 17 19 22 29 2A 3B 3C 49 87 88 8A 8B", kind: "status", pre: 2 * time.Second, hide: true}
		d := rdone()
		d.pre = time.Second
		return []rstep{ack, ic, st, d}
	case f.cls == 0x06 && f.ins == 0x02:
		return []rstep{ack}
	}
	return nil
}

// ---------- panda ----------

const pandaTID = 29001234

func pandaFind(data []byte, tag byte) int { // ApduParser.findBmpTag: first byte equal to the tag
	for i, b := range data {
		if b == tag {
			return i + 1
		}
	}
	return -1
}

func (r *replay) pandaStatus(amount int64, trace, receipt, turnover int, at time.Time, what string) rstep {
	d := []byte{0x27, 0x00, 0x04}
	d = append(d, rbcd(amount, 6)...)
	d = append(append(d, 0x0B), rbcd(int64(trace), 3)...)
	d = append(append(d, 0x0C), rbcd(int64(at.Hour())*10000+int64(at.Minute())*100+int64(at.Second()), 3)...)
	d = append(append(d, 0x0D), rbcd(int64(at.Month())*100+int64(at.Day()), 2)...)
	d = append(d, 0x0E, 0x28, 0x12)
	d = append(d, 0x17, 0x00, 0x01)
	d = append(append(d, 0x29), rbcd(pandaTID, 4)...)
	d = append(append(d, 0x2A), []byte("SIMULATOR123456")...)
	d = append(d, 0x3B, 0xA0, 0x00, 0x00, 0x00, 0x04, 0x10, 0x10, 0x01)
	d = append(d, 0x49, 0x09, 0x78)
	d = append(append(d, 0x87), rbcd(int64(receipt), 2)...)
	d = append(append(d, 0x88), rbcd(int64(turnover), 3)...)
	d = append(d, 0x8A, 0x06)
	d = append(append(d, 0x8B, 0xF1, 0xF1), append([]byte("Mastercard"), 0x00)...)
	// BcdEncoder.panToBcd of the simulator's default card: first six and last four
	// digits, E in between. The digits are the simulator's own made-up default.
	d = append(d, 0x22, 0xF0, 0xF8)
	d = append(d, pandaMaskedCard()...)
	return rstep{b: rpkt(0x04, 0x0F, d), kind: "status", hide: true,
		note: fmt.Sprintf("status information (%s): result 00, amount %d, trace %d, receipt %d, turnover %d, terminal %d, BMP 0C 0D 0E 17 2A 3B 49 8A 8B 22", what, amount, trace, receipt, turnover, pandaTID)}
}

// pandaMaskedCard: the masked field for the simulator's default card. Built from
// parts so that no digit run stands in this file or in a log.
func pandaMaskedCard() []byte {
	return []byte{0x67, 0x63, 0x89, 0xEE, 0xEE, 0xEE, 0x12, 0x30}
}

func (r *replay) pandaSmall(code byte, extra ...byte) rstep {
	d := append([]byte{0x27, code, 0x29}, rbcd(pandaTID, 4)...)
	d = append(d, extra...)
	return rstep{b: rpkt(0x04, 0x0F, d), kind: "status", note: fmt.Sprintf("status information: result %02X, terminal id", code)}
}

func (r *replay) panda(f rframe) []rstep {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	next := func(p *int) int { v := *p; *p = v + 1; return v }
	errSim := func() []rstep {
		code := byte(r.forced)
		if r.specEnding {
			return []rstep{rack, r.pandaSmall(code), {b: []byte{0x06, 0x1E, 0x01, code}, kind: "abort", note: fmt.Sprintf("abort, code %02X (the test's own ending, as PA00P015 2.2.9 describes it)", code)}}
		}
		return []rstep{rack, r.pandaSmall(code), rdone()}
	}
	switch fmt.Sprintf("%02X %02X", f.cls, f.ins) {
	case "06 00":
		r.registered = true
		return []rstep{rack, r.pandaSmall(0x00, 0x49, 0x09, 0x78), rdone()}
	case "06 01", "06 31":
		if r.forced >= 0 {
			return errSim()
		}
		var amount int64
		if i := pandaFind(f.data, 0x04); i >= 0 && i+6 <= len(f.data) {
			amount = runbcd(f.data[i : i+6])
		}
		typ := "Payment"
		if f.ins == 0x31 {
			typ = "Refund"
		}
		tx := rtxn{typ: typ, amount: amount, trace: next(&r.trace), receipt: next(&r.receipt), turnover: next(&r.turnover), at: now}
		r.last = &tx
		r.batch = append(r.batch, tx)
		return []rstep{rack, rinterm(0x0A), rinterm(0x01), rinterm(0x0E), r.pandaStatus(amount, tx.trace, tx.receipt, tx.turnover, now, typ), rdone()}
	case "06 30":
		if r.forced >= 0 {
			return errSim()
		}
		receipt := 0
		if i := pandaFind(f.data, 0x87); i >= 0 && i+2 <= len(f.data) {
			receipt = int(runbcd(f.data[i : i+2]))
		}
		var amount int64
		if r.last != nil {
			amount = r.last.amount
		}
		tx := rtxn{typ: "Reversal", amount: amount, trace: next(&r.trace), receipt: receipt, turnover: next(&r.turnover), at: now}
		r.last = &tx
		r.batch = append(r.batch, tx)
		return []rstep{rack, r.pandaStatus(amount, tx.trace, tx.receipt, tx.turnover, now, "Reversal"), rdone()}
	case "06 50":
		var total int64
		for _, x := range r.batch {
			total += x.amount
		}
		steps := []rstep{rack, rinterm(0x0E)}
		lines := []string{
			"================================", "       TAGESABSCHLUSS          ", "================================",
			fmt.Sprintf("Terminal: %d", pandaTID), "VU:       SIMULATOR123456", "Datum:    " + now.Format("02.01.2006"),
			"--------------------------------", fmt.Sprintf("Anzahl:   %d", len(r.batch)),
			fmt.Sprintf("Gesamt:   %d,%02d EUR", total/100, total%100),
			"================================", "     BATCH ABGESCHLOSSEN       ", "================================",
		}
		for _, l := range lines {
			steps = append(steps, rstep{b: rpkt(0x06, 0xD1, append([]byte{0x00}, l...)), kind: "print", note: "print line: " + strings.TrimSpace(l)})
		}
		d := []byte{0x27, 0x00}
		if total > 0 {
			d = append(append(d, 0x04), rbcd(total, 6)...)
		}
		d = append(append(d, 0x0C), rbcd(int64(now.Hour())*10000+int64(now.Minute())*100+int64(now.Second()), 3)...)
		d = append(append(d, 0x0D), rbcd(int64(now.Month())*100+int64(now.Day()), 2)...)
		d = append(append(d, 0x29), rbcd(pandaTID, 4)...)
		steps = append(steps, rstep{b: rpkt(0x04, 0x0F, d), kind: "status", note: fmt.Sprintf("status information after end of day: result 00, total %d, no BMP 60", total)})
		r.batch = nil
		return append(steps, rdone())
	case "05 01", "06 70":
		return []rstep{rack, r.pandaSmall(0x00), rdone()}
	case "06 20":
		if r.last == nil {
			return []rstep{rack, r.pandaSmall(0x6D), rdone()}
		}
		l := r.last
		return []rstep{rack, r.pandaStatus(l.amount, l.trace, l.receipt, l.turnover, l.at, "repeat of the last "+l.typ), rdone()}
	case "06 02":
		r.registered = false
		return []rstep{rack}
	case "06 B0":
		return []rstep{rack, {b: []byte{0x06, 0x1E, 0x01, 0x6C}, kind: "abort", note: "abort, code 6C"}}
	}
	return []rstep{{b: []byte{0x84, 0x00, 0x00}, kind: "nack", note: "negative acknowledgement 84 00 (unknown command)"}}
}

// ---------- minlux ----------

const minluxTID = 68423481

func rtlv(tag []byte, val []byte) []byte {
	out := append([]byte{}, tag...)
	switch n := len(val); {
	case n < 0x80:
		out = append(out, byte(n))
	case n <= 0xFF:
		out = append(out, 0x81, byte(n))
	default:
		out = append(out, 0x82, byte(n>>8), byte(n))
	}
	return append(out, val...)
}

func minluxBlock(receiptType byte, lines []string) rstep {
	var ls []byte
	for _, l := range lines {
		ls = append(ls, rtlv([]byte{0x07}, []byte(l))...)
	}
	ls = append(ls, rtlv([]byte{0x09}, []byte{0xF0})...)
	inner := append(rtlv([]byte{0x1F, 0x07}, []byte{receiptType}), rtlv([]byte{0x25}, ls)...)
	d := rtlv([]byte{0x06}, inner)
	return rstep{b: rpkt(0x06, 0xD3, d), kind: "print", waitAck: true, hide: true, note: fmt.Sprintf("print text block, receipt type %d, %d lines", receiptType, len(lines))}
}

func (r *replay) minlux(f rframe) []rstep {
	r.mu.Lock()
	defer r.mu.Unlock()
	nack := []rstep{{b: []byte{0x84, 0x83, 0x00}, kind: "nack", note: "negative acknowledgement 84 83 (function not possible)"}}
	im := func(c byte) rstep { s := rinterm(c); s.waitAck = true; return s }
	ab := func(c byte) rstep {
		return rstep{b: []byte{0x06, 0x1E, 0x01, c}, kind: "abort", waitAck: true, note: fmt.Sprintf("abort, code %02X", c)}
	}
	switch fmt.Sprintf("%02X %02X", f.cls, f.ins) {
	case "06 00":
		r.registered = true
		d := append([]byte{0x29}, rbcd(minluxTID, 4)...)
		d = append(d, 0x49, 0x09, 0x78)
		return []rstep{rack, {b: rpkt(0x06, 0x0F, d), kind: "completion", note: "completion with terminal id and currency"}}
	case "06 01":
		if !r.registered {
			return nack
		}
		var amount int64
		payType := byte(0)
		for d := f.data; len(d) > 0; { // the request fields this plugin sends: 04, 49, 19
			switch {
			case d[0] == 0x04 && len(d) >= 7:
				amount, d = runbcd(d[1:7]), d[7:]
			case d[0] == 0x49 && len(d) >= 3:
				d = d[3:]
			case d[0] == 0x19 && len(d) >= 2:
				payType, d = d[1], d[2:]
			default:
				d = nil
			}
		}
		abort := amount&1 != 0
		notAccepted := payType != 64 && !r.skipPayType
		steps := []rstep{rack}
		switch {
		case abort:
			return append(steps, im(0x0A), im(0x0A), im(0x0D), ab(0x6C))
		case notAccepted:
			return append(steps, im(0x03), ab(0x83))
		}
		for _, c := range []byte{0x0A, 0x0A, 0x4B, 0xD2, 0x0E, 0x0E, 0x0E} {
			steps = append(steps, im(c))
		}
		d := append([]byte{0x04}, rbcd(17, 6)...)
		d = append(append(d, 0x0B), rbcd(2570, 3)...)
		d = append(append(d, 0x0C), rbcd(190332, 3)...)
		d = append(append(d, 0x0D), rbcd(108, 2)...)
		d = append(d, 0x0E, 0x28, 0x12, 0x17, 0x00, 0x01, 0x19, 0x60)
		// BMP 22: the simulator's made-up 19-digit number; all digits but the last
		// four are sent as E here (masked), which a terminal may do. ASSUMPTION of
		// the test, not the simulator's bytes.
		d = append(d, 0x22, 0xF1, 0xF0, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0xEE, 0x78, 0x90)
		d = append(d, 0x27, 0x00)
		d = append(append(d, 0x29), rbcd(minluxTID, 4)...)
		d = append(append(d, 0x3B), append([]byte("912440"), 0, 0)...) // ASSUMPTION: padded with 00
		d = append(append(d, 0x3C, 0xF0, 0xF1, 0xF5), []byte("Zahlung erfolgt")...)
		d = append(append(d, 0x87), rbcd(1071, 2)...)
		d = append(d, 0x49, 0x09, 0x78)
		d = append(append(d, 0x88), rbcd(1071, 3)...)
		d = append(d, 0x8A, 0x05)
		d = append(append(d, 0x8B, 0xF0, 0xF8), []byte("Girocard")...)
		steps = append(steps, rstep{b: rpkt(0x04, 0x0F, d), kind: "status", waitAck: true, hide: true,
			note: "status information: result 00, amount 17 (fixed in the simulator), trace 2570, receipt 1071, terminal 68423481"})
		steps = append(steps, im(0xA0))
		steps = append(steps, minluxBlock(2, []string{"", "* *  Kundenbeleg  * *", "Hallo Welt Laden", "Musterstr. 1", "123456 Aalen", "", "",
			"Datum:        08.01.2026", "Uhrzeit:    19:03:32 Uhr", "Beleg-Nr.           1071", "Trace-Nr.         002570", "", "Kartenzahlung",
			"Contactless", "girocard", "", "Nr.", "############### 0001", "Genehmigungs-Nr.  912440", "Terminal-ID     68423481",
			"Pos-Info       00 075 00", "AS-Zeit 08.01. 19:03 Uhr", "", "Weitere Daten 0000008001", "//1F0302//", "", "Betrag EUR          0,17",
			"", "", "Zahlung erfolgt", "", "Bitte Beleg aufbewahren", "", "", ""}))
		return append(steps, rdone())
	case "06 50":
		if !r.registered {
			return nack
		}
		steps := []rstep{rack}
		for _, c := range []byte{0x0E, 0xD2, 0x0E, 0x0E, 0x17} {
			steps = append(steps, im(c))
		}
		steps = append(steps, minluxBlock(3, []string{"", "Hallo Welt Laden", "Musterstr. 1", "123456 Aalen", "", "", "Datum:        08.01.2026",
			"Uhrzeit:    19:05:00 Uhr", "Trace-Nr.         002573", "", "Kassenschnitt", "", "Terminal-ID     68423481", "Beleg-Nr.    1071 - 1071", "",
			"Währung              EUR", "", "Karte    Anzahl      EUR", "", "girocard    1      0,17 ", "Masterc.    0      0,00 ",
			"Visa        0      0,00 ", "Maestro     0      0,00 ", "VPAY        0      0,00 ", "VISAEL      0      0,00 ", "------------------------",
			"Gesamt      1      0,17 ", "", "", "Cashback", "", "Karte    Anzahl      EUR", "", "Einreichung der", "digitalen Belege", "erfolgreich", "",
			"Anzahl der", "eingereichten Belege", "2/2", "", "Kassenschnitt", "erfolgreich"}))
		steps = append(steps, im(0x17))
		d := append([]byte{0x04}, rbcd(17, 6)...)
		d = append(append(d, 0x0B), rbcd(2573, 3)...)
		d = append(append(d, 0x0C), rbcd(190500, 3)...)
		d = append(append(d, 0x0D), rbcd(108, 2)...)
		d = append(d, 0x27, 0x00)
		d = append(d, 0x60, 0xF0, 0xF5, 0xF3)
		d = append(append(d, rbcd(1071, 2)...), rbcd(1071, 2)...)
		d = append(append(d, 0x01), rbcd(17, 6)...)
		for i := 0; i < 6; i++ {
			d = append(append(d, 0x00), rbcd(0, 6)...)
		}
		steps = append(steps, rstep{b: rpkt(0x04, 0x0F, d), kind: "status", waitAck: true,
			note: "status information after end of day: total 17, BMP 60 with receipts 1071-1071, girocard 1 x 17"})
		return append(steps, rdone())
	}
	return nack
}

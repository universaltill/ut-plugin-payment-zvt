package main

import (
	"bytes"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

func serveSim(t *testing.T, cfg sim.Config) (*sim.Terminal, string) {
	t.Helper()
	term := sim.New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go term.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	return term, ln.Addr().String()
}

// Real-terminal test 1: the 04 0F is never acknowledged, the link stays open,
// and a second connection asks 05 01 and 06 20 at the given times.
func TestScriptWithholdsTheAcknowledgement(t *testing.T) {
	term, addr := serveSim(t, sim.Config{Outcome: sim.Approved, AutoReverse: true, AckWait: 200 * time.Millisecond, Password: "123456"})
	var out bytes.Buffer
	err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Mode: "no-ack",
		Hold: 600 * time.Millisecond, Ask: []time.Duration{400 * time.Millisecond}})
	if err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "<- 04 0F") || !strings.Contains(s, "not acknowledged") || !strings.Contains(s, "ask 05 01") {
		t.Fatalf("output:\n%s", s)
	}
	if strings.Contains(s, "-> 80 00 len 0 (for 04 0F)") {
		t.Fatalf("acknowledged the 04 0F:\n%s", s)
	}
	if sales := term.Sales(); len(sales) != 1 || !sales[0].Reversed {
		t.Fatalf("the simulator did not reverse: %+v\n%s", sales, s)
	}
}

// Real-terminal test 3: the 04 0F is acknowledged, the socket closed before 06 0F.
func TestScriptClosesAfterTheResult(t *testing.T) {
	term, addr := serveSim(t, sim.Config{Outcome: sim.Approved, AutoReverse: true, AckWait: 200 * time.Millisecond, Password: "123456"})
	var out bytes.Buffer
	if err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Mode: "close-after-result"}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "-> 06 01 len 10: 04 00 00 00 00 01 00 49 09 78 (payment)") || !strings.Contains(s, "-> 80 00 len 0 (for 04 0F)") || !strings.Contains(s, "closed") || strings.Contains(s, "<- 06 0F") {
		t.Fatalf("output:\n%s", s)
	}
	time.Sleep(300 * time.Millisecond)
	if sales := term.Sales(); len(sales) != 1 || sales[0].Reversed {
		t.Fatalf("sales: %+v", sales)
	}
}

// Real-terminal test 4a: 06 01 sent, nothing read for the hold time.
func TestScriptSendsAndReadsNothing(t *testing.T) {
	_, addr := serveSim(t, sim.Config{Outcome: sim.Approved, Password: "123456"})
	var out bytes.Buffer
	start := time.Now()
	if err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Mode: "hang", Hold: 300 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 300*time.Millisecond || !strings.Contains(out.String(), "read nothing for") {
		t.Fatalf("output:\n%s", out.String())
	}
}

// Real-terminal tests 4b-d: the socket is closed a set time after 06 01.
func TestScriptClosesInTheMiddle(t *testing.T) {
	_, addr := serveSim(t, sim.Config{Outcome: sim.Approved, Delay: time.Second, Password: "123456"})
	var out bytes.Buffer
	if err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Mode: "close-after", After: 200 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "closed after") || strings.Contains(s, "<- 04 0F") {
		t.Fatalf("output:\n%s", s)
	}
}

// Real-terminal test 7: a second connection sends another 06 01 while the
// first payment runs; both sides are printed.
func TestScriptSendsASecondPayment(t *testing.T) {
	term, addr := serveSim(t, sim.Config{Outcome: sim.Approved, Delay: 600 * time.Millisecond, Password: "123456"})
	var out bytes.Buffer
	if err := runScript(&out, scriptOpts{Addr: addr, Password: "123456", Amount: 100, Amount2: 200, Mode: "second", After: 200 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "second:") || !strings.Contains(s, "first: <- 04 0F") {
		t.Fatalf("output:\n%s", s)
	}
	t.Logf("simulator ran %d payment commands\n%s", term.AuthRequests(), s)
}

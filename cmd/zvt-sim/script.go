package main

// Scripted ECR for the real-terminal tests (docs/real-terminal-test-plan.md):
// cases a till never makes on purpose and a hand on a cable cannot time, such
// as an approval (04 0F) that is never acknowledged. It speaks raw frames and
// prints every one with the time since the payment command. What the terminal
// sends is printed without card data (redact.go); what we send is printed raw.

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt/tcpconn"
)

const scriptModes = "no-ack (never acknowledge 04 0F, keep the socket open for -hold, ask 05 01 and 06 20 on a second connection at -ask), " +
	"close-after-result (acknowledge 04 0F, then close before 06 0F), hang (send 06 01, read nothing for -hold), " +
	"close-after (close -after the 06 01), second (a second connection sends another 06 01 -after the first)"

type scriptOpts struct {
	Addr, Password  string
	Amount, Amount2 int64
	Mode            string
	Hold, After     time.Duration
	Ask             []time.Duration
	T4              time.Duration
}

// syncWriter keeps the lines of two connections whole.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) line(f string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(s.w, f+"\n", a...)
}

type link struct {
	c     net.Conn
	dec   *zvt.Decoder
	out   *syncWriter
	name  string
	start time.Time
}

func dial(o scriptOpts, out *syncWriter, name string, start time.Time) (*link, error) {
	c, err := net.DialTimeout("tcp", o.Addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return &link{c: c, dec: zvt.NewDecoder(0), out: out, name: name, start: start}, nil
}

func (l *link) say(f string, a ...any) {
	l.out.line("%7.3fs %s"+f, append([]any{time.Since(l.start).Seconds(), l.name}, a...)...)
}

func hexOf(a zvt.APDU) string {
	b, _ := a.Marshal()
	s := fmt.Sprintf("% X", b)
	if len(s) > 120 {
		s = s[:120] + " ..."
	}
	return s
}

func (l *link) send(a zvt.APDU, note string) error {
	b, err := a.Marshal()
	if err != nil {
		return err
	}
	l.say("-> %s%s", hexOf(a), note)
	_, err = l.c.Write(b)
	return err
}

func (l *link) ack(a zvt.APDU) error {
	return l.send(zvt.APDU{Class: 0x80, Instr: 0x00}, fmt.Sprintf(" (for %02X %02X)", a.Class, a.Instr))
}

// read returns the frames that arrive within d (none on a timeout).
func (l *link) read(d time.Duration) ([]zvt.APDU, error) {
	buf := make([]byte, 4096)
	_ = l.c.SetReadDeadline(time.Now().Add(d))
	n, err := l.c.Read(buf)
	if n > 0 {
		fr := l.dec.Feed(buf[:n])
		for _, a := range fr {
			l.say("<- %s", redacted(a)) // never raw: a real terminal sends the card number
		}
		return fr, nil
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return nil, nil
	}
	return nil, err
}

func ends(a zvt.APDU) bool { return a.Class == 0x06 && (a.Instr == 0x0F || a.Instr == 0x1E) }

func isReply(a zvt.APDU) bool { return a.Class == 0x80 || a.Class == 0x84 }

// follow acknowledges every terminal frame until the transaction ends, until
// stop returns true for a frame (it is then not acknowledged), or until the
// deadline. It reports the frame that stopped it.
func (l *link) follow(deadline time.Time, stop func(zvt.APDU) bool) (zvt.APDU, error) {
	for time.Now().Before(deadline) {
		fr, err := l.read(time.Until(deadline))
		if err != nil {
			return zvt.APDU{}, err
		}
		for _, a := range fr {
			if isReply(a) {
				continue
			}
			if stop != nil && stop(a) {
				return a, nil
			}
			if err := l.ack(a); err != nil {
				return a, err
			}
			if ends(a) {
				return a, nil
			}
		}
	}
	return zvt.APDU{}, nil
}

func (l *link) pay(amount int64) error {
	a, err := zvt.BuildAuthorisation(zvt.AuthOpts{Amount: amount, Currency: 978})
	if err != nil {
		return err
	}
	return l.send(a, " (payment)")
}

// ask opens a second connection and asks 05 01 and 06 20.
func ask(o scriptOpts, out *syncWriter, at time.Duration, start time.Time) {
	conn, err := tcpconn.Dial(o.Addr, 5*time.Second)
	if err != nil {
		out.line("%7.3fs ask after %v: no connection: %v", time.Since(start).Seconds(), at, err)
		return
	}
	defer conn.Close()
	c := zvt.NewClient(conn, zvt.Config{Password: o.Password, Currency: 978, T4: 10 * time.Second})
	ctx := context.Background()
	code, ok, err := c.Status(ctx)
	out.line("%7.3fs ask 05 01 after %v: status %02X sent=%v err=%v", time.Since(start).Seconds(), at, code, ok, err)
	si, err := c.LastTransaction(ctx)
	switch {
	case err != nil:
		out.line("%7.3fs ask 06 20 after %v: %v", time.Since(start).Seconds(), at, err)
	case si == nil:
		out.line("%7.3fs ask 06 20 after %v: no last transaction", time.Since(start).Seconds(), at)
	default:
		out.line("%7.3fs ask 06 20 after %v: result %02X amount %d terminal %s trace %d receipt %d original trace %d date %s",
			time.Since(start).Seconds(), at, si.ResultCode, si.Amount, si.TerminalID, si.Trace, si.Receipt, si.OrigTrace, si.Date)
	}
}

func runScript(w io.Writer, o scriptOpts) error {
	if o.T4 == 0 {
		o.T4 = 300 * time.Second
	}
	out := &syncWriter{w: w}
	start := time.Now()
	first, err := dial(o, out, "first: ", start)
	if err != nil {
		return err
	}
	defer first.c.Close()
	if err := first.pay(o.Amount); err != nil {
		return err
	}
	end := start.Add(o.T4)
	switch o.Mode {
	case "no-ack":
		res, err := first.follow(end, func(a zvt.APDU) bool { return a.Class == 0x04 && a.Instr == 0x0F })
		if err != nil || res.Class != 0x04 {
			return fmt.Errorf("no 04 0F came: %v", err)
		}
		first.say("04 0F not acknowledged; the socket stays open for %v", o.Hold)
		got := time.Now()
		var wg sync.WaitGroup
		for _, at := range o.Ask {
			wg.Add(1)
			go func(at time.Duration) {
				defer wg.Done()
				time.Sleep(time.Until(got.Add(at)))
				ask(o, out, at, start)
			}(at)
		}
		for time.Since(got) < o.Hold { // print a repeated 04 0F, acknowledge nothing
			if _, err := first.read(time.Until(got.Add(o.Hold))); err != nil {
				first.say("link: %v", err)
				break
			}
		}
		wg.Wait()
	case "close-after-result":
		res, err := first.follow(end, func(a zvt.APDU) bool { return a.Class == 0x04 && a.Instr == 0x0F })
		if err != nil || res.Class != 0x04 {
			return fmt.Errorf("no 04 0F came: %v", err)
		}
		if err := first.ack(res); err != nil {
			return err
		}
		first.c.Close()
		first.say("closed before 06 0F")
	case "hang":
		time.Sleep(o.Hold)
		first.say("read nothing for %v; what came meanwhile:", o.Hold)
		_, _ = first.read(time.Second)
	case "close-after":
		_, err := first.follow(start.Add(o.After), nil)
		first.c.Close()
		first.say("closed after %v (%v)", o.After, err)
	case "second":
		done := make(chan struct{})
		go func() {
			defer close(done)
			if _, err := first.follow(end, nil); err != nil {
				first.say("link: %v", err)
			}
		}()
		time.Sleep(o.After)
		second, err := dial(o, out, "second: ", start)
		if err != nil {
			return err
		}
		defer second.c.Close()
		if err := second.pay(o.Amount2); err != nil {
			return err
		}
		if _, err := second.follow(time.Now().Add(o.T4), func(a zvt.APDU) bool { return false }); err != nil {
			second.say("link: %v", err)
		}
		<-done
	default:
		return fmt.Errorf("unknown mode %q: %s", o.Mode, scriptModes)
	}
	return nil
}

func script(args []string) error {
	fs := flag.NewFlagSet("script", flag.ExitOnError)
	o := scriptOpts{}
	fs.StringVar(&o.Addr, "addr", "127.0.0.1:20007", "terminal host:port")
	fs.StringVar(&o.Password, "password", "123456", "ZVT password (for 06 20)")
	fs.Int64Var(&o.Amount, "amount", 100, "amount in minor units")
	fs.Int64Var(&o.Amount2, "amount2", 200, "amount of the second payment (mode second)")
	fs.StringVar(&o.Mode, "mode", "", scriptModes)
	fs.DurationVar(&o.Hold, "hold", 120*time.Second, "how long the socket stays open without acknowledging (no-ack) or unread (hang)")
	fs.DurationVar(&o.After, "after", 10*time.Second, "when to close (close-after) or to send the second payment (second)")
	fs.DurationVar(&o.T4, "t4", 300*time.Second, "longest wait for the terminal")
	asks := fs.String("ask", "2s,5s,8s,15s,30s,120s", "times after the 04 0F to ask 05 01 and 06 20 (no-ack)")
	fs.Parse(args)
	for _, s := range strings.Split(*asks, ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return err
		}
		o.Ask = append(o.Ask, d)
	}
	return runScript(os.Stdout, o)
}

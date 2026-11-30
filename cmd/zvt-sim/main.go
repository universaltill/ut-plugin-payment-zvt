// Command zvt-sim is the developer tool for the ZVT plugin: a terminal
// simulator (serve) and a minimal ECR client (client). Native only; it is not
// part of the wasip1 plugin artifact.
//
//	zvt-sim serve  [-addr 127.0.0.1:20007] [-outcome approved] [-v]
//	zvt-sim client [-addr 127.0.0.1:20007] [-password 123456] status|authorise|reversal|refund|eod [-amount N] [-receipt N]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt/tcpconn"
)

const outcomes = "approved declined timeout abort offline partial tip lost-status slow (empty = amount rule: .13 declined .99 timeout .98 offline .97 abort .96 lost-status .95 partial .55 tip .77 slow)"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "client":
		err = client(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: zvt-sim serve|client [flags]\noutcomes: %s\n", outcomes)
	os.Exit(2)
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:20007", "listen address (default ZVT port 20007)")
	outcome := fs.String("outcome", "", "scripted outcome: "+outcomes)
	password := fs.String("password", "123456", "registration password")
	honour := fs.Bool("honour-abort", false, "honour 06 B0 during a slow transaction")
	verbose := fs.Bool("v", false, "print every frame as hex")
	fs.Parse(args)
	cfg := sim.Config{Outcome: sim.Outcome(*outcome), Password: *password, HonourAbort: *honour}
	if *verbose {
		cfg.Log = func(dir string, f []byte) { fmt.Printf("%s % X\n", dir, f) }
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Println("zvt-sim listening on", ln.Addr(), "(simulator only; test PAN, no real card data)")
	return sim.New(cfg).Serve(ln)
}

func client(args []string) error {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:20007", "terminal host:port")
	password := fs.String("password", "123456", "ZVT password")
	amount := fs.Int64("amount", 100, "amount in minor units")
	receipt := fs.Int64("receipt", 0, "receipt number (reversal)")
	t4 := fs.Duration("t4", 30*time.Second, "wait for the result")
	fs.Parse(args)
	if fs.NArg() < 1 {
		usage()
	}
	cmd := fs.Arg(0)
	fs.Parse(fs.Args()[1:]) // flags may follow the command word
	conn, err := tcpconn.Dial(*addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	c := zvt.NewClient(conn, zvt.Config{Password: *password, Currency: 978, T4: *t4})
	ctx := context.Background()
	switch cmd {
	case "status":
		if err := c.Status(ctx); err != nil {
			return err
		}
		fmt.Println("terminal alive")
	case "authorise", "reversal", "refund":
		var r *zvt.Result
		switch cmd {
		case "authorise":
			r, err = c.Authorise(ctx, zvt.AuthOpts{Amount: *amount})
		case "reversal":
			r, err = c.Reverse(ctx, zvt.ReversalOpts{Receipt: *receipt})
		default:
			r, err = c.Refund(ctx, *amount)
		}
		if errors.Is(err, zvt.ErrOutcomeUnknown) {
			fmt.Println("OUTCOME UNKNOWN (not declined, not approved):", err)
			return nil
		}
		if err != nil {
			return err
		}
		printResult(r)
	case "eod":
		rep, err := c.EndOfDay(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("total %d.%02d, %d brand rows, sum check: %v\n", rep.Total/100, rep.Total%100, len(rep.Brands), rep.Verify() == nil)
		for _, b := range rep.Brands {
			fmt.Printf("  %-10s %3d x %d.%02d  receipts %d..%d\n", b.Brand, b.Count, b.Amount/100, b.Amount%100, b.ReceiptFrom, b.ReceiptTo)
		}
	default:
		usage()
	}
	return nil
}

func printResult(r *zvt.Result) {
	var st []string
	for _, s := range r.Statuses {
		st = append(st, s.Slug)
	}
	fmt.Printf("approved=%v aborted=%v statuses=[%s]\n", r.Approved, r.Aborted, strings.Join(st, " "))
	if i := r.Info; i != nil {
		fmt.Printf("result=%02X amount=%d terminal=%s trace=%d receipt=%d last4=%s tip=%d\n",
			i.ResultCode, i.Amount, i.TerminalID, i.Trace, i.Receipt, i.PANLast4, i.Tip)
	}
}

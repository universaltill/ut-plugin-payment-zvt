// Package sim is a ZVT terminal emulator with scripted outcomes.
//
// It is written independently from package zvt on purpose: it does not import
// it, and has its own framing, BCD and bitmap code, so a bug shared by an
// encoder and its own decoder cannot make a test pass. The two sides are tied
// together only by golden byte vectors in the tests.
//
// Everything here follows the public notes in docs/zvt-spec-notes.md. It uses
// published scheme test PANs only and never real card data. It is NOT a
// certified terminal: passing against it proves nothing about a real PT.
package sim

import (
	"net"
	"sync"
	"time"
)

// Outcome scripts what the terminal does with an authorisation.
type Outcome string

const (
	Auto       Outcome = ""            // pick by the amount rule below
	Approved   Outcome = "approved"    // 80 00, 04 0F (27 00), 06 0F
	Declined   Outcome = "declined"    // 04 0F with a non-zero result code
	Timeout    Outcome = "timeout"     // 80 00 then silence
	Abort      Outcome = "abort"       // PT cancels itself: 06 1E
	Offline    Outcome = "offline"     // socket closed before any 80 00
	Partial    Outcome = "partial"     // approves half if the ECR sent 1F70, else full
	Tip        Outcome = "tip"         // adds TipAmount, reports 1F36 and 1F3B
	LostStatus Outcome = "lost-status" // books the sale, sends 80 00, closes without 04 0F
	Slow       Outcome = "slow"        // SlowSteps intermediate statuses, SlowDelay apart

	NoAck             Outcome = "no-ack"              // books it and never answers: only the acknowledgement is lost, the link stays up
	LostCompletion    Outcome = "lost-completion"     // 04 0F acknowledged, then the link dies before 06 0F
	SilentAfterStatus Outcome = "silent-after-status" // 04 0F acknowledged, then nothing; the link stays up (06 B0 answered 84 83)
	AbortAfterStatus  Outcome = "abort-after-status"  // 04 0F says approved, then 06 1E (2.2.9: the transaction failed)
	WrongPIN          Outcome = "wrong-pin"           // 04 0F with result 55, the customer tries again, 04 0F with result 00
	Busy              Outcome = "busy"                // 84 9C: not accepted
	PaperOut          Outcome = "paper-out"           // 84 CC: not accepted
	Locked            Outcome = "locked"              // 80 00, then 06 1E at once (PA00P015 7.1)
)

// Amount rule when Config.Outcome is Auto (minor units, last two digits):
// 13 declined, 99 timeout, 98 offline, 97 abort, 96 lost-status, 95 partial,
// 55 tip, 77 slow, anything else approved.
func outcomeForAmount(a int64) Outcome {
	switch a % 100 {
	case 13:
		return Declined
	case 99:
		return Timeout
	case 98:
		return Offline
	case 97:
		return Abort
	case 96:
		return LostStatus
	case 95:
		return Partial
	case 55:
		return Tip
	case 77:
		return Slow
	}
	return Approved
}

// Card groups of the end-of-day split, in the order PA00P015 3.1.3 fixes.
const (
	BrandGirocard   = 1
	BrandJCB        = 2
	BrandMastercard = 3
	BrandAmex       = 4
	BrandVisa       = 5
	BrandDiners     = 6
	BrandRemaining  = 7
)

// Config of a simulated terminal.
type Config struct {
	Password    string // 6 digits, default "123456"
	TerminalID  string // 8 digits, default "12345678"
	Outcome     Outcome
	PAN         string        // test PAN, default 4111111111111111
	CardType    byte          // BMP 8A, default 5
	Brand       byte          // end-of-day bucket for new sales, default BrandVisa
	DeclineCode byte          // BMP 27 on decline, default 0x6F
	AbortCode   byte          // 06 1E data, default 0x6C
	TipAmount   int64         // default 100
	SlowSteps   int           // default 3
	SlowDelay   time.Duration // between statuses, default 20ms
	Delay       time.Duration // before 04 0F
	// HonourAbort: during Slow, a 06 B0 from the ECR ends the transaction
	// with 06 1E. When false the PT ignores it (both terminal behaviours are
	// UNVERIFIED on real hardware).
	HonourAbort bool
	// RefundOutcome scripts 06 31 and 06 30 ("" = approved).
	RefundOutcome Outcome
	// AutoReverse: a transaction whose 04 0F was not acknowledged is reversed
	// by the terminal (2.2.8). False = it stays booked (chapter 4.2 says the
	// terminal shall not reverse). The two chapters disagree.
	AutoReverse        bool
	AckWait            time.Duration // wait for the ECR's 80 00, default 300ms (T3 is 5 s)
	StatusCode         byte          // answer to 05 01 (chapter 11), default 00 ready
	NoRepeat           bool          // refuses 06 20 with 84 83
	SilentRepeat       bool          // never answers 06 20
	RepeatCode         byte          // refuses 06 20 with 84 and this code; 0: does not
	ReversedCode       byte          // refuses to reverse a payment twice with this code; 0: B4
	RefuseRegistration bool          // answers 06 00 with 84 (other commands with the right password work)
	Exclusive          bool          // answers 84 9C while another connection has a transaction running
	Now                func() time.Time
	Log                func(dir string, frame []byte) // "ECR->PT" / "PT->ECR"
}

// Sale is one booked transaction in the terminal's turnover storage.
type Sale struct {
	Receipt  int64
	Trace    int64
	Amount   int64
	Brand    byte
	Reversed bool
	Closed   bool
}

// last is the transaction 06 20 repeats.
type last struct {
	Sale
	result    byte
	origTrace int64
	tip       int64
	tipped    bool
}

// Terminal is the shared state of one simulated terminal.
type Terminal struct {
	mu       sync.Mutex
	cfg      Config
	sales    []Sale
	receipt  int64
	trace    int64
	last     *last
	refunds  []int64
	authReqs int
	active   int   // running transactions (Exclusive)
	eods     int   // 06 50 commands carried out
	seen     []int // CLASS<<8|INSTR of every ECR command
	syncs    int   // commands that carried TLV 1F1F
}

// New returns a terminal with defaults applied.
func New(cfg Config) *Terminal {
	if cfg.Password == "" {
		cfg.Password = "123456"
	}
	if cfg.TerminalID == "" {
		cfg.TerminalID = "12345678"
	}
	if cfg.PAN == "" {
		cfg.PAN = "4111111111111111"
	}
	if cfg.CardType == 0 {
		cfg.CardType = 5
	}
	if cfg.Brand == 0 {
		cfg.Brand = BrandVisa
	}
	if cfg.DeclineCode == 0 {
		cfg.DeclineCode = 0x6F
	}
	if cfg.AbortCode == 0 {
		cfg.AbortCode = 0x6C
	}
	if cfg.TipAmount == 0 {
		cfg.TipAmount = 100
	}
	if cfg.SlowSteps == 0 {
		cfg.SlowSteps = 3
	}
	if cfg.SlowDelay == 0 {
		cfg.SlowDelay = 20 * time.Millisecond
	}
	if cfg.AckWait == 0 {
		cfg.AckWait = 300 * time.Millisecond
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Terminal{cfg: cfg, receipt: 100, trace: 40}
}

// SetOutcome changes the script for later authorisations.
func (t *Terminal) SetOutcome(o Outcome) {
	t.mu.Lock()
	t.cfg.Outcome = o
	t.mu.Unlock()
}

// Set changes the configuration for later commands.
func (t *Terminal) Set(f func(*Config)) {
	t.mu.Lock()
	f(&t.cfg)
	t.mu.Unlock()
}

func (t *Terminal) config() Config {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cfg
}

// OtherTill books a sale that did not come from the till under test: a second
// till on the same terminal, or a payment typed in on the terminal itself.
func (t *Terminal) OtherTill(amount int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last = &last{Sale: t.bookLocked(amount, t.cfg.Brand)}
}

// DayEnd is a day end done on the terminal itself. restart: the receipt numbers
// begin again at 1 (whether a real terminal does that is UNVERIFIED).
func (t *Terminal) DayEnd(restart bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.sales {
		t.sales[i].Closed = true
	}
	if restart {
		t.receipt = 0
	}
}

// RepeatAs changes what 06 20 repeats: the last transaction again, with this
// result code, BMP 37 and a trace that is step higher. Nothing is booked.
func (t *Terminal) RepeatAs(result byte, step, origTrace int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	l := *t.last
	l.result, l.origTrace = result, origTrace
	l.Trace += step
	t.last = &l
}

// ReverseByHand is a reversal typed in on the terminal.
func (t *Terminal) ReverseByHand(receipt int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.sales {
		if x := &t.sales[i]; x.Receipt == receipt && !x.Closed && !x.Reversed {
			x.Reversed = true
			t.trace++
			l := last{Sale: *x, origTrace: x.Trace}
			l.Trace = t.trace
			t.last = &l
		}
	}
}

// Count returns how often the ECR sent the command.
func (t *Terminal) Count(class, instr byte) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, c := range t.seen {
		if c == int(class)<<8|int(instr) {
			n++
		}
	}
	return n
}

// Syncs counts commands that carried TLV 1F1F. On a real terminal that tag can
// reverse the last payment (chapter 4.2), whoever made it.
func (t *Terminal) Syncs() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.syncs
}

// Sales returns a copy of the turnover storage.
func (t *Terminal) Sales() []Sale {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Sale(nil), t.sales...)
}

// OpenTotal is the sum of non-reversed sales in the open batch.
func (t *Terminal) OpenTotal() (count int, amount int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range t.sales {
		if !s.Reversed && !s.Closed {
			count++
			amount += s.Amount
		}
	}
	return
}

// AuthRequests counts 06 01 commands received (double-charge checks).
func (t *Terminal) AuthRequests() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.authReqs
}

// Seed books n sales of the brand with the given total (spread evenly, the
// last absorbs the remainder) into the open batch, for end-of-day tests.
func (t *Terminal) Seed(brand byte, n int, total int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	each := total / int64(n)
	for i := 0; i < n; i++ {
		a := each
		if i == n-1 {
			a = total - each*int64(n-1)
		}
		t.last = &last{Sale: t.bookLocked(a, brand)}
	}
}

func (t *Terminal) bookLocked(amount int64, brand byte) Sale {
	t.receipt = t.receipt%9999 + 1 // wraps at 9999, like the 2-byte BCD field
	t.trace++
	s := Sale{Receipt: t.receipt, Trace: t.trace, Amount: amount, Brand: brand}
	t.sales = append(t.sales, s)
	return s
}

// Serve accepts connections until ln closes. One session per connection.
func (t *Terminal) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go t.ServeConn(c)
	}
}

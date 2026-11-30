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

// Brand ids written into the end-of-day split. Own numbering, UNVERIFIED
// against the spec (the spec's brand set is Girocard, JCB, Eurocard, Amex,
// VISA, Diners, remaining).
const (
	BrandGirocard  = 1
	BrandJCB       = 2
	BrandEurocard  = 3
	BrandAmex      = 4
	BrandVisa      = 5
	BrandDiners    = 6
	BrandRemaining = 7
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
	Now         func() time.Time
	Log         func(dir string, frame []byte) // "ECR->PT" / "PT->ECR"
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

// Terminal is the shared state of one simulated terminal.
type Terminal struct {
	mu       sync.Mutex
	cfg      Config
	sales    []Sale
	receipt  int64
	trace    int64
	lost     int64 // receipt of a sale whose 04 0F never reached the ECR
	refunds  []int64
	authReqs int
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
		t.bookLocked(a, brand)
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

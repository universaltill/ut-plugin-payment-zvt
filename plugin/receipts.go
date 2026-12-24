package plugin

import (
	"strconv"
	"unicode/utf8"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// maxReceiptText is the contract's limit for receipt_text: core drops a longer
// one whole.
const maxReceiptText = 4096

// addReceipts puts the terminal's receipt lines into an answer. receipt_text is
// the customer's copy, which core prints under the payment. The merchant's copy
// has no field in the contract yet and goes out as merchant_receipt_text.
func addReceipts(f map[string]any, rs []zvt.Receipt) {
	customer, merchant := splitReceipts(rs)
	if customer != "" {
		f["receipt_text"] = customer
	}
	if merchant != "" {
		f["merchant_receipt_text"] = merchant
	}
}

// splitReceipts tells the copies apart by their type (tag 1F07). 06 D1 lines
// carry none: a single slip is then the customer's, and of two the terminal
// prints the merchant's first (UNVERIFIED: 1F04 lets a terminal turn that
// round, so both texts are kept).
func splitReceipts(rs []zvt.Receipt) (customer, merchant string) {
	untyped := 0
	for _, r := range rs {
		if r.Type == 0 {
			untyped++
		}
	}
	add := func(dst *string, r zvt.Receipt) {
		if *dst != "" {
			*dst += "\n\n"
		}
		*dst = cut(*dst + r.Text())
	}
	n := 0
	for _, r := range rs {
		switch {
		case r.Type == 1, r.Type == 3:
			add(&merchant, r)
		case r.Type == 2:
			add(&customer, r)
		default:
			if n++; untyped > 1 && n%2 == 1 {
				add(&merchant, r)
			} else {
				add(&customer, r)
			}
		}
	}
	return
}

func cut(s string) string {
	if utf8.RuneCountInString(s) <= maxReceiptText {
		return s
	}
	return string([]rune(s)[:maxReceiptText])
}

type receiptRec struct {
	ID       string        `json:"id"`
	Receipts []zvt.Receipt `json:"receipts"`
}

func receiptKey(slot int) string { return "receipt." + strconv.Itoa(slot) }

// keepReceipts stores the lines of the last approval, so that a repeat of the
// call whose answer was lost still prints them.
func (h Host) keepReceipts(a attempt, rs []zvt.Receipt) {
	if len(rs) == 0 {
		return
	}
	if err := h.put(receiptKey(a.Slot), receiptRec{ID: a.ID, Receipts: rs}); err != nil {
		h.logf("zvt: could not keep the receipt lines: %v", err)
	}
}

func (h Host) keptReceipts(a attempt) []zvt.Receipt {
	var r receiptRec
	if h.get(receiptKey(a.Slot), &r) != nil || r.ID != a.ID {
		return nil
	}
	return r.Receipts
}

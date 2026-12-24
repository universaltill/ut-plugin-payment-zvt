package plugin

import (
	"testing"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

// What the terminal refuses before it starts is a plain answer: no money moved,
// and the same sale may be sent again once the cause is gone.
func TestARefusedCommandFreesTheSale(t *testing.T) {
	for out, code := range map[sim.Outcome]string{sim.PaperOut: "printer_not_ready", sim.Busy: "terminal_busy"} {
		r := newRig(t, sim.Config{Outcome: out})
		wantDecline(t, r.authorize("s1", 1000), code)
		r.terms[0].SetOutcome(sim.Approved)
		wantApproved(t, r.authorize("s1", 1000))
		if n, sum := r.terms[0].OpenTotal(); n != 1 || sum != 1000 {
			t.Fatalf("%s: booked %d, %d", code, n, sum)
		}
	}
}

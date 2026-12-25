package zvt_test

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

// The simulator and the codec are independent implementations. This test ties
// them together through byte vectors that were written by hand from the notes:
// a divergence in either side fails here.
func TestSimulatorAndCodecAgreeOnGoldenBytes(t *testing.T) {
	fixed := time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC)
	_, lg, dial := start(t, sim.Config{Outcome: sim.Approved, Now: func() time.Time { return fixed }})
	c := dial(zvt.Config{Currency: 978})
	if _, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1999}); err != nil {
		t.Fatal(err)
	}
	wantCmd := "ECR->PT 06 01 0A 04 00 00 00 00 19 99 49 09 78"
	wantStatus := "PT->ECR 04 0F 2C 27 00 04 00 00 00 00 19 99 0B 00 00 41 0C 12 34 56 0D 11 30 " +
		"29 12 34 56 78 49 09 78 87 01 01 8A 05 22 F0 F8 41 11 11 11 11 11 11 11"
	var haveCmd, haveStatus bool
	for _, l := range lg.all() {
		haveCmd = haveCmd || l == wantCmd
		haveStatus = haveStatus || l == wantStatus
	}
	if !haveCmd || !haveStatus {
		t.Errorf("golden frames missing (cmd %v, status %v) in %v", haveCmd, haveStatus, lg.all())
	}
	// And the codec's own encoder produces the same command bytes.
	a, _ := zvt.BuildAuthorisation(zvt.AuthOpts{Amount: 1999, Currency: 978})
	got, _ := a.Marshal()
	want, _ := hex.DecodeString(strings.ReplaceAll(strings.TrimPrefix(wantCmd, "ECR->PT "), " ", ""))
	if !bytes.Equal(got, want) {
		t.Errorf("codec % X != golden % X", got, want)
	}
}

func goldenHas(lg *logBuf, want string) bool {
	for _, l := range lg.all() {
		if l == want {
			return true
		}
	}
	return false
}

// Tip (BMP 06 container with 1F36 and 1F3B) and end-of-day (BMP 60) bytes,
// hand-built from the notes, so the simulator and codec cannot silently share
// a wrong layout on these paths.
func TestSimulatorTipAndEndOfDayGoldenBytes(t *testing.T) {
	fixed := time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC)
	term, lg, dial := start(t, sim.Config{Outcome: sim.Tip, Now: func() time.Time { return fixed }})
	c := dial(zvt.Config{Currency: 978})
	res, err := c.Authorise(bg(), zvt.AuthOpts{Amount: 1000})
	if err != nil || res.Info.Tip != 100 {
		t.Fatalf("%+v %v", res, err)
	}
	wantTip := "PT->ECR 04 0F 3B 27 00 04 00 00 00 00 11 00 0B 00 00 41 0C 12 34 56 0D 11 30 " +
		"29 12 34 56 78 49 09 78 87 01 01 8A 05 22 F0 F8 41 11 11 11 11 11 11 11 " +
		"06 0D 1F 36 06 00 00 00 00 01 00 1F 3B 01 01"
	if !goldenHas(lg, wantTip) {
		t.Errorf("tip golden frame missing in %v", lg.all())
	}
	term.SetOutcome(sim.Approved)
	// Close the open batch (receipt 101, 11.00) and look at the report frame.
	rep, err := c.EndOfDay(bg())
	if err != nil || rep.Total != 1100 {
		t.Fatalf("%+v %v", rep, err)
	}
	// 27 00 | 04 total | 60 LLL(53): receipts 0101 0101, then count (1 binary) and
	// turnover (6 BCD) for Girocard, JCB, Mastercard, Amex, VISA, Diners, the rest
	// (PA00P015 13.14 section 3.1.3) | 0B trace 42 | 0C | 0D
	none := " 00 00 00 00 00 00 00"
	wantEoD := "PT->ECR 04 0F 4D 27 00 04 00 00 00 00 11 00 60 F0 F5 F3 01 01 01 01" + none + none + none + none +
		" 01 00 00 00 00 11 00" + none + none + " " +
		"0B 00 00 42 0C 12 34 56 0D 11 30"
	if !goldenHas(lg, wantEoD) {
		t.Errorf("EoD golden frame missing in %v", lg.all())
	}
}

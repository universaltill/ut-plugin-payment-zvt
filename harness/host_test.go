package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/universaltill/universal-till/internal/data"
	"github.com/universaltill/universal-till/internal/db"
	"github.com/universaltill/universal-till/internal/plugins"
	"github.com/universaltill/universal-till/internal/secrets"
	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

const testPAN = "4111111111111111"

var (
	keyOnce   sync.Once
	buildOnce sync.Once
	wasmPath  string
	buildErr  error
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	return filepath.Dir(wd)
}

// builtWasm builds ./wasm (the shipped module) once per run.
func builtWasm(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "zvt-harness-")
		if err != nil {
			buildErr = err
			return
		}
		wasmPath = filepath.Join(dir, "plugin.wasm")
		cmd := exec.Command("go", "build", "-trimpath", "-o", wasmPath, "./wasm")
		cmd.Dir = repoRoot(t)
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("build wasm: %v\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return wasmPath
}

type terminalProc struct {
	term *sim.Terminal
	ln   net.Listener
	host string
	port int
}

func startSim(t *testing.T, cfg sim.Config) *terminalProc {
	t.Helper()
	if cfg.Password == "" {
		cfg.Password = "987654"
	}
	term := sim.New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go term.Serve(ln)
	t.Cleanup(func() { ln.Close() })
	a := ln.Addr().(*net.TCPAddr)
	return &terminalProc{term: term, ln: ln, host: a.IP.String(), port: a.Port}
}

type hostRig struct {
	t   *testing.T
	d   *db.DB
	rt  *plugins.WasmRuntime
	id  string
	ctx context.Context
}

// install persists the REAL manifest through the host's parser and installer,
// grants every permission it declares (what an admin does at the install
// prompt), writes the settings and syncs the runtime. id is unique per test
// because the host's tcp handle registry is process-wide and keyed by plugin id.
func install(t *testing.T, id string) *hostRig {
	t.Helper()
	wasm := builtWasm(t)
	root := repoRoot(t)
	// secret settings (the password) are sealed at rest by the host.
	keyOnce.Do(func() {
		dir, _ := os.MkdirTemp("", "zvt-harness-key-")
		secrets.SetDefault(secrets.NewKeyStoreAt(filepath.Join(dir, "plugin_settings_key.bin"), nil))
	})
	raw, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := plugins.ParseManifest(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("the host refuses our manifest: %v", err)
	}
	m.ID = id
	base := t.TempDir()
	dst := filepath.Join(base, id, m.Version, "bin")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(wasm)
	if err := os.WriteFile(filepath.Join(dst, "plugin.wasm"), b, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "h.db")
	d, err := db.Open(f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	if err := plugins.PersistManifest(ctx, d.DB, m, plugins.InstallOptions{BundledLockVerified: true}); err != nil {
		t.Fatalf("PersistManifest: %v", err)
	}
	repo := data.NewPluginRepo(d.DB)
	for _, p := range m.Permissions {
		if err := repo.SetPermission(ctx, id, p, true); err != nil {
			t.Fatalf("grant %s: %v", p, err)
		}
	}
	rt := plugins.NewWasmRuntime(base)
	h := &hostRig{t: t, d: d, rt: rt, id: id, ctx: ctx}
	t.Cleanup(func() { rt.Close(context.Background()) })
	return h
}

func (h *hostRig) set(key string, v any) {
	h.t.Helper()
	b, _ := json.Marshal(v)
	secret := key == "password"
	if err := data.NewPluginRepo(h.d.DB).UpsertPluginSettingScoped(h.ctx, h.id, key, string(b), "register", secret); err != nil {
		h.t.Fatalf("set %s: %v", key, err)
	}
}

func (h *hostRig) terminal(slot int, p *terminalProc) {
	k := "terminal" + strconv.Itoa(slot)
	h.set(k+".host", p.host)
	h.set(k+".port", p.port)
}

func (h *hostRig) sync() { h.rt.Sync(h.ctx, h.d.DB) }

type answer struct {
	F     map[string]any
	Raw   string
	Exit  int
	Err   error
	Took  time.Duration
	Fired bool
}

func (a answer) str(k string) string { s, _ := a.F[k].(string); return s }

// fire sends one event through WasmRuntime.HandleEvent, exactly as the till's
// tender path does, and decodes the answer (stdout JSON) and the exit code.
func (h *hostRig) fire(typ, eventID string, payload map[string]any) answer {
	h.t.Helper()
	pj, _ := json.Marshal(payload)
	ev := plugins.Event{ID: eventID, Type: typ, Timestamp: time.Now(), Payload: pj}
	start := time.Now()
	out, err := h.rt.HandleEvent(h.ctx, h.id, ev)
	a := answer{F: map[string]any{}, Took: time.Since(start)}
	var ee *plugins.HandlerExitError
	switch {
	case err == nil:
		a.Raw = string(out)
	case errors.As(err, &ee):
		a.Exit, a.Raw, a.Err = ee.Code, string(ee.Stdout), err
	default:
		h.t.Fatalf("HandleEvent %s: %v", typ, err)
	}
	if strings.TrimSpace(a.Raw) != "" {
		if jerr := json.Unmarshal([]byte(a.Raw), &a.F); jerr != nil {
			h.t.Fatalf("answer is not JSON: %q", a.Raw)
		}
	}
	return a
}

func (h *hostRig) authorize(id string, amount int64) answer {
	return h.fire("payment.zvt.authorize", id, map[string]any{"amount": amount, "currency": "eur"})
}

func wantApproved(t *testing.T, a answer) {
	t.Helper()
	if a.Exit != 0 || a.str("outcome") != "approved" {
		t.Fatalf("want approved, got exit %d err %v %s", a.Exit, a.Err, a.Raw)
	}
}

func wantDecline(t *testing.T, a answer, code string) {
	t.Helper()
	if a.Exit == 0 || a.str("outcome") != "declined" || a.str("decline_code") != code {
		t.Fatalf("want declined %q, got exit %d %s", code, a.Exit, a.Raw)
	}
}

func (h *hostRig) storage(key string) string {
	b, err := data.NewPluginRepo(h.d.DB).StorageGet(h.ctx, h.id, key)
	if err != nil {
		return ""
	}
	return string(b)
}

func (h *hostRig) allStorage() string {
	out := h.storage("last_receipt_sync")
	out += h.attempts(1) + h.attempts(2)
	for _, k := range []string{"lease.1", "eod.1", "receipt.1"} {
		out += h.storage(k)
	}
	for i := 0; i < 8; i++ {
		out += h.storage("refunds." + strconv.Itoa(i))
	}
	return out
}

func TestManifestIsAcceptedByTheHost(t *testing.T) {
	h := install(t, "com.test.zvt.manifest")
	_ = h // PersistManifest and every permission grant succeeded in install
}

func TestHostApprovedSaleRefundAndReversal(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.Approved})
	h := install(t, "com.test.zvt.sale")
	h.terminal(1, p)
	h.set("password", "987654")
	h.sync()

	a := h.authorize("req-1", 1999)
	wantApproved(t, a)
	ref := a.str("transaction_ref")
	if !strings.HasPrefix(ref, "zvt1:12345678:") || a.str("masked_pan") != "****1111" {
		t.Fatalf("answer: %s", a.Raw)
	}
	if got := p.term.AuthRequests(); got != 1 {
		t.Fatalf("terminal saw %d authorisations", got)
	}
	if strings.Contains(a.Raw, testPAN) || strings.Contains(h.allStorage(), testPAN) {
		t.Fatal("full PAN leaked")
	}
	if strings.Contains(h.allStorage(), "987654") || strings.Contains(a.Raw, "987654") {
		t.Fatal("password leaked into storage or an answer")
	}

	// reversal of that sale, per-leg refund of another, both through the host
	rev := h.fire("payment.zvt.refund", "rev-1", map[string]any{
		"amount": 1999, "currency": "eur", "reversal": true, "authorize_request_id": "req-1",
		"original_payments": []map[string]any{{"transaction_ref": ref, "amount": 1999, "tip_amount": 0}},
	})
	wantApproved(t, rev)
	if n, _ := p.term.OpenTotal(); n != 0 {
		t.Fatal("sale not reversed on the terminal")
	}
	b := h.authorize("req-2", 1000)
	wantApproved(t, b)
	rf := h.fire("payment.zvt.refund", "ref-1", map[string]any{
		"amount": 400, "currency": "eur",
		"original_payments": []map[string]any{{"transaction_ref": b.str("transaction_ref"), "amount": 1000, "tip_amount": 0}},
	})
	wantApproved(t, rf)
	if got := p.term.Refunds(); len(got) != 1 || got[0] != 400 {
		t.Fatalf("refunds %v", got)
	}
	// no reference: nothing is sent
	wantDecline(t, h.fire("payment.zvt.refund", "ref-2", map[string]any{"amount": 100, "currency": "eur"}), "unknown_original_payment")
}

// The full refund of today's sale as a cancellation, before and after the day end (ut-docs#8965).
func TestHostVoid(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.Approved})
	h := install(t, "com.test.zvt.void")
	h.terminal(1, p)
	h.set("password", "987654")
	h.sync()
	void := func(id, ref string) answer {
		return h.fire("payment.zvt.refund", id, map[string]any{"amount": 700, "currency": "eur", "void": true,
			"original_payments": []map[string]any{{"transaction_ref": ref, "amount": 700, "tip_amount": 0, "refunded_amount": 0}}})
	}
	a := h.authorize("req-1", 700)
	wantApproved(t, a)
	wantApproved(t, void("v-1:void", a.str("transaction_ref")))
	if n, _ := p.term.OpenTotal(); n != 0 {
		t.Fatal("not cancelled on the terminal")
	}
	b := h.authorize("req-2", 700)
	wantApproved(t, b)
	p.term.DayEnd(false)
	wantDecline(t, void("v-2:void", b.str("transaction_ref")), "void_not_possible")
	if p.term.Count(0x06, 0x31) != 0 {
		t.Fatal("a refund to the card was sent by itself")
	}
}

func TestHostDeclinedAndOffline(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.Declined})
	h := install(t, "com.test.zvt.decline")
	h.terminal(1, p)
	h.sync()
	wantDecline(t, h.authorize("d1", 1000), "declined")
	// the terminal drops the link after the command was written: unknown, never "not charged"
	p.term.SetOutcome(sim.Offline)
	wantDecline(t, h.authorize("d2", 1000), "outcome_unknown")
	// nothing listening: refused, nothing written
	p.ln.Close()
	wantDecline(t, h.authorize("d3", 1000), "terminal_unreachable")
}

// An address the saved setting does not name, a public address, a hostname:
// refused before any connection (and the host would refuse the dial as well).
func TestHostInvalidAddressNeverConnects(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.Approved})
	h := install(t, "com.test.zvt.addr")
	for _, bad := range []string{"8.8.8.8", "169.254.169.254", "terminal.local", "http://10.0.0.5"} {
		h.set("terminal1.host", bad)
		h.set("terminal1.port", p.port)
		h.sync()
		wantDecline(t, h.authorize("a-"+bad, 1000), "invalid_reader")
	}
	if p.term.AuthRequests() != 0 {
		t.Fatal("terminal contacted")
	}
}

// The setting-bound grant follows the saved address: with terminal 2 pointing
// at a terminal and terminal 1 empty, only that address is reachable, and a
// reader id picks it.
func TestHostTwoTerminals(t *testing.T) {
	p1 := startSim(t, sim.Config{Outcome: sim.Approved, TerminalID: "11111111"})
	p2 := startSim(t, sim.Config{Outcome: sim.Approved, TerminalID: "22222222"})
	h := install(t, "com.test.zvt.two")
	h.terminal(1, p1)
	h.terminal(2, p2)
	h.sync()
	a := h.fire("payment.zvt.authorize", "x", map[string]any{"amount": 500, "currency": "eur", "reader_id": "terminal2"})
	wantApproved(t, a)
	if a.str("terminal_id") != "22222222" || p1.term.AuthRequests() != 0 {
		t.Fatalf("wrong terminal: %s", a.Raw)
	}
	r := h.fire("payment.zvt.readers", "q", map[string]any{"op": "state", "readers": []string{"terminal1", "terminal2"}})
	if r.Exit != 0 || strings.Count(r.Raw, `"ready"`) != 2 {
		t.Fatalf("readers: %s", r.Raw)
	}
}

// The gate cut. The host cuts a TCP plugin's authorize at 30 s; the plugin
// stops reading at 25 s, answers outcome_unknown and leaves the handle open in
// the host's process-wide registry. A retry with the same request id (a fresh
// module instance) resumes THAT socket and reads the terminal's answer: one
// authorisation on the terminal, never two. This is the ADR-0233 "first Dev
// task" measurement for handle survival after a guest cut.
func TestHostGateCutThenResume(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~30 s: the real host gate is 30 s")
	}
	if coreWaits(t) {
		t.Skip("this till gives the payment authorize_wait_seconds: see TestHostLongWait")
	}
	t.Parallel()
	p := startSim(t, sim.Config{Outcome: sim.Approved, Delay: 27 * time.Second})
	h := install(t, "com.test.zvt.cut")
	h.terminal(1, p)
	h.sync()

	a := h.authorize("cut-1", 2500)
	wantDecline(t, a, "outcome_unknown")
	if a.Took < 24*time.Second || a.Took > 29*time.Second {
		t.Fatalf("the plugin answered after %v, want about 25 s (gate 30 s minus 5 s)", a.Took)
	}
	if !strings.Contains(h.attempts(1), `"state":"pending"`) {
		t.Fatalf("attempt not stored: %s", h.attempts(1))
	}
	b := h.authorize("cut-1", 2500)
	wantApproved(t, b)
	if got := p.term.AuthRequests(); got != 1 {
		t.Fatalf("terminal saw %d authorisations, want 1", got)
	}
	if strings.Contains(h.allStorage(), testPAN) {
		t.Fatal("PAN in storage")
	}
}

// Moving the saved address moves the grant: an open handle to the old address
// is refused on its next call (host re-checks every tcp_read), the plugin
// answers outcome_unknown again and never charges a second time.
func TestHostAddressChangeMidAttempt(t *testing.T) {
	if testing.Short() {
		t.Skip("takes ~30 s")
	}
	if coreWaits(t) {
		t.Skip("this till gives the payment authorize_wait_seconds")
	}
	t.Parallel()
	p := startSim(t, sim.Config{Outcome: sim.Approved, Delay: 27 * time.Second})
	other := startSim(t, sim.Config{Outcome: sim.Approved})
	h := install(t, "com.test.zvt.move")
	h.terminal(1, p)
	h.sync()
	wantDecline(t, h.authorize("m-1", 1500), "outcome_unknown")
	h.terminal(1, other) // a manager edits the address
	wantDecline(t, h.authorize("m-1", 1500), "outcome_unknown")
	if other.term.AuthRequests() != 0 || p.term.AuthRequests() != 1 {
		t.Fatalf("auths old=%d new=%d", p.term.AuthRequests(), other.term.AuthRequests())
	}
}

// coreWaits reports whether the till next door knows authorize_wait_seconds
// (universal-till v0.45.1 and later).
func coreWaits(t *testing.T) bool {
	t.Helper()
	mod, err := exec.Command("go", "list", "-f", "{{.Dir}}", "github.com/universaltill/universal-till/internal/plugins").Output()
	if err != nil {
		return false
	}
	files, _ := filepath.Glob(filepath.Join(strings.TrimSpace(string(mod)), "*.go"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); !strings.HasSuffix(f, "_test.go") && bytes.Contains(b, []byte("authorize_wait_seconds")) {
			return true
		}
	}
	return false
}

// A customer who needs 40 s: past the old 30 s limit, on the real host.
func TestHostLongWait(t *testing.T) {
	if testing.Short() || !coreWaits(t) {
		t.Skip("takes 40 s and needs universal-till v0.45.1")
	}
	t.Parallel()
	p := startSim(t, sim.Config{Outcome: sim.Approved, Delay: 40 * time.Second})
	h := install(t, "com.test.zvt.wait")
	h.terminal(1, p)
	h.sync()
	a := h.authorize("w-1", 2500)
	wantApproved(t, a)
	if a.Took < 40*time.Second || p.term.AuthRequests() != 1 {
		t.Fatalf("took %v, %d payments", a.Took, p.term.AuthRequests())
	}
}

// Cancel and status run beside the payment in their own module instances and
// reach it only through the plugin's storage.
func TestHostCancelBesideARunningPayment(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.Timeout, HonourAbort: true})
	h := install(t, "com.test.zvt.cancel")
	h.terminal(1, p)
	h.sync()
	done := make(chan answer, 1)
	go func() { done <- h.authorize("c-1", 1500) }()
	time.Sleep(3 * time.Second)
	ask := map[string]any{"op": "status", "kind": "authorize", "authorize_request_id": "c-1", "amount": 1500, "currency": "eur"}
	if s := h.fire("payment.zvt.status", "q-1", ask); s.str("outcome") != "pending" || s.str("progress") != "on_machine" {
		t.Fatalf("status: %s", s.Raw)
	}
	if c := h.fire("payment.zvt.cancel", "x-1", map[string]any{"authorize_request_id": "c-1"}); c.Exit != 0 || c.F["ok"] != true {
		t.Fatalf("cancel: %s", c.Raw)
	}
	select {
	case a := <-done:
		wantDecline(t, a, "cancelled")
	case <-time.After(10 * time.Second):
		t.Fatal("the cancel did not reach the payment")
	}
}

// attempts returns every payment record of a terminal (16 keys).
func (h *hostRig) attempts(slot int) string {
	out := ""
	for b := 0; b < 16; b++ {
		out += h.storage("attempts." + strconv.Itoa(slot) + "." + strconv.Itoa(b))
	}
	return out
}

// A lost completion stays unknown on the real host, also after the terminal's
// wait: no setting lets the plugin decide it from the last transaction.
func TestHostLostCompletionStaysUnknown(t *testing.T) {
	p := startSim(t, sim.Config{Outcome: sim.LostCompletion})
	h := install(t, "com.test.zvt.nosettle")
	h.set("password", "987654")
	h.terminal(1, p)
	h.sync()
	wantDecline(t, h.authorize("n-1", 1200), "outcome_unknown")
	wantDecline(t, h.authorize("n-1", 1200), "outcome_unknown")
	time.Sleep(9 * time.Second)
	wantDecline(t, h.authorize("n-1", 1200), "outcome_unknown")
	if p.term.AuthRequests() != 1 || p.term.Count(0x06, 0x20) != 0 {
		t.Fatalf("06 01 x%d, 06 20 x%d", p.term.AuthRequests(), p.term.Count(0x06, 0x20))
	}
}

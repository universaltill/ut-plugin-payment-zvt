package plugin

import (
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/sim"
)

const testPAN = "4111111111111111" // the simulator's published scheme test number

// memKV enforces the real host storage limits: 1,024 keys, 128 B key, 64 KiB
// value; a refused write returns the host's error.
type memKV struct {
	mu sync.Mutex
	m  map[string][]byte
	// lose: "error" = every write is refused, "silent" = it answers ok and keeps
	// nothing. unreadable: the host fails every read.
	lose       string
	unreadable bool
}

func newKV() *memKV { return &memKV{m: map[string][]byte{}} }

func (k *memKV) Get(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.unreadable {
		return "", &HostError{"storage_get", CodeInternal}
	}
	return string(k.m[key]), nil
}

func (k *memKV) Put(key string, v []byte) error {
	if len(v) == 0 { // the till's plugin_storage.value is NOT NULL and an empty value arrives as NULL
		return &HostError{"storage_set", CodeInternal}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	switch k.lose {
	case "error":
		return &HostError{"storage_set", CodeInternal}
	case "silent":
		return nil
	}
	if len(key) > 128 || len(v) > 64<<10 {
		return &HostError{"storage_set", CodeInvalid}
	}
	if _, ok := k.m[key]; !ok && len(k.m) >= 1024 {
		return &HostError{"storage_set", -5}
	}
	k.m[key] = append([]byte(nil), v...)
	return nil
}

func (k *memKV) dump() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	var b strings.Builder
	for key, v := range k.m {
		b.WriteString(key + "=" + string(v) + "\n")
	}
	return b.String()
}

// netTCP behaves like the host's tcp_* functions over real loopback sockets:
// handles live in a registry that outlives a Handle call, 4 per plugin, a read
// timeout and a closed peer both return -3, and an address that is not one of
// the two configured terminals is refused with -2 (the setting-bound grant).
type netTCP struct {
	mu      sync.Mutex
	conns   map[int32]net.Conn
	next    int32
	allowed func(host string, port int) bool
	opens   []string
	// dropOnAuth closes the connection right after a 06 01 is written: the
	// terminal got the command, the link then died before any acknowledgement.
	dropOnAuth bool
	// speed divides read timeouts, for a clock that runs faster (rig.fast).
	speed time.Duration
	// onClose runs after a handle is closed (tests move the clock with it).
	onClose func()
}

func newNetTCP(allowed func(string, int) bool) *netTCP {
	return &netTCP{conns: map[int32]net.Conn{}, allowed: allowed}
}

func (n *netTCP) Open(host string, port int, timeout time.Duration) (int32, error) {
	n.mu.Lock()
	n.opens = append(n.opens, net.JoinHostPort(host, strconv.Itoa(port)))
	n.mu.Unlock()
	if n.allowed != nil && !n.allowed(host, port) {
		return 0, &HostError{"tcp_open", CodeDenied}
	}
	n.mu.Lock()
	if len(n.conns) >= 4 {
		n.mu.Unlock()
		return 0, &HostError{"tcp_open", CodeInvalid}
	}
	n.mu.Unlock()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return 0, &HostError{"tcp_open", CodeInternal}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	h := n.next
	n.next++
	n.conns[h] = c
	return h, nil
}

func (n *netTCP) get(h int32) net.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.conns[h]
}

func (n *netTCP) Write(h int32, p []byte) error {
	c := n.get(h)
	if c == nil {
		return &HostError{"tcp_write", CodeNotFound}
	}
	_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write(p); err != nil {
		return &HostError{"tcp_write", CodeInternal}
	}
	if n.dropOnAuth && len(p) >= 2 && p[0] == 0x06 && p[1] == 0x01 {
		time.Sleep(50 * time.Millisecond) // let the terminal read it first
		_ = c.Close()
	}
	return nil
}

func (n *netTCP) Read(h int32, buf []byte, timeout time.Duration) (int, error) {
	c := n.get(h)
	if c == nil {
		return 0, &HostError{"tcp_read", CodeNotFound}
	}
	if n.speed > 0 {
		timeout /= n.speed
	}
	_ = c.SetReadDeadline(time.Now().Add(timeout))
	k, err := c.Read(buf)
	if err != nil && k == 0 {
		return 0, &HostError{"tcp_read", CodeInternal}
	}
	return k, nil
}

func (n *netTCP) Close(h int32) {
	n.mu.Lock()
	c := n.conns[h]
	delete(n.conns, h)
	n.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	if n.onClose != nil {
		n.onClose()
	}
}

func (n *netTCP) open() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.conns)
}

func (n *netTCP) opened() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]string(nil), n.opens...)
}

type rig struct {
	t        *testing.T
	kv       *memKV
	tcp      *netTCP
	settings map[string]string
	terms    [slots]*sim.Terminal
	logs     []string
	logMu    sync.Mutex
	host     Host
}

func (r *rig) setHostFor(slot int, ln net.Listener) {
	a := ln.Addr().(*net.TCPAddr)
	k := slotKey(slot)
	r.settings[k+".host"] = a.IP.String()
	r.settings[k+".port"] = strconv.Itoa(a.Port)
}

// newRig starts one simulated terminal (slot 1) on loopback.
func newRig(t *testing.T, cfg sim.Config) *rig {
	t.Helper()
	r := &rig{t: t, kv: newKV(), settings: map[string]string{"password": "987654"}}
	r.addTerminal(1, cfg)
	r.tcp = newNetTCP(func(host string, port int) bool {
		for i := 1; i <= slots; i++ {
			tt := r.host.terminalAt(i)
			if tt.Configured() && tt.Host == host && tt.Port == port {
				return true
			}
		}
		return false
	})
	t.Cleanup(func() {
		r.tcp.mu.Lock()
		for _, c := range r.tcp.conns {
			c.Close()
		}
		r.tcp.mu.Unlock()
	})
	r.host = Host{
		KV: r.kv, TCP: r.tcp,
		Setting: func(k string) string { return r.settings[k] },
		Logf: func(f string, a ...any) {
			r.logMu.Lock()
			r.logs = append(r.logs, fmt.Sprintf(f, a...))
			r.logMu.Unlock()
		},
		Gate: 1500 * time.Millisecond, Margin: 600 * time.Millisecond,
	}
	return r
}

func (r *rig) addTerminal(slot int, cfg sim.Config) *sim.Terminal {
	if cfg.Password == "" {
		cfg.Password = "987654"
	}
	term := sim.New(cfg)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		r.t.Fatal(err)
	}
	go term.Serve(ln)
	r.t.Cleanup(func() { ln.Close() })
	r.terms[slot-1] = term
	r.setHostFor(slot, ln)
	return term
}

func (r *rig) attempts(slot int) []attempt {
	l, err := r.host.loadAttempts(slot)
	if err != nil {
		r.t.Fatal(err)
	}
	return l.List
}

type answer struct {
	Exit int
	F    map[string]any
	Raw  string
}

func (a answer) str(k string) string { s, _ := a.F[k].(string); return s }

func (r *rig) call(typ, id string, p map[string]any) answer {
	r.t.Helper()
	raw, _ := json.Marshal(map[string]any{"id": id, "type": typ, "payload": p})
	res := Handle(r.host, raw)
	a := answer{Exit: res.Exit, Raw: string(res.Body), F: map[string]any{}}
	if len(res.Body) > 0 {
		if err := json.Unmarshal(res.Body, &a.F); err != nil {
			r.t.Fatalf("answer is not JSON: %s", res.Body)
		}
	}
	return a
}

func (r *rig) authorize(id string, amount int64) answer {
	return r.call("payment.zvt.authorize", id, map[string]any{"amount": amount, "currency": "eur"})
}

func (r *rig) logText() string {
	r.logMu.Lock()
	defer r.logMu.Unlock()
	return strings.Join(r.logs, "\n")
}

func wantDecline(t *testing.T, a answer, code string) {
	t.Helper()
	if a.Exit == 0 || a.str("outcome") != "declined" || a.str("decline_code") != code {
		t.Fatalf("want declined %q, got exit %d %s", code, a.Exit, a.Raw)
	}
}

func wantApproved(t *testing.T, a answer) {
	t.Helper()
	if a.Exit != 0 || a.str("outcome") != "approved" {
		t.Fatalf("want approved, got exit %d %s", a.Exit, a.Raw)
	}
}

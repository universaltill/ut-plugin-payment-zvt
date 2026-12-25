//go:build wasip1

// The ZVT card terminal plugin as a WASI command (GOOS=wasip1 GOARCH=wasm).
// This is the only file with host imports: it wires the host's settings,
// storage, log and tcp functions to plugin.Host and runs one hook per event.
// All contract logic is in package plugin and is tested natively and against
// the real wazero host (harness/).
//
// Exit 0 = approved / read-only hook done; non-zero = declined, with the
// answer on stdout (an outcome_unknown answer also exits non-zero).
package main

import (
	"fmt"
	"io"
	"os"
	"time"
	"unsafe"

	"github.com/universaltill/ut-plugin-payment-zvt/plugin"
)

//go:wasmimport ut log_write
func logWrite(ptr, n uint32)

//go:wasmimport ut settings_get
func settingsGet(kPtr, kLen, dstPtr, dstCap uint32) int32

//go:wasmimport ut storage_get
func storageGet(kPtr, kLen, dstPtr, dstCap uint32) int32

//go:wasmimport ut storage_set
func storageSet(kPtr, kLen, vPtr, vLen uint32) int32

//go:wasmimport ut tcp_open
func tcpOpen(hPtr, hLen, port, timeoutMs uint32) int32

//go:wasmimport ut tcp_write
func tcpWrite(handle int32, ptr, n uint32) int32

//go:wasmimport ut tcp_read
func tcpRead(handle int32, dstPtr, dstCap, timeoutMs uint32) int32

//go:wasmimport ut tcp_close
func tcpClose(handle int32) int32

func ptrOf(b []byte) (uint32, uint32) {
	if len(b) == 0 {
		return 0, 0
	}
	return uint32(uintptr(unsafe.Pointer(&b[0]))), uint32(len(b))
}

// readGrow calls a host read (which fills dst and returns the FULL length of
// the value) with a 4 KiB buffer and, if the value is longer, once more with
// a buffer of exactly that length.
func readGrow(call func(dst []byte) int32) (string, int32) {
	buf := make([]byte, 4096)
	n := call(buf)
	if n < 0 {
		return "", n
	}
	if int(n) > len(buf) {
		buf = make([]byte, n)
		if n = call(buf); n < 0 {
			return "", n
		}
		if int(n) > len(buf) {
			return "", plugin.CodeInternal // it grew in between
		}
	}
	return string(buf[:n]), n
}

func setting(key string) string {
	kp, kl := ptrOf([]byte(key))
	v, _ := readGrow(func(dst []byte) int32 {
		dp, dc := ptrOf(dst)
		return settingsGet(kp, kl, dp, dc)
	})
	return v
}

type kv struct{}

func (kv) Get(key string) (string, error) {
	kp, kl := ptrOf([]byte(key))
	v, rc := readGrow(func(dst []byte) int32 {
		dp, dc := ptrOf(dst)
		return storageGet(kp, kl, dp, dc)
	})
	if rc < 0 && rc != plugin.CodeNotFound {
		return "", &plugin.HostError{Op: "storage_get", Code: rc}
	}
	return v, nil
}

func (kv) Put(key string, v []byte) error {
	kp, kl := ptrOf([]byte(key))
	vp, vl := ptrOf(v)
	if rc := storageSet(kp, kl, vp, vl); rc != 0 {
		return &plugin.HostError{Op: "storage_set", Code: rc}
	}
	return nil
}

type tcp struct{}

func ms(d time.Duration) uint32 {
	if d < time.Millisecond {
		return 1
	}
	return uint32(d / time.Millisecond)
}

func (tcp) Open(host string, port int, timeout time.Duration) (int32, error) {
	hp, hl := ptrOf([]byte(host))
	h := tcpOpen(hp, hl, uint32(port), ms(timeout))
	if h < 0 {
		return 0, &plugin.HostError{Op: "tcp_open", Code: h}
	}
	return h, nil
}

func (tcp) Write(h int32, p []byte) error {
	pp, pl := ptrOf(p)
	if n := tcpWrite(h, pp, pl); n < 0 || int(n) != len(p) {
		return &plugin.HostError{Op: "tcp_write", Code: n}
	}
	return nil
}

func (tcp) Read(h int32, buf []byte, timeout time.Duration) (int, error) {
	bp, bc := ptrOf(buf)
	n := tcpRead(h, bp, bc, ms(timeout))
	if n < 0 {
		return 0, &plugin.HostError{Op: "tcp_read", Code: n}
	}
	return int(n), nil
}

func (tcp) Close(h int32) { tcpClose(h) }

func main() {
	raw, _ := io.ReadAll(os.Stdin)
	host := plugin.Host{
		KV: kv{}, Setting: setting, TCP: tcp{}, Now: time.Now,
		Logf: func(format string, args ...any) {
			m := []byte(fmt.Sprintf(format, args...))
			p, n := ptrOf(m)
			logWrite(p, n)
		},
	}
	res := plugin.Handle(host, raw)
	if len(res.Body) > 0 {
		_, _ = os.Stdout.Write(append(res.Body, '\n'))
	}
	os.Exit(res.Exit)
}

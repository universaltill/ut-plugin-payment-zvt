// Package tcpconn adapts a net.Conn to zvt.Conn. It lives outside package zvt
// so the codec and client stay free of any net import.
package tcpconn

import (
	"errors"
	"net"
	"os"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

type conn struct{ c net.Conn }

// New wraps c.
func New(c net.Conn) zvt.Conn { return conn{c} }

func (w conn) Write(p []byte) error {
	_ = w.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := w.c.Write(p)
	return err
}

func (w conn) Read(buf []byte, timeout time.Duration) (int, error) {
	_ = w.c.SetReadDeadline(time.Now().Add(timeout))
	n, err := w.c.Read(buf)
	if err != nil && n == 0 && (errors.Is(err, os.ErrDeadlineExceeded)) {
		return 0, zvt.ErrTimeout
	}
	return n, err
}

func (w conn) Close() error { return w.c.Close() }

// Dial opens a TCP connection to addr (host:port) with a dial timeout.
func Dial(addr string, timeout time.Duration) (zvt.Conn, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	return New(c), nil
}

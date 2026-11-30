package plugin

import (
	"context"
	"errors"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

func openDecline(err error) string {
	var he *HostError
	if errors.As(err, &he) && he.Code == CodeDenied {
		return declineNotPermitted
	}
	return declineUnreachable
}

// connect opens t and registers (06 00). A failed registration closes the
// socket (the client marks it stale), then either declines (require
// registration on) or dials once more and goes on without it. decline is ""
// on success.
func (h Host) connect(ctx context.Context, t terminal, cfg zvt.Config) (handle int32, c *zvt.Client, decline string) {
	open := func() (int32, *zvt.Client, string) {
		hd, err := h.TCP.Open(t.Host, t.Port, dialTimeout)
		if err != nil {
			h.logf("zvt: %s open failed: %v", t.ReaderID(), err)
			return -1, nil, openDecline(err)
		}
		return hd, zvt.NewClient(handleConn{h, hd}, cfg), ""
	}
	hd, cl, dc := open()
	if dc != "" {
		return -1, nil, dc
	}
	if err := cl.Register(ctx, false); err != nil {
		h.logf("zvt: %s registration failed: %v", t.ReaderID(), err)
		h.TCP.Close(hd)
		var neg *zvt.NegativeError
		if !errors.Is(err, zvt.ErrNoAck) && !errors.As(err, &neg) {
			return -1, nil, declineUnreachable // the link itself failed: nothing was sent that could charge
		}
		if h.requireRegistration() {
			return -1, nil, declineRegistration
		}
		hd, cl, dc = open()
		if dc != "" {
			return -1, nil, dc
		}
	}
	return hd, cl, ""
}

func (h Host) config(cur uint16, pw string) zvt.Config {
	return zvt.Config{Password: pw, Currency: cur, Clock: clock{h}, T3: h.t3()}
}

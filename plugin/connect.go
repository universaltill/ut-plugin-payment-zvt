package plugin

import (
	"context"
	"errors"
	"time"

	"github.com/universaltill/ut-plugin-payment-zvt/zvt"
)

func openDecline(err error) string {
	var he *HostError
	switch {
	case errors.Is(err, errStorage):
		return declineStorage
	case errors.As(err, &he) && he.Code == CodeDenied:
		return declineNotPermitted
	}
	return declineUnreachable
}

// connect opens t and registers (06 00). printing reports that the terminal took
// over the setting to hand its receipts to the till. Nothing here can move money,
// so every decline means "not sent".
func (h Host) connect(ctx context.Context, t terminal, cfg zvt.Config, owner string, until time.Time) (handle int32, c *zvt.Client, printing bool, decline string) {
	hd, err := h.openLink(t, dialTimeout, owner, until)
	if err != nil {
		h.logf("zvt: %s open failed: %v", t.ReaderID(), err)
		return -1, nil, false, openDecline(err)
	}
	c = zvt.NewClient(handleConn{h, hd}, cfg)
	printing = h.printOnTill()
	err = c.Register(ctx, true, printing)
	if err == nil {
		return hd, c, printing, ""
	}
	h.logf("zvt: %s registration failed: %v", t.ReaderID(), err)
	var neg *zvt.NegativeError
	if errors.As(err, &neg) && !h.requireRegistration() {
		// Registration is optional (2.1). Whatever an earlier login set stays in
		// force, so receipt lines may still come: counted as printing.
		return hd, c, true, ""
	}
	h.closeHandle(hd)
	switch {
	case neg != nil:
		return -1, nil, false, declineRegistration
	case errors.Is(err, zvt.ErrNoAck), errors.Is(err, zvt.ErrTimeout):
		return -1, nil, false, declineNoReply
	}
	return -1, nil, false, declineUnreachable
}

func (h Host) config(cur uint16, pw string) zvt.Config {
	// The event's own deadline ends the wait, not T4 (180 s): a terminal that only
	// shows "insert card" for four minutes is not dead.
	return zvt.Config{Password: pw, Currency: cur, Clock: clock{h}, T3: h.t3(), T4: maxWait * time.Second}
}

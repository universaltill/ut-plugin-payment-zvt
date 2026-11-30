package zvt

// Resume attaches a new Client to a connection on which an earlier Client
// left an accepted payment unresolved (ErrOutcomeUnknown with Pending true).
// The wasm plugin needs this: every host event is a fresh module instance, so
// the Client of the event that was cut at the payment gate is gone while the
// host still holds the socket. The returned client is in the pending state;
// call Await to keep reading the terminal's answer.
//
// UNVERIFIED: bytes the host had already read from the socket when the first
// instance was cut are lost, so a resumed read may start mid-sequence. The
// decoder skips garbage and the terminal's 04 0F carries the decision data;
// if it was lost the result stays outcome_unknown.
func Resume(conn Conn, cfg Config) *Client {
	c := NewClient(conn, cfg)
	c.cur = &txn{kind: kindPayment, acked: true, t4: c.cfg.T4, skipBase: c.dec.Skipped()}
	return c
}

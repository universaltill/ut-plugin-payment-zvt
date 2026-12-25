package zvt

// Resume attaches a new Client to a connection on which an earlier Client left
// an accepted payment unresolved (ErrOutcomeUnknown with Pending true). The wasm
// plugin needs this: every host event is a fresh module instance, so the Client
// of the event that ended is gone while the host still holds the socket. prior
// is the 04 0F the earlier client had already read, nil if none. Call Await to
// go on reading.
//
// late: the connection was left unread longer than a terminal waits for an
// acknowledgement. An approval that was already waiting in it is then no proof:
// the terminal got no answer in time and must reverse (2.2.8), so it ends as
// ErrOutcomeUnknown unless the terminal sends the result again.
//
// Only a connection whose Client was Clean when it stopped may be resumed:
// otherwise the read would start in the middle of a message.
func Resume(conn Conn, cfg Config, prior *StatusInfo, late bool) *Client {
	c := NewClient(conn, cfg)
	c.cur = &txn{kind: kindPayment, acked: true, t4: c.cfg.T4, info: prior, skipBase: c.dec.Skipped(),
		approved: prior != nil && prior.HasResult && prior.ResultCode == 0}
	c.backlog = late
	return c
}

// NoStop makes Abort refuse for the running transaction, as after an
// acknowledged approval. For a resumed link whose stored approving 04 0F may
// have been acknowledged without that being saved.
func (c *Client) NoStop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil {
		c.cur.approved = true
	}
}

// Clean reports that no half message is left in the reader.
func (c *Client) Clean() bool { return len(c.queue) == 0 && c.dec.Pending() == 0 && c.dec.skip == 0 }

// Accepted reports that the terminal acknowledged the running command.
func (c *Client) Accepted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur != nil && c.cur.acked
}

// Pending04F returns the result the terminal already reported in a transaction
// that has not ended yet.
func (c *Client) Pending04F() *StatusInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur == nil {
		return nil
	}
	return c.cur.info
}

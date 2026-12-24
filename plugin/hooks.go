package plugin

// status answers payment.zvt.status (ut-docs payment contract, section A): what
// happened to this payment. "pending" is everything that is not certain.
func (h Host) status(ev event) Result {
	p := ev.Payload
	id := p.AuthorizeRequestID
	pending := func(progress, message string) Result {
		f := map[string]any{"outcome": "pending"}
		if progress != "" {
			f["progress"] = progress
		}
		if message != "" {
			f["terminal_message"] = message // a slug; core has no field for it yet
		}
		return result(f, exitOK)
	}
	if id == "" || (p.Kind != "" && p.Kind != "authorize") {
		return pending("", "")
	}
	a, found, complete, err := h.findAttempt(id)
	switch {
	case err != nil:
		return pending("", "")
	case !found:
		for i := 1; i <= slots; i++ { // taken, but not on file yet
			if l, on := h.running(i); on && (l.ID == id || l.ID == "?") {
				return pending(l.Phase, l.Text)
			}
		}
		if complete {
			return result(map[string]any{"outcome": "not_found"}, exitOK)
		}
		return pending("", "")
	case a.State != stateApproved:
		if l, on := h.running(a.Slot); on {
			if l.ID == id {
				return pending(l.Phase, l.Text) // the running call alone ends the payment
			}
			return pending("", "")
		}
	}
	gated := h
	if gated.Gate <= 0 {
		gated.Gate = hookGate
	}
	end, ctx := gated.times(0)
	e := h.goOnSale(ctx, end, a, "")
	switch {
	case e.kind == endPaid && p.Amount != 0 && p.Amount != a.Amount:
		return pending("", "")
	case e.kind == endPaid:
		f := e.card.fields(a.Amount, p.Currency)
		addReceipts(f, e.receipts)
		return result(f, exitOK)
	case e.kind == endRefused:
		out := "declined"
		switch e.code {
		case declineCancelled, declineCancelledByTill, declineTimeout:
			out = "cancelled"
		}
		return result(map[string]any{"outcome": out, "decline_code": e.code}, exitOK)
	}
	return pending("", "")
}

// cancel answers payment.zvt.cancel. It only asks: the running authorize sees
// the request within a second and sends 06 B0 itself. A payment nobody is
// reading is read here, so that the customer cannot pay it afterwards.
func (h Host) cancel(ev event) Result {
	ok := result(map[string]any{"ok": true}, exitOK)
	id := ev.Payload.AuthorizeRequestID
	if id == "" {
		return ok
	}
	a, found, _, err := h.findAttempt(id)
	if err != nil {
		return result(map[string]any{"ok": false, "error": "not_available"}, exitDeclined)
	}
	if found && a.State != statePending {
		return ok // over, or no link left to ask on
	}
	slot := a.Slot
	if !found {
		// Not on file yet: the call may still be connecting.
		t, dc := h.pickTerminal(ev.Payload.ReaderID)
		if dc != "" {
			return ok
		}
		slot = t.Slot
	}
	if err := h.put(cancelKey(slot), cancelRec{ID: id}); err != nil {
		h.logf("zvt: the cancel was not saved: %v", err)
		return result(map[string]any{"ok": false, "error": "not_available"}, exitDeclined)
	}
	if _, busy := h.running(slot); !found || busy {
		return ok
	}
	gated := h
	if gated.Gate <= 0 {
		gated.Gate = hookGate
	}
	end, ctx := gated.times(0)
	h.goOnSale(ctx, end, a, "")
	return ok
}

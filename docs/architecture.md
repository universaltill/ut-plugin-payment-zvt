# Architecture

```
till (universal-till)                      plugin.wasm (wasm/main.go)                 card terminal
  payment.zvt.authorize ──stdin JSON──►   plugin.Handle ──► zvt.Client ──tcp_*──►  ZVT over plain TCP
        ◄── stdout JSON + exit code ──    state in plugin storage (fixed keys)     (or sim/ in tests)
```

- `zvt/`: APDU framing, BCD, bitmaps, TLV, command builders, decoders, `Client` over an injected `Conn` and `Clock`. No `net` import.
  The decoder keeps the last four PAN digits at most.
- `plugin/`: the payment contract. Untagged, so `go test` covers it. It talks to the outside through `plugin.Host`
  (settings, storage, `tcp_*`, clock, log). `wasm/main.go` binds those to the host functions; tests bind fakes and the real host (`harness/`).
- `sim/`: independent terminal implementation (does not import `zvt/`), scripted outcomes, used by every test as the terminal.

## One runner for everything that moves money (`plugin/run.go`)

A payment, a refund leg and a reversal all go through `start`, `goOn`, `finish`, `settle`:

1. Take the **lease** of the terminal. One event at a time uses it; a second one is told `terminal_busy` and sends nothing. The lease ends by itself.
2. Connect and register. Nothing sent so far can move money, so every failure is a plain "not sent".
3. Put the command on file **and read it back**. If that fails nothing is sent.
4. Send. Acknowledge every terminal message. A `04 0F` is stored before it is acknowledged, because the acknowledgement makes the payment final.
5. The end is one of four: paid, refused, not sent, **unknown**. Unknown is the default of the type; nothing falls into "refused" by accident.

Unknown is not the end:

- The link still works and the terminal is still busy with the customer: the socket stays open, with its owner on file. The next call with the same id reads on.
- The link is gone: the next call asks the terminal for its last transaction and `judge` compares. See the table in `zvt-spec-notes.md`. If that proves
  nothing, the answer stays `outcome_unknown` and carries `terminal_last` for a manager; the log has it too.
- A command that is on file is **never sent again**, and no refusal on a repeat (busy, wrong password, address changed) is reported as an answer about the money.

A handle number alone is not trusted: the host counts from 0 again after a reload. `handle.<n>` names the owner, and a socket is only read or closed by it.
Sockets of an event the host stopped are closed by the next one.

## Wait, cancel, status

- The manifest asks for `authorize_wait_seconds` 285. The till sends back the value it allows (30 to 300 s); without one the plugin assumes 30 s. It stops
  reading 5 s before that. In a wait of a minute or more it sends `06 B0` 12 s earlier and says `reader_timeout` only when the terminal confirms.
- `.cancel` writes the request id to `cancel.<slot>`. The running call sees it within a second, sends `06 B0` itself (again every 10 s) and keeps reading. A payment
  nobody reads any more is stopped by the cancel call itself, so the customer cannot pay it later. Approved anyway: it is reported as approved.
- `.status` only looks while a payment runs (`not_on_machine`, `on_machine`, `cancelling`). Otherwise it does what a repeated authorize does. `not_found` is
  only said when no older record was ever dropped.

## Reversal and refund

Both need a usable `zvt1` reference in `original_payments`; without one: `unknown_original_payment`, never a guess by amount or time.
Reversal (`06 30`) addresses a receipt number, so it only runs for a payment of today and only on the terminal whose id is in the reference
(the reader id from core is cross-checked with the id learned from earlier approvals). Refund (`06 31`) has no link to an original payment,
so it is sent to the terminal that took the payment and the amount is checked against the leg. A terminal id remembered from an approval is trusted only while the
terminal address is unchanged. Per-leg `refund_amount` from core is honoured; several legs without an allocation are refused. The answer codes are those of the
till's payment contract (ut-docs PR 8775): `refund_denied`, `refund_partial` (one leg paid, another not), `refund_not_sent`, `refund_storage_error`, `outcome_unknown`.

`transaction_ref` = `zvt1:<terminal id>:<yyyymmdd>:<trace>:<receipt>`. The 4-digit receipt number wraps, so the date and trace are part of it.

## End-of-day (`plugin/eod.go`)

`payment.zvt.eod` with a `close_id` sends `06 50` to every set up terminal and returns one row for each: total, receipt range, totals by card group and whether they add
up. One close id cuts a terminal once: a repeat returns the stored totals, and a cut whose answer was lost stays `unknown`. A terminal that fails never
fails the call. **The till has no hook for this yet, so the manifest does not declare it and nothing calls it.** The shape is a proposal (ut-docs#1011).

## Storage (fixed keys, never one per sale)

`plugin/state.go` lists them. Payments: 40 per terminal, approved ones make room first, an open one only after 24 hours. Refunds: 40 in each of 8 keys, an open one
is never dropped. If there is no room, nothing is sent. Records of 0.1.x are still read. No card data is stored: the reference, last four digits, terminal id, trace, and, with
"print card slips on the till", the lines of the last slip with card numbers masked. The password is a secret setting and is never logged or stored by the plugin.

## Host work still missing

| Seam | Why |
|---|---|
| day close | a hook such as `payment.<key>.eod` with its own deadline (a cut can take minutes), a place in the day close for the rows, print and archive |
| refund wait | a refund needs the customer's card, but `.refund` ends at 30 s. The plugin parks it and reads on at the next try |
| terminal message | `.status` answers `terminal_message` (a slug); core shows only its three progress words |
| merchant slip | `merchant_receipt_text` has no field in the contract; core prints `receipt_text` only |
| satellite refusal | the plugin must never run on a satellite till (ADR-0086, ADR-0237 slice-1 condition) |
| discovery | a host-side probe limited to the shop's subnet for "Find terminals" (owner's decision, ADR-0237 section 4) |
| closed refunds | a manager's "Mark as handled" does not reach the plugin, so an open refund stays on file |

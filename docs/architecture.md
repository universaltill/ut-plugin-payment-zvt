# Architecture

```
till (universal-till)                      plugin.wasm (wasm/main.go)                 card terminal
  payment.zvt.authorize ──stdin JSON──►   plugin.Handle ──► zvt.Client ──tcp_*──►  ZVT over plain TCP
        ◄── stdout JSON + exit code ──    state in plugin storage (3 keys)         (or sim/ in tests)
```

- `zvt/`: APDU framing, BCD, bitmaps, TLV, command builders, decoders, `Client` over an injected `Conn` and `Clock`. No `net` import.
  The decoder keeps the last four PAN digits at most.
- `plugin/`: the payment contract. Untagged, so `go test` covers it. It talks to the outside through `plugin.Host`
  (settings, storage, `tcp_*`, clock, log). `wasm/main.go` binds those to the host functions; tests bind fakes and the real host (`harness/`).
- `sim/`: independent terminal implementation (does not import `zvt/`), scripted outcomes, used by every test as the terminal.

## Authorize

1. Validate: amount 1..999999999999 minor units, a configured terminal with a valid address, currency, password (six digits).
   Any failure declines before a connection is made.
2. Same request id seen before: approved attempt returns the stored answer; a pending attempt is **resumed**; an unknown one answers `outcome_unknown` again.
3. Close any stale handle of that terminal (one live handle per terminal; the host allows 4), `tcp_open`, register `06 00` (failure declines when "require terminal login" is on, otherwise redial and go on).
4. Store the attempt as `pending`, then send `06 01` (amount, currency, `1F1F` last-receipt mirror, empty when unknown).
5. Acknowledge every terminal message (`80 00 00`); read until `04 0F` and `06 0F`.
6. The host cuts a TCP plugin's payment event at 30 s. The plugin stops reading at 25 s, keeps the socket open in the host's handle registry, leaves the attempt `pending` and answers `outcome_unknown`. The next event with the same id builds `zvt.Resume` on the stored handle and reads on.

`outcome_unknown` is also the answer when `80 00` arrived but `04 0F` did not, when the approved amount differs from the requested amount,
and when no `transaction_ref` can be built. It is printed as `decline_code: outcome_unknown` with a non-zero exit, which core reads as "may have been charged".

`transaction_ref` = `zvt1:<terminal id>:<yyyymmdd>:<trace>:<receipt>`. The 4-digit receipt number wraps, so the date and trace are part of it.

Resume rules: a retry is answered from the stored record before any setting is read; it resumes on the attempt's own terminal only, and only
within 4 minutes (the host restarts handle numbers at 0 after a reload or restart, so an older number may name another payment's socket; such
an attempt is marked unknown and its handle is never closed). A link that dies after `06 01` was written and before `80 00` is
`outcome_unknown`; only a connection that never opened (or a clean T3 silence) is a plain decline. Records are bounded to 8: a retry after 8 newer
records is a new attempt (accepted trade-off).

## Reversal and refund

Both need a usable `zvt1` reference in `original_payments`; without one: `unknown_original_payment`, never a guess by amount or time.
Reversal (`06 30`) addresses a receipt number, so it only runs for a payment of today and only on the terminal whose id is in the reference
(the reader id from core is cross-checked with the id learned from earlier approvals). Refund (`06 31`) has no link to an original payment,
so it is sent to the terminal that took the payment and the amount is checked against the leg. A terminal id remembered from an approval is trusted only while the terminal address is unchanged. A record is written before sending; a retry
after a lost reply, or no acknowledgement at all, declines `refund_outcome_unknown` and is never sent twice. Per-leg `refund_amount` from core is honoured; several legs
without an allocation are refused. If an earlier leg paid out and a later one fails, the answer is `refund_outcome_unknown`, not a decline.

## Storage (fixed keys, never one per sale)

`attempts` (last 8), `refunds` (last 8), `last_receipt_sync` (per terminal: last receipt, terminal id, cached readers probe). A 2,000-sale test keeps it at 3 keys.
No card data is stored: the reference, last four digits, terminal id and trace only. The password is a secret setting and is never logged or stored by the plugin.

## Host work this version needs (follow-up cards, none done here)

| Seam | Why |
|---|---|
| 5.0 satellite refusal | the plugin must never run on a satellite till (ADR-0086, ADR-0233 slice-1 condition) |
| 5.1 terminal gate | the 30 s gate cuts a customer who is still typing a PIN; **precondition of any use with a real customer** |
| 5.2 status / abort | cancel from the till, and resolve an unknown outcome without a retry |
| 5.3 progress channel | "Enter PIN on the terminal" text for the cashier |
| 5.4 tip capability | a tip model for terminals that support it |
| 5.5 end-of-day in day close | `.eod` handler, deadline class; the codec, simulator and dev tool exist already |
| discovery primitive | host-side subnet-limited probe for "Find terminals" (owner accept needed) |
| reader registry add flow | how a terminal (`terminal1`, `terminal2`) is registered as a reader in the till is not confirmed |
| `receipt_on_terminal` | a setting that changes behaviour needs ECR printing (`06 D1`) first; not shipped |

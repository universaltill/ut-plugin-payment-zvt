# ut-plugin-payment-zvt

ZVT card-terminal plugin for [Universal Till](https://universaltill.com) (type `payment`, id `com.universaltill.payment-zvt`).
The till sends the amount to a card terminal on the shop network and the customer pays on the terminal.

> **Simulator-verified only. Not tested against a real terminal.** No certification, approval or compliance claim is made
> (not for any country, scheme, acquirer or terminal vendor). Germany is not live. Do not use with real
> customers until the owner test sheet has evidence from a real terminal.

## What it does

- `payment.zvt.authorize`: sale on the terminal, with up to 285 s for the customer (till v0.45.1 or later; 30 s before). The answer carries `transaction_ref`, the last four card digits, the terminal id, the trace, a tip added on the terminal and, if switched on, the customer's slip.
- `payment.zvt.cancel` and `payment.zvt.status`: stop a payment from the till, and find out what became of one.
- `payment.zvt.refund`: reversal (`reversal: true`, same day only), cancellation of a whole payment of today (`void: true`, not declared in the manifest yet) and refund, per leg, back to the terminal that took the payment.
- `payment.zvt.readers`: state of the (up to two) terminals for the till's picker: ready, busy, offline, needs setup.
- `payment.zvt.requested`: no-op (the till already holds the reference).
- A payment or refund without a clear end is `outcome_unknown`: never a decline, never an approval. The same request is not sent again while its result is open; a repeat reads on, or asks the terminal for its last transaction.

Built, but nothing calls it yet: the terminal's end-of-day with totals by card (`payment.zvt.eod`, not in the manifest). A payment or refund whose end was lost stays "not confirmed" until a manager checks the terminal; the plugin does not
ask the terminal (no setting can switch that on until the real-terminal test is done). Needs till v0.45.1 or later. Not in this version: terminal search,
partial approval, pre-authorisation. See `docs/architecture.md` for the host work these need.

`payment.zvt.readers` with op `release` frees a terminal whose reservation was left behind. The till must offer it to a manager
only. It is refused (`busy`, `terminal_busy`) while a running payment still renews the reservation: freeing that would let the next sale close
the running payment's socket.

## Permissions and what each exposes

| Permission | Why |
|---|---|
| `events:receive` | the payment events |
| `pos.tender` | take part in a tender |
| `storage` | a fixed set of small keys: recent payments and refunds, who uses a terminal, its id and last totals |
| `tcp:@setting:terminal1.host:terminal1.port` and `...terminal2...` | one connection to each saved terminal address and nothing else |

Never `tcp:*`, `net:*` or `http:lan`. An empty address grants nothing. The addresses are settings, so whoever may edit them
(managers) moves the grant. The plugin accepts only private (RFC 1918, fc00::/7) and loopback IP addresses, no names.
Details and the LAN exposure statement: `docs/security.md`.

## Settings

Terminal address, port (default 20007) and name for up to two terminals, the terminal password (secret), reply wait, currency and
"require terminal login", and "print card slips on the till". See `docs/settings.md`.

## Test without a terminal

```
go run ./cmd/zvt-sim serve -v &                      # terminal simulator on 127.0.0.1:20007
go run ./cmd/zvt-sim client authorise -amount 2000   # approved
go run ./cmd/zvt-sim client authorise -amount 1013   # declined (amount ending .13)
go run ./cmd/zvt-sim client eod                      # per-brand end-of-day report
go run ./cmd/zvt-sim script -mode no-ack -hold 10s    # never acknowledge the approval (real-terminal test 1)
```

Amount rule (when `-outcome` is empty): `.13` declined, `.99` timeout, `.98` offline, `.97` abort, `.96` lost-status,
`.95` partial, `.55` tip, `.77` slow, anything else approved. To run the till against it, see `docs/simulator.md`.

## Decline codes

`outcome_unknown`, `declined`, `cancelled`, `cancelled_on_terminal`, `reader_timeout`, `payment_failed`, `terminal_busy`, `printer_not_ready`,
`terminal_unreachable`, `no_reply`, `registration_failed`, `no_reader`, `invalid_reader`, `invalid_password`, `not_permitted`, `invalid_amount`,
`currency_mismatch`, `currency_unsupported`, `storage_error`, `no_time_left`; for refunds also `refund_denied`, `refund_partial`, `refund_not_sent`,
`refund_storage_error`, `unknown_original_payment`, `invalid_refund_amount`. Each has an English cashier string in
`locales/en.json`; terminal text never reaches the cashier. `docs/troubleshooting.md` says what to do for each.

## Build, test, package

```
go vet ./... && gofmt -l . && go test ./... -race
GOOS=wasip1 GOARCH=wasm go vet ./wasm
scripts/build.sh && scripts/validate.sh && scripts/guard-plugin-i18n.sh && scripts/package.sh
cd harness && go test ./... -count=1        # real wazero host + simulator; needs ../../universal-till checked out
```

`harness/` runs the built `plugin.wasm` inside universal-till's real `WasmRuntime` (read-only use; universal-till is not modified):
real manifest parser, permission grants, setting-bound tcp grant, `tcp_*` host functions, the payment deadline. `-short` skips the slow
ones.

Layout: `zvt/` codec + client (no `net`), `plugin/` contract logic, `wasm/` the only file with host imports, `sim/` terminal
simulator, `cmd/zvt-sim` dev tool, `harness/` host tests. Spec notes and the UNVERIFIED list: `docs/zvt-spec-notes.md`.

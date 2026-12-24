# ut-plugin-payment-zvt

ZVT card-terminal plugin for [Universal Till](https://universaltill.com) (type `payment`, id `com.universaltill.payment-zvt`).
The till sends the amount to a card terminal on the shop network and the customer pays on the terminal.

> **Simulator-verified only. Not tested against a real terminal.** No certification, approval or compliance claim is made
> (not for any country, scheme, acquirer or terminal vendor). Germany is not live. Do not use with real customers until the
> terminal gate (host card 5.1, see `docs/architecture.md`) exists and the owner test sheet has real evidence.

## What it does

- `payment.zvt.authorize`: sale on the terminal. The answer carries `transaction_ref`, the last four card digits, the terminal id and the trace.
- `payment.zvt.refund`: reversal (`reversal: true`, same day only) and refund, per leg, back to the terminal that took the payment.
- `payment.zvt.readers`: state of the (up to two) terminals for the till's picker: ready, busy, offline, needs setup.
- `payment.zvt.requested`: no-op (the till already holds the reference).
- A payment whose result was not seen is `outcome_unknown`: never a decline, never an approval. A retry with the same request id resumes the same terminal connection, it never charges twice.

Not in this version: terminal search, cancel from the till, progress text, tips, partial approval, end-of-day from the till, receipts printed by the till, pre-authorisation. See `docs/architecture.md` for the host work these need.

## Permissions and what each exposes

| Permission | Why |
|---|---|
| `events:receive` | the payment events |
| `pos.tender` | take part in a tender |
| `storage` | three small keys: recent attempts, recent refunds, last receipt/terminal id per terminal |
| `tcp:@setting:terminal1.host:terminal1.port` and `...terminal2...` | one connection to each saved terminal address and nothing else |

Never `tcp:*`, `net:*` or `http:lan`. An empty address grants nothing. The addresses are settings, so whoever may edit them
(managers) moves the grant. The plugin accepts only private (RFC 1918, fc00::/7) and loopback IP addresses, no names.
Details and the LAN exposure statement: `docs/security.md`.

## Settings

Terminal address, port (default 20007) and name for up to two terminals, the terminal password (secret), reply wait, currency and
"require terminal login". See `docs/settings.md`.

## Test without a terminal

```
go run ./cmd/zvt-sim serve -v &                      # terminal simulator on 127.0.0.1:20007
go run ./cmd/zvt-sim client authorise -amount 2000   # approved
go run ./cmd/zvt-sim client authorise -amount 1013   # declined (amount ending .13)
go run ./cmd/zvt-sim client eod                      # per-brand end-of-day report
```

Amount rule (when `-outcome` is empty): `.13` declined, `.99` timeout, `.98` offline, `.97` abort, `.96` lost-status,
`.95` partial, `.55` tip, `.77` slow, anything else approved. To run the till against it, see `docs/simulator.md`.

## Decline codes

`outcome_unknown`, `refund_outcome_unknown`, `refund_not_sent`, `invalid_reader`, `not_configured`, `invalid_amount`, `invalid_password`,
`currency_mismatch`, `currency_unsupported`, `unknown_original_payment`, `invalid_refund_amount`, `terminal_unreachable`, `no_reply`,
`not_permitted`, `registration_failed`, `terminal_busy`, `cancelled_on_terminal`, `declined`. Each has an English cashier string in
`locales/en.json`; terminal text never reaches the cashier. `docs/troubleshooting.md` says what to do for each.

## Build, test, package

```
go vet ./... && gofmt -l . && go test ./... -race
GOOS=wasip1 GOARCH=wasm go vet ./wasm
scripts/build.sh && scripts/validate.sh && scripts/guard-plugin-i18n.sh && scripts/package.sh
cd harness && go test ./... -count=1        # real wazero host + simulator; needs ../../universal-till checked out
```

`harness/` runs the built `plugin.wasm` inside universal-till's real `WasmRuntime` (read-only use; universal-till is not modified):
real manifest parser, permission grants, setting-bound tcp grant, `tcp_*` host functions, the 30 s payment gate. `-short` skips the two
~30 s gate tests.

Layout: `zvt/` codec + client (no `net`), `plugin/` contract logic, `wasm/` the only file with host imports, `sim/` terminal
simulator, `cmd/zvt-sim` dev tool, `harness/` host tests. Spec notes and the UNVERIFIED list: `docs/zvt-spec-notes.md`.

# Simulator (dev tool)

`sim/` is a ZVT terminal written independently from `zvt/`. `cmd/zvt-sim` is native only and never part of `plugin.wasm`
(`scripts/validate.sh` checks the module's imports). It uses published scheme test numbers only (`4111111111111111`).

```
go run ./cmd/zvt-sim serve -h                 # flags: -addr (default 127.0.0.1:20007), -outcome, -password, -honour-abort, -v
go run ./cmd/zvt-sim serve -v                 # prints every decoded APDU
go run ./cmd/zvt-sim client status|authorise|reversal|refund|eod
```

Run the till against it: start `zvt-sim serve` on the till's machine, set `terminal1.host` to `127.0.0.1` and port `20007`, set the
password to the simulator's (`123456` by default, or `-password`; the simulator's terminal id is `12345678`). Loopback is accepted by the plugin for this purpose. Pick the outcome
with the sale amount (`.13` declined, `.99` silent after acknowledgement, `.96` result lost, `.77` slow with status messages, ...).

Passing against the simulator proves nothing about a real terminal. Its behaviours for abort, reversal after end-of-day, brand names and
error codes are our own guesses and are labelled UNVERIFIED in `docs/zvt-spec-notes.md`.

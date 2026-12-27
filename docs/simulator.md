# Simulator (dev tool)

`sim/` is a ZVT terminal written independently from `zvt/`. `cmd/zvt-sim` is native only and never part of `plugin.wasm`
(`scripts/validate.sh` checks the module's imports). It uses published scheme test numbers only (`4111111111111111`).

```
go run ./cmd/zvt-sim serve -h                 # flags: -addr (default 127.0.0.1:20007), -outcome, -refund-outcome, -password, -honour-abort, -delay, -auto-reverse, -v
go run ./cmd/zvt-sim serve -v                 # prints every decoded APDU
go run ./cmd/zvt-sim client status|authorise|reversal|refund|last|totals|eod [-print]
```

Run the till against it: start `zvt-sim serve` on the till's machine, set `terminal1.host` to `127.0.0.1` and port `20007`, set the
password to the simulator's (`123456` by default, or `-password`; the simulator's terminal id is `12345678`). Loopback is accepted by the plugin for this purpose. Pick the outcome
with the sale amount (`.13` declined, `.99` silent after acknowledgement, `.96` result lost, `.77` slow with status messages, ...).

Passing against the simulator proves nothing about a real terminal. It follows PA00P015 13.14: it waits for every acknowledgement,
sends lines and totals in the published layout and can fail in each phase (`no-ack`, `lost-status`, `lost-completion`, `abort-after-status`, `wrong-pin`, `busy`,
`paper-out`, `locked`). Where the spec leaves a choice, real terminals may differ: `docs/zvt-spec-notes.md`.

## Replay rows of three public simulators

`harness/replay_test.go` and `harness/simrows_test.go` replay the frames and message order of three public ZVT simulators (Portalum.Zvt,
kotlin-zvt-library's panda simulator, minlux/zvt; licences and commits in `harness/THIRD_PARTY_NOTICES.md`) against the built plugin in the
till's real runtime, one row per case of `real-terminal-test-plan.md`. They are behind the build tag `zvtrows` because several rows wait out a
full card wait (280 s):

```
cd harness && go test -tags zvtrows -run TestRow -timeout 30m ./...
```

Each row is written to `ROWS.log` in `$ZVT_SIM_LOGDIR` (default: the system temp folder, `zvt-sim-rows`).

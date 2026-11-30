# ut-plugin-payment-zvt: notes

ZVT card-terminal plugin for Universal Till (type `payment`, id `com.universaltill.payment-zvt`, ADR-0002/0009).
Design: ut-docs ADR-0233, ut-docs#515. Spec: docs/zvt-spec-notes.md (public VdTH PA00P015 13.09 / PA00P016 04; 13.14 unread).
Terminal behaviour is **simulator-verified only**: nothing here has been run against a real terminal, and no certification
or compliance claim may be made (Germany is not live).

## Layout

- `zvt/` codec + client. No `net` import (CI checks `go list -deps ./zvt`), no cgo. `Conn` + `Clock` are injected. `zvt.Resume` re-attaches a new Client to a handle left pending by an earlier event.
  `zvt/tcpconn` is the only place net.Conn is wrapped (native tools and tests).
- `plugin/` payment contract (authorize, refund + reversal, readers, requested no-op). Untagged; talks to the outside only through `plugin.Host` (settings, KV, `tcp_*`, clock, log).
- `wasm/main.go` (`//go:build wasip1`) is the ONLY file with host imports. `scripts/validate.sh` asserts the module imports only `ut.{log_write,settings_get,storage_get,storage_set,tcp_open,tcp_write,tcp_read,tcp_close}` + WASI; CI checks it imports no `net`.
- `sim/` terminal simulator. Written independently of `zvt/` (does NOT import it). Tie-in is golden byte vectors in tests only.
- `cmd/zvt-sim` `serve` / `client` dev tool. Not shipped in the wasm artifact.
- `harness/` separate module: runs the built wasm in universal-till's REAL `WasmRuntime` (read-only via replace; module path sits under `github.com/universaltill/universal-till/` only so Go allows its `internal/` imports). Run locally before a push, not in CI (needs the universal-till checkout). Never modify universal-till from here.
- `manifest.json`, `locales/en.json` (English only; de/tr by Weblate, ADR-0160), `scripts/` build, validate, package, version-bump guard, i18n guard.
- Docs: `docs/architecture.md`, `settings.md`, `simulator.md`, `troubleshooting.md`, `security.md`, `zvt-spec-notes.md`.

## Rules

- Amounts are int64 minor units, 6-byte BCD, no float. Invalid amounts fail before any byte is written.
- `outcome_unknown` is never a decline and never an approve: 80 00 without 04 0F, T4 expiry, EOF after ack, gate expiry.
- PAN never leaves the decoder (last4 only). Tests grep results for the simulator's test PAN. Public repo: RFC 5737 / test PANs only.
- Anything not confirmed by the public notes is marked `UNVERIFIED` in a comment and listed in docs/zvt-spec-notes.md.
- No fee, no commission, no compliance wording (ADR-0016 D1, ADR-0040).
- Setting keys use dots (`terminal1.host`); the host takes keys as opaque strings (checked 2026-11-30). The `tcp:@setting` grants name them.
- Plugin accepts only private/loopback IP literals (no names); invalid address declines `invalid_reader` before any connect.
- Storage is three fixed keys (`attempts`, `refunds`, `last_receipt_sync`), never a key per sale.
- A resumed or unknown attempt never sends a second `06 01`; a refund record in `sending` never sends again.
- Tests: `go vet ./... && go test ./... -race`, gofmt, `GOOS=wasip1 GOARCH=wasm go vet ./wasm`, `scripts/build.sh && scripts/validate.sh`, `cd harness && go test ./...`. Protocol timeouts are tested with the fake clock (zvt/client_fake_test.go); tests that need a real loopback socket use sub-second scripted delays only.
- Never push to main; PR + merge by the pipeline. Commits authored by the developer; AI only as Co-Authored-By.

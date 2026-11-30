# ut-plugin-payment-zvt: notes

ZVT card-terminal plugin for Universal Till (type `payment`, id `com.universaltill.payment-zvt`, ADR-0002/0009).
Design: ut-docs ADR-0233, ut-docs#515. Spec: docs/zvt-spec-notes.md (public VdTH PA00P015 13.09 / PA00P016 04; 13.14 unread).
Terminal behaviour is **simulator-verified only**: nothing here has been run against a real terminal, and no certification
or compliance claim may be made (Germany is not live).

## Layout (part A, this PR)

- `zvt/` codec + client. No `net` import (CI checks `go list -deps ./zvt`), no cgo. `Conn` + `Clock` are injected.
  `zvt/tcpconn` is the only place net.Conn is wrapped (native tools and tests); the wasip1 seam comes in part B.
- `sim/` terminal simulator. Written independently of `zvt/` (does NOT import it). Tie-in is golden byte vectors in tests only.
- `cmd/zvt-sim` `serve` / `client` dev tool. Not shipped in the wasm artifact.
- Part B (not here yet): `plugin/` contract logic, `wasm_main.go`, manifest, locales, scripts/validate+package, release workflow.

## Rules

- Amounts are int64 minor units, 6-byte BCD, no float. Invalid amounts fail before any byte is written.
- `outcome_unknown` is never a decline and never an approve: 80 00 without 04 0F, T4 expiry, EOF after ack, gate expiry.
- PAN never leaves the decoder (last4 only). Tests grep results for the simulator's test PAN. Public repo: RFC 5737 / test PANs only.
- Anything not confirmed by the public notes is marked `UNVERIFIED` in a comment and listed in docs/zvt-spec-notes.md.
- No fee, no commission, no compliance wording (ADR-0016 D1, ADR-0040).
- Tests: `go vet ./... && go test ./... -race`, gofmt. Protocol timeouts are tested with the fake clock (zvt/client_fake_test.go); tests that need a real loopback socket use sub-second scripted delays only.
- Never push to main; PR + merge by the pipeline. Commits authored by the developer; AI only as Co-Authored-By.

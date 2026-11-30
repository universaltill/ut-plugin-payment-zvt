# ut-plugin-payment-zvt

ZVT card-terminal plugin for [Universal Till](https://universaltill.com): the till talks the ECR side of the ZVT protocol
to a card terminal on the shop LAN. Status: **part A (protocol client + simulator)**; the WASM plugin packaging, manifest and
settings follow in part B. **Simulator-verified only; not tested against a real terminal.** No certification or compliance claim.

## Test without a terminal

```
go run ./cmd/zvt-sim serve -v &                      # terminal simulator on 127.0.0.1:20007
go run ./cmd/zvt-sim client authorise -amount 2000   # approved
go run ./cmd/zvt-sim client authorise -amount 1013   # declined (amount ending .13)
go run ./cmd/zvt-sim client eod                      # per-brand end-of-day report
```

Amount rule (when `-outcome` is empty): `.13` declined, `.99` timeout, `.98` offline, `.97` abort, `.96` lost-status,
`.95` partial, `.55` tip, `.77` slow, anything else approved. `zvt-sim serve -h` lists the explicit outcomes.

## Security note

ZVT over TCP is plain and unauthenticated; anyone on the shop LAN can talk to the terminal, and the registration password is sent in
clear. Segment the terminal network. The codec keeps only the last four PAN digits. See `docs/zvt-spec-notes.md`.

## Develop

`go vet ./... && go test ./... -race`. Spec sources and the UNVERIFIED list: `docs/zvt-spec-notes.md`.

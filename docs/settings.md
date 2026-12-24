# Settings

All settings have scope `register` (per till) and are edited by a manager on the settings page rendered from the manifest.
Keys use dots (`terminal1.host`): the host treats a setting key as an opaque string everywhere (`settings_get`, the settings table,
the `tcp:@setting:<hostKey>:<portKey>` grant, which splits only on `:`), checked in universal-till 2026-11-30.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `terminal1.host` / `terminal2.host` | text | empty | IP address of the terminal. Private (10/8, 172.16/12, 192.168/16, fc00::/7) or loopback only. No names, schemes, ports, paths. Empty = no terminal. |
| `terminal1.port` / `terminal2.port` | number 1..65535 | 20007 | Port the terminal listens on. |
| `terminal1.label` / `terminal2.label` | text | empty | Name for the picker. |
| `password` | secret | empty | ECR password. Empty uses `000000` (UNVERIFIED). Six digits. Never logged, never in plugin storage. |
| `t3_seconds` | number 2..20 | 5 | Wait for the terminal's acknowledgement. Not the customer's time at the terminal. |
| `currency` | choice | auto | `auto` follows the sale. A manual choice must equal the sale's currency or the payment is declined. |
| `require_registration` | bool | off | On: decline if the terminal does not accept login `06 00`. |
| `settle_by_last_transaction` | bool | off | On: a payment or refund whose end was lost is decided from the terminal's last transaction, 8 s or more after the till last wrote to it. Off: it stays "not confirmed" until a manager checks the terminal. Leave it off until test 1 of `real-terminal-test-plan.md` passed on that terminal model. |
| `print_on_till` | bool | off | On: the terminal hands its card slips to the till (`06 D1`). The customer's slip is printed on the till receipt; the merchant's slip is not printed anywhere yet. The terminal keeps this mode until the next login. |

- Terminal 2 may not repeat terminal 1's address (it is then `needs_setup`).
- Changing an address while a payment is unresolved moves the grant: the host refuses the old connection on its next call and the payment stays `outcome_unknown`.
- A tip the customer adds on the terminal is reported as a tip. Not shipped: a tip asked by the till, partial approval.
- How long a payment may take is the till's setting (card wait), not one of this plugin.
- The second terminal is not collapsed or tabbed on the page (UX 1 asked for it; not verified that the form can).

A terminal left reserved by a stopped event is free again after 20 s. The plugin also frees it on `payment.zvt.readers` with
`{"op":"release","readers":["terminal1"]}`; the till has no button for that yet.

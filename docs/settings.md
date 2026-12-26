# Settings

All settings have scope `register` (per till) and are edited by a manager on the settings page rendered from the manifest.
Keys use dots (`terminal1.host`): the host treats a setting key as an opaque string everywhere (`settings_get`, the settings table,
the `tcp:@setting:<hostKey>:<portKey>` grant, which splits only on `:`), checked in universal-till 2026-11-30.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `terminal1.host` / `terminal2.host` | text | empty | IP address of the terminal. Private (10/8, 172.16/12, 192.168/16, fc00::/7) or loopback only. No names, schemes, ports, paths. Empty = no terminal. |
| `terminal1.port` / `terminal2.port` | number 1..65535 | 20007 | Port the terminal listens on. Read it on the terminal, in its menu for the till connection (ZVT); 20007 and 20011 are usual. |
| `terminal1.label` / `terminal2.label` | text | empty | Name for the picker. |
| `password` | secret | empty | ECR password. Empty uses `000000` (UNVERIFIED). Six digits. Never logged, never in plugin storage. |
| `t3_seconds` | number 2..20 | 5 | Wait for the terminal's acknowledgement. Not the customer's time at the terminal. |
| `currency` | choice | auto | `auto` follows the sale. A manual choice must equal the sale's currency or the payment is declined. |
| `require_registration` | bool | off | On: decline if the terminal does not accept login `06 00`. |
| `print_on_till` | bool | off | On: the terminal hands its card slips to the till (`06 D1`). The customer's slip is printed on the till receipt; the merchant's slip is not printed anywhere yet. The terminal keeps this mode until the next login. |

- Terminal 2 may not repeat terminal 1's address (it is then `needs_setup`).
- Changing an address while a payment is unresolved moves the grant: the host refuses the old connection on its next call and the payment stays `outcome_unknown`.
- A tip the customer adds on the terminal is reported as a tip. Not shipped: a tip asked by the till, partial approval.
- How long a payment may take is the till's setting (card wait), not one of this plugin.
- The second terminal is not collapsed or tabbed on the page (UX 1 asked for it; not verified that the form can).

A terminal left reserved by a stopped event is free again after 20 s. `payment.zvt.readers` with
`{"op":"release","readers":["terminal1"]}` frees one whose renewals stopped; while a running payment renews it, the call frees nothing and the
row says `busy`, `terminal_busy`. The till has no button for it yet; it must offer it to a manager only.

There is no setting to decide a payment whose end was lost from the terminal's last transaction (0.2.0 drafts had
`settle_by_last_transaction`): the terminal's wait for our acknowledgement is only a default (T3 5 s, "should be adjustable", PA00P016 5.2.5),
so no fixed wait of the till is safe. It may come back after test 1 of `real-terminal-test-plan.md`.

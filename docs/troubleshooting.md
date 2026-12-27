# Troubleshooting

| Cashier sees / decline code | Meaning | What to do |
|---|---|---|
| `outcome_unknown` on a payment | The command was sent and there was no clear end. It may have been charged. | Look at the terminal's receipt or journal and compare amount and time (`terminal_last` in the log helps). Asking again never charges twice. If the terminal charged and the sale is given up, reverse on the terminal. Never take a second card payment first. |
| `outcome_unknown` on a refund | The refund was sent and its result was not seen. It is not sent again while its result is open. | Try again **once**, with nothing changed: the till reads on. A further try can start a new refund if the terminal has refused the first one meanwhile. Then follow "If a refund is not confirmed" in [first-day.md](first-day.md). |
| `refund_denied` | The terminal refused the refund. No money was sent back. | A manager follows "Refused" on the [staff card](staff-card.md): check the terminal first, then cash on the till, once. |
| `refund_partial` | One card was paid back, another one not. | Try again: only the missing part is sent. |
| `reader_timeout` | Nobody paid in time and the terminal confirmed the stop. Nothing was charged. | Pay again. |
| `cancelled` | Cancelled on the till and confirmed by the terminal. Nothing was charged. | |
| `payment_failed` | The terminal or its connection failed, not the card. | Look at the terminal's display. |
| `printer_not_ready` | The terminal has no paper. Nothing was sent. | New paper roll. |
| `void_not_possible` | The full refund of today's payment was asked as a cancellation (`06 30`) and the payment was not cancelled: the terminal refused (usually its day end was done), or nothing showed that the receipt number is still this payment's. No money was sent back. | A manager first does the check under "Refused" on the [staff card](staff-card.md): slips, journal, paper list and this sale on every till. Only then the refund to the card, which the till offers as its own step (the customer presents the card), or the other steps there. |
| `charge_already_refunded` | The payment was already cancelled on the terminal (code B4). | Do not pay the customer again. Check the terminal's journal. |
| `invalid_refund_amount` | The amount does not fit the payment: more than it took, or more than is left after earlier refunds of it. Nothing was sent. | Refund only what is left; check the earlier refunds of this sale. An unclear refund counts as paid back, also after a manager entered that nothing was refunded (the plugin does not read that answer yet): then follow "If a refund is not confirmed" in [first-day.md](first-day.md) (till v0.46.0 or later). |
| `storage_error`, `refund_storage_error` | The till could not keep the record, so nothing was sent. Also when one of the record keys is full of payments of the last day, or of unclear ones (those are kept until decided). | Free disk space. If it repeats, report it: there is no step yet to close unclear payments in the plugin. |
| `no_time_left` | The connection took the whole time of the call. Nothing was sent. | Try again; check the network. |
| `terminal_unreachable` | Could not connect. Nothing was charged. | Terminal on and on the network? Address and port in Settings? Read the port on the terminal, in its menu for the till connection (ZVT): 20007 and 20011 are usual. Same subnet? |
| `refund_not_sent` | The refund was not sent: no time left, or no paper in the terminal. No money was sent back. | Refund again. |
| `no_reply` | Connected, but the terminal does not answer the login. No payment was sent. | Raise "Terminal reply wait" only on a slow network; check the terminal is in ECR mode. |
| `invalid_reader` | The saved address is not a private IP address, or the port is bad, or terminal 2 repeats terminal 1. | Fix Settings. No connection was made. |
| `no_reader` (`not_configured` before 0.2.3) | No terminal address saved. | Add one in Settings. |
| `not_permitted` | The host refused the address (grant). | Check the plugin's permissions are granted; the address must be the saved one. |
| `registration_failed` | Login `06 00` refused while "require terminal login" is on. | Check the password; or turn the option off if the provider does not need it. |
| Payments work, but every doubtful one stays `outcome_unknown`; the log says `registration failed` or `did not repeat its last transaction`, code 6C | The terminal password is wrong. A payment needs none; checking one, refunds and the day end do. | Enter the terminal's ECR password in Settings. |
| `invalid_password` | The password is not six digits. | Fix Settings. |
| `terminal_busy` that does not go away | A payment on this till stopped in the middle. The reservation ends after 20 s. | Wait half a minute and try again. |
| `terminal_busy` | Another payment, another till or the terminal itself is busy. Nothing was sent or accepted. | Finish or cancel what the terminal is doing; try again. |
| `cancelled_on_terminal` / `declined` | The customer or the terminal stopped it. Nothing was charged. | Try again or pay another way. |
| `unknown_original_payment` | No usable reference, another terminal's payment, or a reversal of an earlier day. | Refund on the terminal and note it in the till. |
| `currency_mismatch` / `currency_unsupported` | Currency setting vs the sale. | Set "Card payment currency" to Automatic. |

Logs (`log_write`) hold the terminal slot, outcome words, amounts in minor units and host return codes only: never the password or a card number.
Reproduce a problem without the shop: `docs/simulator.md`.

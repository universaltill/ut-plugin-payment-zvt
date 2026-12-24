# Troubleshooting

| Cashier sees / decline code | Meaning | What to do |
|---|---|---|
| `outcome_unknown` ("Payment not confirmed") | The terminal accepted the payment but the till never saw the result. It may have been charged. | Look at the terminal's display and receipt. "Check again" with the same sale resumes and reads the result. If the terminal charged and the sale is abandoned, reverse on the terminal itself. Never take a second card payment first. |
| `refund_outcome_unknown` | A refund was sent and its result was not seen. It is never sent twice. | Check the terminal's receipt; refund on the terminal if needed. |
| `terminal_unreachable` | Could not connect. Nothing was charged. | Terminal on and on the network? Address and port in Settings? Same subnet? |
| `refund_not_sent` | The time for this refund ran out before it was sent. Nothing was refunded. | Refund again. |
| `no_reply` | Connected, but no acknowledgement within the reply wait. Nothing was charged. | Raise "Terminal reply wait" only on a slow network; check the terminal is in ECR mode. |
| `invalid_reader` | The saved address is not a private IP address, or the port is bad, or terminal 2 repeats terminal 1. | Fix Settings. No connection was made. |
| `not_configured` | No terminal address saved. | Add one in Settings. |
| `not_permitted` | The host refused the address (grant). | Check the plugin's permissions are granted; the address must be the saved one. |
| `registration_failed` | Login `06 00` refused while "require terminal login" is on. | Check the password; or turn the option off if the provider does not need it. |
| `invalid_password` | The password is not six digits. | Fix Settings. |
| `terminal_busy` | The terminal answered the command with a refusal (84 xx). | Finish or cancel what the terminal is doing; try again. The code meaning is UNVERIFIED. |
| `cancelled_on_terminal` / `declined` | The customer or the terminal stopped it. Nothing was charged. | Try again or pay another way. |
| `unknown_original_payment` | No usable reference, another terminal's payment, or a reversal of an earlier day. | Refund on the terminal and note it in the till. |
| `currency_mismatch` / `currency_unsupported` | Currency setting vs the sale. | Set "Card payment currency" to Automatic. |

Logs (`log_write`) hold the terminal slot, outcome words, amounts in minor units and host return codes only: never the password or a card number.
Reproduce a problem without the shop: `docs/simulator.md`.

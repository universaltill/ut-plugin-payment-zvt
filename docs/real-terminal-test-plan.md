# Real-terminal test plan

Version 0.2.0 was tested only against the simulator in `sim/`. These tests check, on a real terminal, the points the code had to
guess. Until they pass, releases of this plugin are **not** approved automatically (`release.yml` needs `ZVT_AUTO_APPROVE`), and the
plugin never decides a lost end from the terminal's last transaction (no setting offers it).

This plan merges the author's ten tests with the independent reviewer's fourteen (review of 2026-12-24, rounds 1 and 2). Sections are
PA00P015 13.14 unless marked P016 (PA00P016 rev 04).

**Setup.** One terminal per model, on the shop network, with a test card and a test acquirer contract (never a live card). A till with
the plugin, and a laptop with `go run ./cmd/zvt-sim client -addr <terminal ip>:20007 -password <ECR password> <command>` and
`go run ./cmd/zvt-sim script -addr <terminal ip>:20007 -mode <mode>` (the scripted ECR, below).
Write down per test: terminal model, firmware, date, what the till showed, what the terminal showed and printed, the plugin log, the
bytes of every `04 0F` and `06 1E` (`script` prints them with the time since the payment command), and the times.
No address, shop name or card number goes into this repo. `script` prints what the terminal sends without card data: fields 22, 23, 24,
2D, 2E, A7 and AF are dropped, receipt lines and additional text (3C) are printed with every digit as `X`, any other field with a run of
8 or more digits is masked unless it is a plain number such as the amount, trace, date or terminal id, and a field it cannot walk is not
printed. What it sends is printed without the terminal password. Still use test cards only, and read the output before anything is written
down.

**Scripted ECR.** A hand on a cable cannot hit the 100 ms between `04 0F` and our `80 00`, so tests 1, 3, 4 and 7 use `zvt-sim script`:

| Mode | What it does |
|---|---|
| `no-ack` | Pays, reads `04 0F`, sends **no** `80 00`, keeps the socket open for `-hold` (default 120 s) and prints any repeat. A second connection asks `05 01` and `06 20` at `-ask` (default 2, 5, 8, 15, 30, 120 s after the `04 0F`). |
| `close-after-result` | Acknowledges `04 0F`, then closes the socket before `06 0F`. |
| `hang` | Sends `06 01`, then reads nothing for `-hold`, socket open. |
| `close-after` | Sends `06 01`, acknowledges as usual, closes the socket `-after` the command. |
| `second` | While a payment runs, a second connection sends another `06 01` (`-amount2`) `-after` the first. |

Each row has a fail rule: the observation that forbids a setting or code path.

| # | Test | How | Write down | Fail rule |
|---|---|---|---|---|
| 1 | Our `80 00` for the approval is lost | `script -mode no-ack`: once contactless, once with a chip card left in the reader, once with the chip card taken out at once. | Does the terminal repeat `04 0F`, how often and how far apart (2.2.8 "repeated sending")? After how many seconds does it reverse? `05 01` before and after (00, DC, E1, 9C)? `06 20`: our approval, a reversal with BMP 37 = our trace, or the transaction before ours? | If any terminal still shows the approval in `06 20` after it reversed, deciding from the last transaction is removed from the code. If it reverses later than 8 s, the 8 s of `settle` are wrong for that model. Either way it stays off. |
| 2 | Repeat receipt | `client last` (06 20, service byte 03) after a payment, a refund, a reversal, a declined payment, an end-of-day, a payment typed in on the terminal, a payment of a second till; with a wrong password; right after power-on. | Are BMP 0B, 87, 29, 0D, 04 always there? Is BMP 37 on a reversal? What comes with a wrong password and with nothing to repeat (84 xx or 06 1E)? | Something is printed, or the answer is not the last transaction whoever started it: `06 20` cannot be used at all. A missing BMP 0D or 29: `judge` can never settle on that model. |
| 3 | Only the `06 0F` is lost | `script -mode close-after-result`. | The journal and the end-of-day total; `client last` after it. | The payment is not booked, or `06 20` shows another receipt or trace: the terminal treats a lost `06 0F` as a lost acknowledgement, and the code's "final after `80 00` for `04 0F`" (2.2.8) is wrong for that model. |
| 4 | Silence, and a socket closed in the middle | (a) `script -mode hang -hold 60s`. (b) `script -mode close-after` while "insert card" shows, (c) during PIN entry, (d) during online authorisation (pick `-after` from a dry run). | (a) Does the terminal go on without acknowledgements for its `04 FF`, and for how long? (b) to (d) Does it abort (P016 5.2.5 "the whole process is judged to be aborted") or finish the payment? | If it finishes a payment after the socket closed, a customer can pay a sale the till calls unknown: the plugin must stop closing a left-behind socket before the next sale (`letGo`) on that model. |
| 5 | Stop from the till | Cancel on the till (06 B0) while waiting for the card, during PIN, during online authorisation, after `04 0F`. | Per step: `80 00` or `84 xx` to the `06 B0`, then `06 1E` with which code (6C expected), or the approval. | An approval after the till said "cancelled": the "cancelled only after `06 1E` `6C`" rule (2.24) is not enough. |
| 6 | Socket left unread | Pay from the till, stop reading for 3 s, 10 s and 60 s (a till before 0.45.1 does this by itself at 30 s), pay on the terminal in that time, then read on. Also: stop the till's event, pay within 60 s, ask again from the till. | Does the approval still stand when it is acknowledged 3 s, 10 s, 60 s late? | The approval is reversed although acknowledged within 3 s: the plugin's 3 s trust (`LateAfter`) is too long. A repeat sent a second `06 01`: blocker. |
| 7 | Two commands at once | While a payment runs, a second connection sends `05 01`, `06 20`, and `script -mode second` (another 06 01). From a second till, and from the same till. | Refused with which code (84 9C assumed), ignored, or **queued and run afterwards**? | If a second `06 01` is queued and run, two calls of one sale can charge twice (round-2 finding H2) and a second till can charge a customer who has left: the plugin's lease is then the only guard, and the release stays unapproved until the till serialises payments per terminal. |
| 8 | Refund and reversal | Refund (06 31) part of a sale; reverse (06 30) another the same day; reverse after an end-of-day; reverse with the right receipt number and a wrong amount; refund with a wrong password; lose the `80 00` for a refund's and a reversal's `04 0F` (as test 1; `script` has no refund or reversal mode yet, so this needs one added or a cable, which only approximates it). | Does a refund take a receipt number? Do receipt numbers start again after an end-of-day? Is a refund or reversal whose acknowledgement was lost taken back? Codes for "already reversed" (B4) and "not possible" (B5). | Receipt numbers restart after an end-of-day: a reversal could hit another payment of the same amount, so reversal must be limited to before the day end. An approved refund books twice: blocker. |
| 9 | Login and printing | `06 00` with config byte 08, then 8A, then none at all; a wrong password; then pay. Restart the terminal and pay without a login. Switch on "print card slips on the till"; pay, refund, reverse. | Who prints in each case; does the setting survive a restart and a second till's login; are receipt lines 06 D1 or 06 D3; is a payment final before the last line is acknowledged (2.2.8)? Default password; is a login required at all? Slip order, umlauts (CP437). | A full card number on any slip or in the log: blocker. A payment final before its last line while the plugin treats it as open (or the reverse): `Print` handling is wrong for that model. |
| 10 | Status enquiry | `client status` (05 01) every 10 s for an hour over the terminal's own end-of-day time; during a payment; with and without password. Remove the paper roll and pay; lock the merchant card if the model allows. | Does 05 01 start an end-of-day or a diagnosis (2.58)? How long does it then take (the plugin waits T3)? Does the status byte come where `decodeTerminalStatus` reads it? | 05 01 starts an end-of-day: the picker's probe must be switched off for that model. A sale not refused with "printer not ready" before the card is read: the paper check is wrong. |
| 11 | The result never reaches the till | Cut the socket (`script -mode close-after`) after the customer paid but before `04 0F`. | Is the payment reversed, and when? | 2.2.8 says the terminal must reverse, chapter 4.2 says it shall not. If this model keeps it, every unknown payment needs a manager's look at the terminal, and the help text must say so. |
| 12 | 1F1F | Does the terminal send 1F1F in `04 0F`, in which form (binary, BCD, ASCII)? Send a sale with 1F1F one behind (with a test build only): is the last payment reversed (4.2)? | The form and the effect. | Closes the ADR-0237 amendment and says how dangerous 0.1.1 was. The plugin never sends 1F1F either way. |
| 13 | Counters | Do trace and receipt numbers survive power-off, an end-of-day and a software update? | Before/after values. | A counter that restarts: `judge` (terminal id + date + trace + receipt + amount) is not unique on that model. |
| 14 | Long wait and day close | Leave the card out for 4 minutes, then pay; second run never pay. Then several sales over two brands, `client totals` and `client eod`, against the printed report; more than 255 sales of one brand. | Paid at minute 4; the till's stop about 17 s before its limit; totals, receipt range and counts by brand (BMP 60, 3.1.3). | Approved at minute 4 but the till said "nobody paid", or totals that differ from the printed report: blocker. |

Also note for each model: the default ECR password, whether login (06 00) is required, whether BMP 0D (date) and 29 (terminal id) come in
every `04 0F`, and whether a trace above 999999 comes in tag 1F2B.

# Real-terminal test plan

Version 0.2.0 was tested only against the simulator in `sim/`. These tests check, on a real terminal, the points the code had to
guess. Until they pass, releases of this plugin are **not** approved automatically (`release.yml` needs `ZVT_AUTO_APPROVE`), and the
setting "Decide unclear payments from the terminal" (`settle_by_last_transaction`) stays off.

The independent review of 2026-12-24 named ten real-terminal tests; that list did not reach this repo. This plan is built from the
review's findings and the UNVERIFIED list in `zvt-spec-notes.md`. Merge it with the reviewer's list before the first test.

**Setup.** One terminal per model, on the shop network, with a test card and a test acquirer contract (never a live card). A till with
the plugin, and a laptop with `go run ./cmd/zvt-sim client -addr <terminal ip>:20007 -password <ECR password> <command>`.
Write down per test: terminal model, firmware, date, what the till showed, what the terminal printed and showed, the plugin log.
No address, shop name or card number goes into this repo.

| # | Test | How | Pass when |
|---|---|---|---|
| 1 | Lost acknowledgement | Start a payment; once the customer confirmed, pull the till's network cable before the slip. Plug it back after 10 s, then 60 s, and each time run `client last`. | Write down what `last` shows at each time, before and after the card is removed: our approval, a reversal naming our trace (BMP 37), or nothing. This decides whether `settle_by_last_transaction` may ever be switched on, and how long it must wait. |
| 2 | Repeat receipt | `client last` after a normal payment, after a refund, after a reversal, after an end-of-day, and after a payment typed in on the terminal itself. | The terminal answers 06 20 with service byte 03 without printing, and the answer is always the last transaction, whoever started it. |
| 3 | Abort from the till | Cancel on the till while the terminal waits for the card, during PIN entry, and during online authorisation. | Each phase: the terminal ends with 06 1E 6C (the till says "cancelled") or goes on and approves (the till says approved). Never an approval that the till calls cancelled. |
| 4 | Long wait | Leave the card out for 4 minutes, then pay. Second run: never pay. | Paid at minute 4: approved. Never paid: the till stops it about 17 s before its own limit and says "nobody paid" only if the terminal confirmed. |
| 5 | Two tills, one terminal | Start a payment from till A; while it runs, start one from till B. | Till B is told the terminal is busy and nothing reaches the terminal. Write down the code the terminal answers (84 9C assumed). |
| 6 | Paper and errors | Remove the paper roll and pay; lock the merchant card if the model allows; run `client status`. | The sale is refused with "printer not ready" before the card is read; status codes match chapter 11. `05 01` starts no end-of-day by itself. |
| 7 | Socket left unread | Start a payment and stop the till's event (shorten the card wait to 30 s on an old till); pay on the terminal within 60 s; ask again from the till. | The repeat reads the approval from the open socket, or the payment stays "not confirmed". It is never sent a second time. |
| 8 | Slips on the till | Switch on "print card slips on the till"; pay, refund, reverse. | Customer and merchant slips come in the right order, umlauts are right (CP437), and no full card number appears anywhere. |
| 9 | End of day | Run several sales over two card brands, then `client totals` and `client eod`; compare with the terminal's printed report. | Totals, receipt range and counts by brand agree (BMP 60, 3.1.3). Note what happens with more than 255 sales of one brand. |
| 10 | Refund and reversal with the card | Refund part of a sale (06 31) and reverse another the same day (06 30); pull the cable after the customer confirms one refund. | Approved refunds book once. The cut one stays "not confirmed" on the till and is never sent again. A reversal on another day is refused by the till. |

Also note for each model: the default ECR password, whether login (06 00) is required, whether BMP 0D (date) and 29 (terminal id) come in
every 04 0F, and whether a trace above 999999 comes in tag 1F2B.

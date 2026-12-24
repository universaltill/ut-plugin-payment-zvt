# Review: payments that settle, card wait, cancel, slips, end-of-day (0.2.0)

Cards: ut-docs#7411, ut-docs#1011. Stacked on PR 4 (0.1.2). Built from PA00P015 13.14 and PA00P016 rev 04, section numbers in `docs/zvt-spec-notes.md`.
**Tested only against a fake. No real terminal has been used.**

## What changed

- One runner for payment, refund and reversal: stored and read back, then sent, never sent twice. No clear end is `outcome_unknown`.
- A repeat reads the open socket, or asks for the last transaction (`06 20`) and accepts it only when it is certainly ours.
- `1F1F` is no longer sent. It could make a terminal reverse another till's payment. This departs from ADR-0237.
- Card wait up to 285 s, stop before the time is up, `.cancel`, `.status` with progress, card slips on the till (off by default).
- End-of-day with totals by card for each terminal. Not in the manifest: the till has no hook for it.
- The end-of-day layout (BMP 60) of 0.1.x was invented. It now follows 3.1.3.
- The simulator follows the published sequence and can fail in each phase.

## Risks to look at first

1. `judge` and `settle` in `plugin/run.go` decide that a doubtful payment was paid. They need: result 00, our acknowledgement written, no open slip lines, same receipt,
   trace, amount and terminal, and a terminal that says it is ready. "Written" is not "arrived"; the ready check covers it only if the terminal behaves as in 2.2.8.
2. A payment whose result never arrived stays unknown for good, even when the terminal shows one of the same amount. The alternative is to read the
   last transaction before each sale and infer from the difference. Not taken: a second till or a payment typed in on the terminal breaks the inference.
3. An approval that lay unread for more than 3 s is not trusted. With a till before 0.45.1 (30 s) this will leave more payments for a manager.
4. The lease is read, written and read back; plugin storage has no compare-and-set. Two events in the same instant could both pass. The terminal's own
   "busy" is then the second barrier.
5. `.cancel` on a payment nobody reads sends `06 B0`. Whether a terminal takes it depends on its step (2.24). An approval always wins.
6. An open refund is never dropped. With 40 open ones in one bucket, new refunds in that bucket are refused until they are closed, and the till's "Mark as handled" does not reach the plugin.
7. Slip lines are stored for the last payment, card numbers masked by a digit-run and Luhn check. A terminal that prints a number with unusual separators could pass it.
8. With a wrong terminal password payments still work, but a doubtful one cannot be checked and stays unknown. The plugin does not warn beforehand.
9. The till logs every read that ends without data: about two lines a second while a customer is paying.
10. The day close count per card group is one byte on the wire and wrong above 255. The amounts are right.

## Security and personal data

No new permission. Same two addresses, plain TCP. No card number in answers, logs or storage (tests search all three). `terminal_last` in an unknown
answer shows amount, receipt, trace and time of the terminal's last payment, which may belong to another till of the same shop.

## Merging publishes

A merge to `main` with a new manifest version tags it, sends it to the marketplace and, with the repo variable `AUTO_APPROVE` at `true` (seen 2026-12-24), approves it there: shops can get it at once. Merge PR 4 first. The version needs till 0.45.0.

## Tests

Red first; the messages are in the PR. 35 deliberate faults on the money paths, all caught in the end. Seven got through at first and showed weak tests (an open refund
pushed out, another device's answer, half a message, a broken write, a refund of another amount, a refused repeat, an old socket).
The run on the till's real runtime found what the fake storage hid: the till refuses an empty value, so a terminal stayed reserved after each sale. The fake now refuses it too.

Independent review: pending.

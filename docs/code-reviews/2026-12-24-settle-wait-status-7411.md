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

## Independent review (Fable, 2026-12-24, at 7c2cffe) and what changed

The review found a false approval and two ways to charge twice. Each has a failing test first (`plugin/review1224_test.go`), then the fix.

| Finding | Fix |
|---|---|
| H1: after a link error the plugin asked `05 01` and `06 20` at once, inside the terminal's 5 s wait for our acknowledgement. Our `80 00` had been swallowed; the terminal reversed and the till had already said approved. | Settling from the last transaction is **off by default** (setting `settle_by_last_transaction`), for payments, refunds and reversals: a lost end stays `outcome_unknown`. With the setting on, the terminal is asked no sooner than 8 s after the till's last write. Whether a real terminal shows its automatic reversal in `06 20` is test 1 of `docs/real-terminal-test-plan.md`. |
| M1: two events of one request id could both pass the reservation and charge 2000 for a 1000 sale. | The reservation is read again right before the command is sent; a call that lost it sends nothing, never drops the record (it may be the winner's, of the same request id) and answers `outcome_unknown`. |
| M2: after 40 later sales, a repeat of an approved request id was sent as a new payment. | Records are kept by age (25 h), never pushed out by count, in 16 keys per terminal. A full key refuses the new payment. The contract has no "this is a repeat" flag (the event id is the idempotency key), so age is the only protection. |
| M3: `min_pos_version` said 0.45.0. | 0.45.1, the first till that gives the 285 s wait. |
| M4: a reservation left by a crashed event lasted up to 286 s and survived a clock set back. | The holder renews it every 3 s; 20 s without renewal ends it, and so does a clock set back by more than 5 s behind the last renewal. A manager can free it (`payment.zvt.readers` op `release`; no till button yet). |
| Low | Tests for the three surviving mutants (late approval, unreadable record, approval of another amount); `judge` compares the date; a refused login counts as printing; finished refunds kept by age too. |

**Publishing.** `release.yml` now auto-approves only when the repository variables `AUTO_APPROVE` **and** `ZVT_AUTO_APPROVE` are `true`. The second
does not exist, so a merge publishes 0.2.0 unapproved and it waits for a person. `AUTO_APPROVE` itself is a repository variable (set 2026-12-20)
and was not changed.

**ADR.** The amendment to ADR-0237 that drops 1F1F is proposed in ut-docs (status Proposed; Fable recommends acceptance; the owner or the
principal engineer accepts).

**New risks.**
- With settling off, every lost answer needs a manager at the terminal. That is the price of never saying approved for a payment the terminal reversed.
- 16 record keys per terminal at 60 KiB hold about 5,000 approved payments a day. More than that in 25 hours refuses new sales with `storage_error`.
- A reservation renewed every 3 s writes to storage about 20 times a minute while a customer pays.
- A call that lost the reservation answers `outcome_unknown` although it sent nothing, and may leave its record on file; that sale stays "not confirmed" until a manager decides. It needs two calls on one till within milliseconds.
- 15 deliberate faults on the new code and on the three mutants the review saw survive: all caught. Two of my own first tests were too weak (masked by the 8 s wait, or a key that never filled) and one fix was incomplete (a call that lost the reservation still dropped the record when the winner had already finished); all three were found this way and fixed.

## Independent review, round 2 (Fable, 2026-12-24, at 60caf31) and what changed

Failing tests first (`plugin/review1224r2_test.go`, `cmd/zvt-sim/script_test.go`); the reviewer's attacks are kept as tests.

| Finding | Fix |
|---|---|
| H2: `beat` and `progress` wrote the lease without checking it was still theirs. Two calls of one request id that reserved in the same instant, with a login longer than 3 s, each renewed their own lease and each passed the re-check: two `06 01`, 2000 booked for 1000 (reproduced in about one run in three). | A renewal and a progress update read the lease first and write only while its token is theirs; once a call saw another token it never writes again. The test runs the reviewer's interleaving eight times (red before: `one request id, 2 payment commands: 2 sales, 2000 booked`), plus a direct test of the rule. Left: the microseconds between one renewal's read and its write (no compare-and-set in storage). |
| M5: the 8 s wait is not backed by the spec (T3 "default 5 seconds ... should be adjustable", PA00P016 5.2.5; 2.2.8 has no upper bound). With the setting on, a terminal that waited longer reversed after the till said approved. | `settle_by_last_transaction` is gone from `manifest.json` and the locale; no setting reaches it. `settle` stays in the code for real-terminal test 1, reachable only from tests (`Host.SettleByLast`). A value that still arrives as a setting changes nothing (tested). |
| M6: `release` during a payment let the next sale close the running payment's socket: that one became unknown, the new one approved. | `release` refuses while the reservation is alive and the row says `busy`, `terminal_busy`. README and settings: the till must offer it to a manager only. |
| M7: a clock set back more than 5 s ended a live call's reservation. | Below 5 s behind the last renewal, wall time decides as before. Further back, the lease holds until later calls have seen the same renewal count (`seq`) for 20 s, and the holder renews at once when its clock went back. A read timeout whose elapsed time came out below zero (an injected clock set back) counted as a broken link and made the running payment unknown; it now counts as a timeout. |
| Low: a record older than 25 h that was not final could be dropped. | Only approved records older than 25 h make room. Pending and unknown ones stay until decided, and `status` answers `pending`. |
| Real-terminal plan | Merged with the reviewer's 14 tests; every row has a fail rule. `zvt-sim script` adds the scripted ECR: no `80 00` for `04 0F`, close after `04 0F` acknowledged, send `06 01` and read nothing, close at a set time, a second `06 01` from a second connection. |

**CI of f033764.** The race run hung in `TestACallThatLostTheTerminalKeepsTheRecord`: on the slower runner the second call reserved first,
the first was refused, and the test's gate waited for a step that never came. Gates now start the calls in order and give up after 5 s.
Looping the M1 test fifty times found a real fault: the losing call's first write could replace the winner's approval, so a repeat said
unknown for a paid sale (safe side, never a second charge). The first write of a new sale now refuses to replace an approval
(`TestTheFirstWriteNeverReplacesAnApproval`, red before: `sent`). Left: the gap between that write's own read and write, inside which the
winner would have to write its approval.

**Merge order.** PR 4's head still had the old `release.yml` (approve on `AUTO_APPROVE` alone). This branch is merged into PR 4's branch, so
main gets 0.2.0 and the `ZVT_AUTO_APPROVE` gate in one publish.

**New risks.**
- Open records (pending or unknown) are never dropped, however old, and no step closes one in the plugin: nothing in the till calls such a
  step. One record is about 130 to 210 bytes, so about 300 fill one of the 16 parts (60 KiB) of a terminal; from then on every new sale whose
  request id falls into that part is refused with `storage_error` and nothing is sent. **A manager path is needed in the till** (mark an
  unknown payment as checked on the terminal, which then lets the plugin close the record); until it exists, old approved records are the only
  ones that make room.
- A reservation left behind under a clock set back now holds until a second call has seen it unchanged for 20 s; a manager's `release` cannot
  shorten that. The terminal is free again after about 20 s plus the time to the next call.
- `release` frees only reservations nobody renews, which end by themselves after 20 s; it is now mostly a no-op kept for the till's future button.
- `zvt-sim script` printed the first 40 bytes of every terminal message raw, and receipt lines raw; on a real terminal those carry the card
  number. Fixed after the merge (follow-up PR): fields 22, 23, 24, 2D, 2E, A7 and AF are dropped before printing, receipt lines have every
  digit masked, a TLV value with eight or more digits in a row is masked, and a field the tool cannot walk is not printed.
- 12 deliberate faults on the round-2 code: all caught. Three survived the first run (a lost call that kept renewing, the renewal count
  ignored, a holder that did not renew after its clock went back); tests were added for each.

# Review: ZVT plugin part B (plugin/, wasm seam, manifest, scripts, harness, docs), ut-docs#515

Reviewer: independent Opus 5.5 agent (author: Sonnet 5.5). Scope: uncommitted tree on feat/515-zvt-core. Ran vet, gofmt, race tests, wasip1 vet,
build, validate, i18n guard, harness `-short`: all green before and after fixes.

| # | Severity | Finding | Outcome |
|---|---|---|---|
| 1 | high | Link dying after `06 01` was written, before `80 00`, answered `terminal_unreachable` (retry could double charge) | Fixed in `zvt/client.go`: unknown for payments; registration EOF still unreachable; tests `TestLinkDiesAfterAuthorisationWrittenIsUnknown`, `TestNothingListeningIsUnreachable`, zvt `TestOfflineSocketClosedBeforeAck` updated |
| 2 | high | Stored handle number can be recycled by the host (reload/restart) and name another payment's socket | Fixed: 4 min resume window, old attempts marked unknown, handles never closed when old; `TestOldPendingAttemptIsNotResumedOnARecycledHandle` |
| 3 | medium | Part-done multi-leg refund answered as plain decline | Fixed: `refund_outcome_unknown`; `TestPartDoneMultiLegRefundIsUnknown` |
| 4 | medium | Remembered terminal id survived an address swap | Fixed: id stored with host:port; `TestSwappedAddressIsNotTrustedForReversal` |
| 5 | medium | Config checks ran before replay lookup | Fixed: replay first; `TestReplayIgnoresLaterSettingChanges` |
| 6 | medium | Stale pending attempt kept the terminal "busy" forever | Fixed via the same window (`live`) |
| 7 | medium | Resume used the current call's terminal | Fixed: uses the attempt's slot; mismatching reader id = unknown |
| 8 | low | Empty event id shared a refund record | Fixed; `TestEmptyEventIDRefundsAreNotMerged` |
| 9 | low | Readers probe used the default password | Fixed |
| 10 | low | 8-record bound means a late retry is a new attempt | Accepted, documented in `docs/architecture.md` |

TDD re-verification: new tests written first and run red (6 failures) before the fixes; one mutation (disable keeping the pending handle) failed the
resume tests as claimed. Pre-flight: no file writes outside plugin storage; no cwd paths; English locale only; no secrets, test card numbers only.
Verdict: fixes applied, gate green. Deferred: host seams 5.0 to 5.5 and discovery (see `docs/architecture.md`).

## Second review (independent Fable agent, same day)

Gate re-run green after the fixes (vet, gofmt, race tests, wasip1 vet, build, validate, i18n guard, harness uncached).

| # | Severity | Finding | Outcome |
|---|---|---|---|
| 11 | high | A reversal with a reader id from core skipped the terminal-id check when nothing was learned for that slot (address moved) | Fixed: reversal is strict; `TestReversalNeedsTheLearnedTerminalIDEvenWithAReaderID` |
| 12 | medium | Each refund leg had its own deadline, so a multi-leg refund could outlive the host gate | Fixed: one deadline per event; `TestRefundLegsShareOneEventDeadline` |
| 13 | medium | Completion `06 0F` and abort `06 1E` were not acknowledged (design: ack every PT message) | Fixed: `ackFinal`; `TestCompletionAndAbortAreAcked`, `TestCompletionAckWriteFailureKeepsTheDecision` |
| 14 | test gap | Ack-write failure after `04 0F` untested (tester survivor) | `TestAckWriteFailureAfterStatusInfoIsUnknown`, mutation-verified |
| 15 | medium | `04 0F` approved without completion is answered approved | Open: needs a decision |
| 16 | medium | Handles older than the resume window are never closed and count against the host's 4-handle cap | Open: needs a host seam |
| 17 | medium-low | A failed storage write does not stop the money command | Open |
| 18 | medium-low | `.readers` can exceed the host's 10 s event limit and leak a handle | Open |

Lower items (amount absent in `04 0F`, empty event id, write error of `06 01`, sliding resume window, tip in leg total) are deferred as follow-ups.
TDD re-verification: tests 11 to 13 were run red before each fix; test 14 was checked by mutation. Pre-flight: no writes outside plugin storage,
no cwd paths, English locale only, no secrets. Verdict: pass with fixes; 15 is to be decided before any use with a real customer.

## Orchestrator decisions (2026-11-30)
- Approved-without-completion (04 0F approved, link lost before 06 0F): kept as `approved`, ACCEPTED RISK, UNVERIFIED on a real terminal: in ZVT the PT books the sale before the ECR acknowledgement. Revisit with the real-terminal test (OWNER-TEST-SHEET). Other open medium items (handle leak, storage fail-closed, .readers 10 s) become follow-up cards.

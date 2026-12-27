# ZVT spec notes

Sources (public, freely downloadable from the VdTH portal, https://www.terminalhersteller.de/downloads.aspx), read 2026-12-24:

- PA00P015 "ECR-Interface ZVT-Protocol: Commands, Bitmaps, Error Messages", rev 13.14 (section numbers below are from it), compared with 13.09.
- PA00P016 "Transport-Protocol and Application-Protocol", rev 04.

Nothing is copied from the spec and the PDFs are not committed (no stated redistribution licence). Cite by document and section.
**No real terminal has been used.** What the spec says is one thing, what a terminal does is another: see the last list.

## What the money rules rest on

| Rule in this plugin | Source |
|---|---|
| No `80 00` after a payment command, or a dead link, is unknown. | PA00P016 3.4 lets the ECR repeat a command; that is not safe for money, because only the answer may be lost. Own decision. |
| A payment is final when the terminal has our `80 00` for `04 0F`. With receipt lines sent to the till, only after the last line too. | 2.2.8, 2.2.9 |
| `04 0F` is not the end. A second one can follow (wrong PIN, then the right one); `06 1E` after an approval means it failed. | 2.2.6, 2.2.9, PA00P016 5.2.6 |
| After a doubt the answer stays unknown; the till does not ask the terminal. The code for Repeat Receipt `06 20`, service byte `03` (send the result, print nothing), not before 8 s after the last write, is reachable only from tests: T3 is a default of 5 s that "should be adjustable", and 2.2.8 gives the terminal's wait no upper bound, so no fixed wait of the till is proved safe. | 2.2.8, 2.2.9, 2.21; PA00P016 5.2.5 |
| The answer is "the last transaction executed", whoever started it. No field carries a reference of the till, so it only settles our payment when receipt, trace, amount and terminal are those of a `04 0F` we had already acknowledged, or when a reversal names our trace (BMP 37). The date (BMP 0D) must match too. | 2.21.2, chapter 13 |
| "Acknowledged" only means our `80 00` left the till. The last transaction settles a payment only when the terminal says it is ready (`05 01` answers `00`): a reversal waits until the card is out. | 2.2.8, chapter 11 |
| An approval that lay unread in the socket for more than 3 s is not trusted; the terminal is asked. | 2.2.8; the 3 s are ours (T3 is 5 s) |
| A payment whose `04 0F` never arrived stays unknown even if the terminal shows one of the same amount. | 2.2.8 says the terminal **must** reverse it, perhaps only after the card is removed; chapter 4.2 says it **shall not**. The two disagree. |
| TLV `1F1F` is never sent. | Chapter 4.2: a number one behind the terminal's makes it reverse its last payment. A second till, a payment typed in on the terminal or a refund moves that number, so the tag could take back somebody else's payment. 0.1.x sent it. |
| `06 B0` is a request. "Cancelled" is only said after `06 1E` `6C`. | 2.24: whether the terminal stops depends on its implementation and on the step it is in |
| No `06 B0` once an approving `04 0F` was acknowledged, neither for a cancel nor at the end of the wait. Without the completion the answer stays unknown: an approving `04 0F` is not the end, because `06 1E` may still follow and says the transaction failed. | 2.2.8 (stored after our acknowledgement), 2.2.9 (`06 0F` if the transaction succeeded, `06 1E` if it failed), 2.24 (what a stop does is up to the terminal); the simulator test of 2026-12-25 |
| T3 bounds only the wait for `80 00`. From the terminal's `80 00` to its completion the wait is T4, for a login and a status enquiry too, within the call's own deadline. | PA00P016 5.2.5 (T3: "between a command and the response 80-00/84-XX"), 5.2.6 (T4: "between 80-00 from PT and completion-command", 180 s) |
| A refund `06 31` runs like a payment: the customer presents the card. | 2.15 |

## Data

- BMP 60 (3.1.3): receipt range (2 x 2 bytes BCD), then for Girocard, JCB, Mastercard, Amex, VISA, Diners and the rest a one-byte **binary** count and a
  6-byte BCD turnover, 53 bytes. A count above 255 does not fit: the amounts are right, the count is not. 0.1.x read an invented layout.
- Bitmaps and their lengths: chapter 13. An unknown one still stops the reader; the bytes after it are dropped, never kept.
- TLV tags can be three bytes (`1F8001`). A broken container does not lose the result, amount, receipt and trace.
- Tag `1F2B` holds the trace when BMP 0B is `000000` (more than six digits).
- `1F36`: the tip, already inside BMP 04.
- Status Enquiry `05 01` ends with an optional version text and a status code (2.58.5, chapter 11).
- Print lines `06 D1` / blocks `06 D3` (3.5, 3.6) arrive when registered with `82` in the config byte. Default character set CP437.
- Result codes: chapter 10. The cashier never sees a code; it goes to the log.

## UNVERIFIED on a real terminal

- Default password `000000`; whether a terminal insists on registration.
- Whether receipt numbers start again after a day end, and which code (B5, 6C or another) a reversal gets then. The checks of `void` (docs/architecture.md) assume they may.
- Whether `06 20` repeats a payment whose completion was lost, what it returns after an automatic reversal and after an end-of-day, and whether every terminal has it.
- In which steps `06 B0` is taken; whether `84 xx` or silence comes when it is not.
- Whether a terminal keeps a payment alive when the socket stays open and unread between two calls; more than one ECR connection at a time.
- The code a terminal answers when it is busy with another till (`84 9C` assumed: "please wait").
- The order of the two slips when lines carry no type (merchant first assumed; `1F04` lets it change).
- `05 01` may make a terminal start its own end-of-day (2.58).
- The optional partial approval (`1F70`), pre-authorisation, DCC and vouchers are not used.
- TLS: 13.14 section 1.3 points to PA00P016 rev 04 or later for it; rev 04 has no text about it.

## Security posture

Plain TCP, no peer authentication, password sent in clear. Anyone on the shop LAN can talk to the terminal (ADR-0086 note).
PAN and EF_ID are dropped inside `DecodeStatusInfo`; only brand/card-type bytes and last4 are kept.

## Host harness findings (real wazero host + simulator)

Measured in `harness/` with universal-till's `WasmRuntime` (read-only use). 2026-11-30: a socket stays open in the host's handle registry after the
guest ends and a fresh instance reads on; moving the saved address makes the host refuse the old handle on its next call. 2026-12-24, against
universal-till `main`: `authorize_wait_seconds` 285 reaches the plugin and a payment of 40 s is approved in one call; `.cancel` and `.status` run beside it.
**Still UNVERIFIED**: bytes the host had already read when a guest is cut inside `tcp_read`.

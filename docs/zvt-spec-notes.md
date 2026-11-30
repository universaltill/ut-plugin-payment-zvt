# ZVT spec notes

Sources (public, freely downloadable from the VdTH portal, https://www.terminalhersteller.de/downloads.aspx):

- PA00P015 "ECR-Interface ZVT-Protocol: Commands, Bitmaps, Error Messages", rev 13.09 (read by the BA, 2026-11-30).
- PA00P016 "Transport-Protocol and Application-Protocol", rev 04 (read).
- PA00P015 rev 13.14 is the newest listed and is **not read**: diff it against 13.09 before relying on anything here.

Nothing is copied from the spec and the PDFs are not committed (no stated redistribution licence). Cite by document and
section. Everything in `zvt/` is built from the BA notes (ut-docs#515, `ba.md` section 2.1), hand-built golden vectors and
this table. The "ZVT 700" name is not in the spec text: UNVERIFIED.

## Implemented from the notes

APDU framing (PA00P016 5.2); registration 06 00, authorisation 06 01, reversal 06 30, refund 06 31, end-of-day 06 50,
turnover totals 06 10, abort 06 B0, status enquiry 05 01; PT messages intermediate status 04 FF, status information 04 0F,
completion 06 0F, abort 06 1E; ECR ack 80 00 00; T3 5 s / T4 180 s; BMPs 04 0B 0C 0D 0E 19 22 27 29 3B 49 60 87 8A 8C;
TLV tags 1F1F 1F36 1F3B 1F70.

## UNVERIFIED (labelled `UNVERIFIED` in code too)

Not in the public notes, so chosen by this repo and to be checked on a real terminal or against 13.14:

- Default password, and who sets it; whether `000000` is valid.
- Value encodings: 1F1F (ASCII digits assumed), 1F70 (one byte 01 assumed), BER-style TLV lengths and container length of BMP 06.
- BMP 0D format (MMDD assumed), BMP 0E (YYMM, dropped), BMP 3B length (8), BMP 37 length (3), BMP 22 LLVAR counts bytes and
  length digits are F0..F9 bytes; BMP 9A (Geldkarte total) format: unknown, so parsing stops there and `EoDReport.Partial` is set.
- BMP 60 record layout (brand id, count, amount, receipt range) and the numeric brand ids; real brand names and how Mastercard/Maestro
  fold into Eurocard/remaining.
- Result code values of BMP 27 other than 00 = success; error codes in 84 xx and 06 1E.
- Intermediate-status table above 0x0F; the optional timeout byte layout of 04 FF.
- Whether the PT expects an ack of 06 0F / 06 1E: we send `80 00 00` for both (every PT message is acknowledged, BA read of PA00P015 2.2); a failed write of that last ack does not change the outcome.
- Whether 06 B0 is accepted mid-authorisation; bytes lost when a guest connection is cut; one-ECR-session limit.
- Whether 05 01 is free of side effects; layout of 06 10 and 05 01 data.
- Reversal after end-of-day; process-restart handle loss; tip model; 1F1F support on the pilot terminals; partial approval semantics.
- 13.14 contents and whether TLS is available (PA00P016 rev 04 describes plain TCP).

## Security posture

Plain TCP, no peer authentication, password sent in clear. Anyone on the shop LAN can talk to the terminal (ADR-0086 note).
PAN and EF_ID are dropped inside `DecodeStatusInfo`; only brand/card-type bytes and last4 are kept.

## Host harness findings (2026-11-30, part B, real wazero host + simulator)

Measured in `harness/` with universal-till's `WasmRuntime` (read-only use): a TCP plugin's `payment.zvt.authorize` is cut at 30 s;
the plugin answers at about 25 s; the socket stays open in the host's handle registry after the guest ends; a fresh instance resumes it
by handle and reads the terminal's answer (one authorisation on the terminal). Moving the saved address mid-attempt makes the host refuse
the old handle on its next call. **Still UNVERIFIED**: bytes the host had already read when a guest is cut mid-`tcp_read` (the simulator
sends nothing during its delay, so none were in flight), handle loss across a till restart, and everything on real terminals.

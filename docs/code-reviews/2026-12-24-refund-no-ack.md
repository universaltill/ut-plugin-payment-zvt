# Review: a refund without an acknowledgement is not sent again

**Why.** A refund (06 31) or reversal (06 30) that was written but not acknowledged answered `no_reply` and cleared its own record, so a repeat sent it again. ZVT has no idempotency key: if only the acknowledgement was lost, the customer was paid twice.

**Change** (0.1.2)
- No acknowledgement after the command was written: `refund_outcome_unknown`, record kept, never sent again.
- Out of time before anything was sent: `refund_not_sent` instead of `no_reply`. The till reads that as a plain refusal.
- Payments are unchanged.

**Risk.** A terminal that really did nothing now leaves an open refund. A manager checks the terminal and closes it on the till, or refunds on the terminal.

**Tests.** `TestRefundWithoutAcknowledgementIsNeverSentAgain`, red first: `want declined "refund_outcome_unknown", got ... "no_reply"`. `TestRefundOutOfTimeBeforeSendingSaysNotSent`. Simulator only, no real terminal.

Independent review: pending.

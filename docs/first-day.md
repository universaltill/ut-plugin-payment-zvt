# First day with a new card terminal: set-up and test sheet

For the shop, about 45 minutes. German: [first-day.de.md](first-day.de.md). Written for a portable Android terminal with ZVT over Wi-Fi beside an Android
till; other ZVT terminals work the same way, menu names differ. The plugin has only been tested with simulators. No certification or approval is claimed.
**Only the shop owner uses a real card.** Every payment here is real money until it is reversed.
Do it before the shop sells with this till: every test sale is recorded like any other sale.

**Have ready:** terminal charged and already activated by its provider, its menu PIN, the ZVT password if it has one, paper roll, access to the router, one card, this sheet.

For every day after this one: the one-page [staff card](staff-card.md).

## 0. Before the day (till, 10 min, no terminal needed)

- [ ] Till version 0.47.0 or later (Settings shows it).
- [ ] Plugins > Open Plugin Store > **ZVT Card Terminal**, version 0.2.3 or later: Download, then Install.
- [ ] Plan B: Settings > Payments > Card readers > **Add your own terminal**, name for example "Terminal by hand". Staff use it if the link between till and terminal fails. After that Pay has these buttons. **Card (ZVT terminal)**: the connected terminal. **Card reader**: the terminal by hand. **Card by hand**: only a manager, with the PIN, for one sale, if the other two do not work. There is no plain **Card** button. If there is one, switch it off: Settings > Payments > "Keep the plain Card button beside a connected card terminal". Ring up something, tap Pay and **Card reader**: the question "Which reader?" must appear. Then tap "Choose another method" and New sale. If there is no Card reader button, call us. If the names differ on your till, correct the staff card.
- [ ] From the provider, in writing: terminal ID (TID), port for the till connection (ZVT), ZVT password, menu PINs, hotline, and whether cancellation (Storno) and refund (Gutschrift) are allowed.
- [ ] The provider's automatic day end: off, or its time is known. It must not run while the shop is open.
- [ ] Diagnostic mode: we give you a code. Enter it under Settings > Diagnostic mode just before the tests, so that we can see the technical part.
- [ ] A paper list for refunds made by hand on the terminal: date, time, sale receipt number, amount, terminal slip number, name of the manager.
- [ ] The staff card is printed, with the phone numbers filled in.

## 1. Network (10 min)

1. Terminal and till join the same shop Wi-Fi (not the guest Wi-Fi, not mobile data).
2. Terminal: read its IP address in the network settings. Router: reserve this address for the terminal, so it stays the same tomorrow.
3. Terminal menu for the till connection (often "Kasse" > "ZVT-Einstellungen"): ZVT over network on. **Read the TCP port.** 20007 and 20011 are usual.
4. Leave the terminal on its payment screen. Tip function off for now.

## 2. Till (5 min)

Plugins > ZVT Card Terminal > **Settings**: address, port, name; password only if the terminal has one; "Print card slips on the till" off. Save.

## 3. Tests: one after the other, write down what you see

Stop at the first result marked **STOP** and call us. Never repeat a payment while the till says it is not confirmed.

| # | Do | Expected | Result, time, receipt no. |
|---|---|---|---|
| 1 | Sell for 0.01. (If the terminal refuses so small an amount: 1.00.) | Terminal shows the same amount. Till: paid. Terminal prints. | |
| 2 | Refund sale 1 on the till. | Terminal asks for the card, the till shows the refund. If the terminal refuses refunds (usual with a girocard): write down its text, cancel (Storno) on the terminal, write it on the paper list, and pay nothing back for this sale again. A manager records it on the till at once: open sale 1 in the Journal, tap Refund **only to open the screen**, then **Already paid back on the card terminal** and **Record as paid back**. Never tap the Refund button on that screen. The terminal must stay quiet. If the till does not record it: call us. | |
| 3 | Sell for 1.00, cancel on the terminal. | Till: cancelled, nothing charged, basket still there. | |
| 4 | Pay again, press Cancel on the till. | Terminal stops, basket still there. | |
| 5 | Terminal screen off for 6 minutes, then pay. | Terminal wakes up and shows the amount. If not: wake it by hand, pay again, write it down. | |
| 6 | Two payments of 1.00 directly one after the other, the second with a girocard. Do not cancel or refund the second one: it is needed for row 12. | Both paid, two receipts. | |
| 7 | Terminal off, then pay. | Till: card reader not connected, nothing charged. | |
| 8 | **Cut network.** Start 1.00. When the terminal asks for the card, switch off the **till's** Wi-Fi, then hold the card to the terminal. | Till: may have been charged, do not take another payment. It must **not** say "declined" or "paid". (STOP if it does.) | |
| 9 | Wi-Fi on. Wait until the terminal shows its normal screen, then one more minute. Look at the slip **and** the journal: was the payment made, or taken back by the terminal? | Slip and journal agree, and the answer is clear. Write down which, and after how many seconds. A manager then follows "If a payment is not clear" below. | |
| 9a | **Taken back by itself.** Sell for 2.00 with Split: 1.00 by card, paid; then the second 1.00 by card, cancel it on the terminal. | The terminal takes the first 1.00 back by itself, once (slip: Storno). If the till reports a payment that is not confirmed: keep both slips and write down their receipt and trace numbers. (STOP if the first 1.00 stays charged and the till says nothing, or if it comes back twice.) | |
| 9b | On the terminal, cancel (Storno) the first payment of 9a once more, by its receipt number. | The terminal refuses, because it is already cancelled. Write down its text and code. (STOP if it accepts: call us.) | |
| 10 | Day end on the terminal. Compare its total with the till's card total. | Equal, or every difference is explained: a Storno made by hand in row 2 that no manager recorded on the till, or the payment of row 8 if the till has not recorded it. | |
| 11 | Next morning: both on, no settings touched, pay 0.01. | Paid. If not: has the terminal's address changed? | |
| 12 | **Refund after the day end.** Next morning, with a girocard: a manager refunds the second payment of row 6 on the till, once. | Either the terminal refunds it to the card: done. Or it refuses: the till says that the refund was declined and records nothing. Write down the terminal's text and code. Look at its slips, its journal and the day-end report (after a day end the journal can be empty, which proves nothing): they must show no refund (Gutschrift) and no cancellation (Storno) of this payment. If that is not clear: no cash, call us. Only when it is clear that no money went back, on the same screen choose **Refund to: Cash**, tap Refund once and, only after the till has recorded the return, take 1.00 out of the drawer. Keep the terminal's slip with the receipt. The till records one return, and its receipt is signed like every other. (STOP if the terminal shows a refund although the till said declined. If the till says "not confirmed": no cash, follow "If a refund is not confirmed" below.) | |

Afterwards cancel or refund every test payment that is still open (not the second one of row 6 before row 12), and check it on the terminal's journal.
**Never both:** a payment that was cancelled on the terminal must not be refunded on the till with the card or in cash as well. Write its receipt number down for us.

**Write down also:** terminal model and software version, terminal ID (TID), IP address, port, who the provider is, whether slips and receipt numbers start again at 1 after the day end
(needed before the till may cancel payments by itself), photos of any error text. Never photograph a card or a full card number.

## 4. Can the shop start?

| Result | Decision |
|---|---|
| Rows 1, 3, 4, 6, 7, 8, 9 and 10 as expected | **Yes**, start. Row 11 follows the next morning, before opening. |
| Row 2: the terminal refuses refunds, but a cancellation (Storno) on the terminal works | Yes, but **only a manager refunds**. Before each refund the manager checks the paper list, the terminal's slips and journal, and this sale on every till: if anything was already returned, in cash too, no Storno and no cash, call us. After a Storno by hand: write the slip number on the list, record it on the till at once as in row 2 (only on the main till, for a sale made there), never tap the Refund button on that screen, give no cash for it, and send us the list the same day. |
| Row 5: the terminal does not wake up by itself | Yes. Staff wake it before each payment. |
| Row 9: slip and journal do not agree, or the answer is not clear | **No.** |
| Row 9a: the till **reports** the payment as not confirmed | Yes, but no split payments with two cards until we have answered, and a manager looks at Settings > Payments > **Payments needing attention** every evening. The till also takes a payment back by itself when it cannot complete a paid sale. |
| Row 9a: the first 1.00 stays charged and the till says nothing, or it comes back twice | **No.** |
| Row 9b: the terminal accepts the second cancellation | **No.** The customer could get the money back twice. |
| Any **STOP**, an amount that differs, two charges for one payment, or a full card number on a slip | **No.** Use the terminal by hand (plan B on the staff card) and call us. |
| Row 11: no connection in the morning | Start with plan B. Check the address of the terminal, then call us. |
| Row 12: the till says declined, and the refund in cash works | Yes. For a real customer: as on the staff card, a manager checks first, then cash once. |
| Row 12: the terminal refuses, but the till does not record the return in cash | Yes, but give no cash, do not try again, and call us. No refund on the till after the day end until we have answered. |
| Row 12: the terminal refuses, but the till says "not confirmed" | Yes, but no refund on the till and no cash after the day end until we have answered. |

**Send us the same day:** this sheet, filled in (a photo is enough); photos of the slips of rows 1, 2, 8, 9a and 9b and of the day end (the slip of row 12 follows the next day); and **Report an issue** in the till's menu, with "card terminal
test" as text, so that we get the technical part. Slips may show the last four digits of a card, never more.

## If a payment is not clear

For a manager. The till says "The card may have been charged". After a lost connection the till cannot find out by itself: only the terminal knows. Until you know, take no money for this sale, not by card and not in cash.

1. Tap Pay again **once** (the same button, **Card (ZVT terminal)**), only if nobody has done it before, nobody has taken money for this sale another way and nobody has typed anything into the terminal. If the terminal then asks for the card, it is this payment:
   finish it there. If the till now says paid, you are done. If it is still not clear: no further tap.
2. Wait until the terminal shows its normal screen, then one more minute. Read the slip **and** the journal. After a day end the journal can be empty, which proves nothing.
3. Write down the goods, the amount and the terminal's receipt number. The till does not keep the goods.
4. **Surely paid, and not taken back:** do not charge again. Tap **New sale**. The till then says "Check with your payment provider and refund it there if needed": **do not refund it**, the customer has paid for these goods. Ring up the same goods. Tap Pay and **Card reader**, and choose the terminal by hand (plan B). The till asks you to type the amount into the terminal: **type nothing there**, the customer has already paid.
   Tap **Paid**. Then open Settings > Payments > **Payments needing attention** and choose **Mark as handled** for the old payment, with the terminal's receipt number as the note. The till asks for a manager PIN. **Not "Ask the provider":** if that finds the payment paid, the till sends the money back.
5. **Surely not paid, or taken back by the terminal:** tap **New sale**, choose **Mark as handled** for the old payment, then ring up the goods again and take the payment anew.
6. **Anything else:** take nothing, record nothing, call us.

The same steps apply if the till was restarted during a payment. The sale on the screen is then empty, so step 1 is not possible: begin with step 2. The till's own text says that New sale clears the sale: only a manager does that, and only in this order.

## If a refund is not confirmed, or the till refuses to send it again

The till says that the refund is not confirmed, or "This refund was not sent. An earlier refund of this sale was never confirmed".
The second one also comes after a manager has entered that nothing was refunded: this version of the plugin still counts the unclear refund and refuses a new one.
These steps need till v0.46.0 or later (Settings shows the version). On an older till go to step 7 at once.
**After a payment was cancelled by hand on the terminal, never refund it on the till**, not to the card and not in cash: the customer would be paid twice. Only step 6 records it.
**If anything here is not clear, go to step 7. A customer who waits is better than a customer who is paid twice.**

1. **Give no cash and start no other refund.** If the till says "not confirmed", tap Refund again **once**, on the same screen and with nothing changed. Do this only if nobody has tapped it
   again before, and nobody has done anything for this payment on the terminal by hand. **Never tap it a further time: that can start a new refund on the terminal.**
   If the till now says refunded, you are done. If the terminal asks for the card after this tap, it is this refund: finish it there. Then go on with step 2.
2. Look at the terminal's screen. If it still asks for the card or is working, the refund can still go through: finish it or cancel it there. Wait until the terminal shows its normal
   screen, and then one more minute.
3. Look in the terminal's journal **and** at its slips for a cancellation (Storno) of this payment's receipt number, and for any refund (Gutschrift) of this amount since the payment.
   **The time does not matter**: somebody may have done it by hand earlier or later. After a day end the journal can be empty, which proves nothing: use the slips and the day-end report.
   - There is one, and it is surely for this payment: go to step 6.
   - There is one you cannot explain, the terminal took it back itself afterwards, or the slips do not show it clearly: go to step 7.
   - There is surely none: go on.
4. Look at this sale on **every** till: was it already returned, in cash too? If yes, go to step 7.
5. Make the refund **once** on the terminal, for exactly the amount the till was asked to refund. The whole payment, on the same day and before the terminal's day end: cancel it (Storno)
   with the receipt number of the payment. In every other case: refund (Gutschrift), with the customer's card. Keep the slip. If the terminal refuses, go to step 7.
   **From here on never tap Refund for this sale again, on any screen or till, even if the till's own text says so.** The same person goes straight on to step 6 with a manager.
6. A manager opens Settings > Payments > **Payments needing attention** on the same till and enters what the terminal now shows as refunded for this payment, in total. A cancelled
   payment counts with its whole amount. If a 0 was entered before: open **Refunds a manager decided** at the end of that list and enter the new total there.
   The till then records the return and sends nothing to the terminal.
7. Refund nothing and enter nothing. Write down the texts, the times and the receipt number, keep the slips, and call us.

## If it does not connect

| Till says | Check |
|---|---|
| Card reader not connected | Terminal on? Same Wi-Fi? Address and port exactly as on the terminal? Router keeps Wi-Fi devices apart ("client isolation", guest Wi-Fi)? |
| Busy | Another till or a person is using the terminal. Finish there, wait half a minute. |
| Card payment service refused this till's connection | ZVT password. |

More: [troubleshooting.md](troubleshooting.md). The long technical test: [real-terminal-test-plan.md](real-terminal-test-plan.md).

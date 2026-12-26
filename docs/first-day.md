# First day with a new card terminal: set-up and test sheet

For the shop, about 45 minutes. German: [first-day.de.md](first-day.de.md). Written for a portable Android terminal with ZVT over Wi-Fi beside an Android
till; other ZVT terminals work the same way, menu names differ. The plugin has only been tested with simulators. No certification or approval is claimed.
**Only the shop owner uses a real card.** Every payment here is real money until it is reversed.
Do it before the shop sells with this till: every test sale is recorded like any other sale.

**Have ready:** terminal charged and already activated by its provider, its menu PIN, the ZVT password if it has one, paper roll, access to the router, one card, this sheet.

## 1. Network (10 min)

1. Terminal and till join the same shop Wi-Fi (not the guest Wi-Fi, not mobile data).
2. Terminal: read its IP address in the network settings. Router: reserve this address for the terminal, so it stays the same tomorrow.
3. Terminal menu for the till connection (often "Kasse" > "ZVT-Einstellungen"): ZVT over network on. **Read the TCP port.** 20007 and 20011 are usual.
4. Leave the terminal on its payment screen. Tip function off for now.

## 2. Till (5 min)

Settings > Plugins > ZVT Card Terminal: address, port, name; password only if the terminal has one; "Print card slips on the till" off. Save.

## 3. Tests: one after the other, write down what you see

Stop at the first result marked **STOP** and call us. Never repeat a payment while the till says it is not confirmed.

| # | Do | Expected | Result, time, receipt no. |
|---|---|---|---|
| 1 | Sell for 0.01. (If the terminal refuses so small an amount: 1.00.) | Terminal shows the same amount. Till: paid. Terminal prints. | |
| 2 | Refund sale 1 on the till. | Terminal asks for the card, the till shows the refund. If the terminal refuses refunds: write down its text and cancel (Storno) on the terminal. | |
| 3 | Sell for 1.00, cancel on the terminal. | Till: cancelled, nothing charged, basket still there. | |
| 4 | Pay again, press Cancel on the till. | Terminal stops, basket still there. | |
| 5 | Terminal screen off for 6 minutes, then pay. | Terminal wakes up and shows the amount. If not: wake it by hand, pay again, write it down. | |
| 6 | Two payments of 1.00 directly one after the other. | Both paid, two receipts. | |
| 7 | Terminal off, then pay. | Till: card reader not connected, nothing charged. | |
| 8 | **Cut network.** Start 1.00. When the terminal asks for the card, switch off the **till's** Wi-Fi, then hold the card to the terminal. | Till: may have been charged, do not take another payment. It must **not** say "declined" or "paid". (STOP if it does.) | |
| 9 | Wi-Fi on. Look at the terminal's slip or journal: was the payment made, or taken back by the terminal? | Write down which, and after how many seconds. A manager closes it on the till with that answer. | |
| 10 | Day end on the terminal. Compare its total with the till's card total. | Equal. | |
| 11 | Next morning: both on, no settings touched, pay 0.01. | Paid. If not: has the terminal's address changed? | |

Afterwards cancel or refund every test payment that is still open, and check it on the terminal's journal.

**Write down also:** terminal model and software version, terminal ID (TID), IP address, port, who the provider is, whether slips and receipt numbers start again at 1 after the day end
(needed before the till may cancel payments by itself), photos of any error text. Never photograph a card or a full card number.

## If a refund is not confirmed, or the till refuses to send it again

The till says that the refund is not confirmed, or "This refund was not sent. An earlier refund of this sale was never confirmed".
The second one also comes after a manager has entered that nothing was refunded: this version of the plugin still counts the unclear refund and refuses a new one.

1. **Do not refund again on the till, and give no cash.**
2. Look in the terminal's journal or at its slips: is there a refund or a cancellation of this payment, with this amount and time?
3. **There is none:** make it once on the terminal, for exactly the amount the till was asked to refund. The whole payment, on the same day and before the terminal's day end: cancel it
   (Storno) with the receipt number of the payment. In every other case: refund (Gutschrift), with the customer's card. Keep the slip.
4. A manager opens Settings > Payments > **Payments needing attention** on the same till and enters what the terminal now shows as refunded for this payment, in total. A cancelled
   payment counts with its whole amount. If a 0 was entered before: open **Refunds a manager decided** at the end of that list and enter the new total there.
   The till then records the return and sends nothing to the terminal.
5. The terminal refuses too, or you are not sure what its journal shows: enter nothing, write down the text and the time, and call us.

## If it does not connect

| Till says | Check |
|---|---|
| Card reader not connected | Terminal on? Same Wi-Fi? Address and port exactly as on the terminal? Router keeps Wi-Fi devices apart ("client isolation", guest Wi-Fi)? |
| Busy | Another till or a person is using the terminal. Finish there, wait half a minute. |
| Card payment service refused this till's connection | ZVT password. |

More: [troubleshooting.md](troubleshooting.md). The long technical test: [real-terminal-test-plan.md](real-terminal-test-plan.md).

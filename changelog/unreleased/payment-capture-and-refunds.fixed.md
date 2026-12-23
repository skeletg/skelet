- **An order authorized after checkout is captured when it ships.** A hold confirmed by a
  passed 3DS challenge or by the gateway's webhook moved the order to authorized without
  reaching the payment ledger, so the capture at fulfillment was refused as an over-capture
  and the goods left unpaid. The hold is now recorded when it is confirmed, once, however
  often the gateway reports it. An order already in that state has its hold recorded the
  first time a capture needs it.
- **A refund to a new gift card returns only money that came in.** It was measured against
  the order total, so an order nobody had paid for yet could be refunded as a card for its
  full value. It now reaches what was captured plus what gift cards and store credit paid
  at placement - for a cash-on-delivery or bank-transfer order, record the payment first.
- **Refunding a purchased gift card revokes that card.** A card was only revoked once its
  whole order was refunded, so one refunded beside something the customer kept, or one of
  several, stayed spendable. Each refunded unit now takes its own card back.
- **Editing a paid order up reopens it for payment.** It stayed paid at the old total, which
  refused every further payment and let the added goods ship uncollected. It falls back to
  partially captured - or to unpaid, when gift cards and store credit had covered it - and
  the timeline says how much is left to collect.
- **Two payments on one order settling at the same moment can't leave a stale status.** A
  capture and a refund finalizing together each summed the ledger without the other.

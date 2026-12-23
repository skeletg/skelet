- **Orders left unpaid can be cancelled automatically.** An order holds its stock and spends
  its gift card, store credit and coupon before the payment is attempted, so a declined card
  or an abandoned bank page held them until someone cancelled the order by hand. *Settings →
  Sales → Orders → Cancel unpaid orders after (hours)* sets a limit per channel: an online
  payment still unpaid past it is cancelled and everything it held is released. Offline
  methods such as bank transfer and cash on delivery are left alone, and the payment
  provider is asked first, so a payment it reports as taken or still in progress is kept.
  Off by default (`0`).

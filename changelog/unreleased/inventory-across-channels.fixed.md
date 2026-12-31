- **An oversold product reads as out of stock, not as unlimited.** A location whose holds exceeded its stock
  subtracted from the channel's total, and a total below zero reached the storefront as `-1`, which means "not
  tracked": the product page showed it in stock and the cart let any quantity through. Each location now counts for
  what is free there and never less than zero, in flat mode too.
- **Orders placed at the same moment no longer fail on a deadlock.** Two orders with the same products in a different
  line order, two channels drawing the same locations down in opposite priority, or a placement meeting a cancel, a
  shipment or a transfer could each hold a stock row the other was waiting for. Postgres ended one of them a second
  later and the shopper read "internal error" for a cart that was in stock. Every write over several stock rows now
  takes a lock per product first, in one order.
- **A channel's availability follows its locations.** Adding a location to a channel, removing one, or switching a
  location on or off moved no stock, so nothing told search, the cached product pages or the back-in-stock list:
  each product kept its old answer until it next sold or was counted. A new internal event,
  `inventory.channel_availability.changed`, now re-indexes the products stocked there, purges or rebuilds their
  pages under the stock-change cache settings, and notifies the shoppers waiting for them on that channel.
- **The channel's Inventory locations pane can no longer wipe the list it has not loaded.** While the channel's
  assignments were loading, or after the read failed or was refused, the pane showed "No locations assigned" with a
  working Add - and one click replaced the channel's whole list with that one location. It now waits for the list,
  shows a failed read as that, and stages every add, move and remove for the page's Save, whose dialog shows the
  list before and after. The edit controls need `inventory.manage` on that channel.

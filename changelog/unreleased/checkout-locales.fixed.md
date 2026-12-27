- **An order names what was bought, not its SKU.** A cart line stored the SKU where a name goes and the cart page
  looked the real one up as it rendered, so placed orders, their emails and their invoices printed SKUs. Lines now
  carry the product's name and the option wording in the language the order was placed in (a draft order: the
  customer's), falling back to the default locale's. Saved-for-later items and lines added by an order edit follow.
- **The storefront order page no longer shows the operator's timeline.** `Order.events` on the storefront API
  returned every dashboard entry - hold reasons, risk scores, gateway errors, admin emails. It now returns the
  buyer's: placed, status changes (`order_<status>`), shipments, returns and refunds, each with a neutral message.
- **Prices and dates on a Next storefront follow the page's language.** `nextjs-vetrina` formatted every price and
  date as English whatever the locale; statuses, order events and the checkout's requirement wording were printed
  as the backend's English too. They now read from the theme's messages, keyed by the stable code each carries.
- **`pickupLocations` answers for the request's channel.** The storefront query and the built-in pickup carrier
  listed every pickup-enabled location of the install, another channel's included.

- **A card gateway can be offered in the Next storefront's checkout.** `@skelet/storefront-core`
  filtered every checkout down to offline methods, so an installed gateway was never listed and
  `placeOrderAction` refused its slug. `checkoutPaymentMethods` now answers every method the
  channel takes, and the template offers a gateway when its payment UI is registered or
  `PAYMENT_HOSTED_GATEWAYS` names it - see [docs/plugins.md](../../docs/plugins.md). A storefront
  forked earlier that lists `checkoutPaymentMethods` as it comes now lists gateways too, and
  should filter the way `checkout/payable.ts` does.
- **The Astro storefront no longer places a card order nobody can pay.** It listed every method
  the channel takes, placed the order and said "Thank you" without running the gateway's step. It
  now offers and accepts offline methods only.
- **A backend outage is no longer served as a 404.** `resolveRoute` and `getCollection` turned
  any failure into "nothing here", and a statically rendered page kept that 404 for its five
  minute window. Both now throw when the backend can't answer, so the page errors and is not
  cached.
- **A masquerade can't turn into another customer's session.** Opening a masquerade link left any
  refresh token already in the browser in place, and the storefront traded it for that account's
  session when the masquerade token neared its expiry, with the banner still up. The link now
  drops it, the proxy never refreshes under a masquerade token, and signing out or in clears the
  masquerade marker.
- **Cached storefront reads are shared between shoppers on every route.** A cached read carried
  the shopper's address, browser and visitor id, and Next keys its data cache on every request
  header, so outside the statically rendered pages each visitor got cache entries of their own.
  Cached reads now carry none of them.

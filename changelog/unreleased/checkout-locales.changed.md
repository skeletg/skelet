- **`formatPrice` and `formatDate` in `@skelet/storefront-core/format` take the locale as a required argument.** The
  old `"en"` default is what printed English prices on every other language's pages, so a forked storefront now
  fails typecheck at each call that doesn't say which locale it is formatting for - pass the page's
  (`useLocale()` / `getLocale()` in a Next storefront).
- **The checkout error-code map moved** from `@skelet/storefront-core/checkout/actions` to
  `@skelet/storefront-core/checkout/codes` (`checkoutCodeKey`), so client components can read it. The cart
  estimate's shipping options carry `carrierSlug` and `code`.
- **An order's packages keep the delivery and method names in the order's language**, as its lines now do. The
  dashboard shows them as the shopper chose them.
- **The docs no longer promise per-locale settings.** A setting resolves default → channel; a write naming a locale
  was always refused. `docs/channels.md`, `docs/concepts.md` and `docs/settings.md` said otherwise.

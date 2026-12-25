- **An admin with two-factor on can sign in with a password again.** The sign-in page read the
  `TOTP_REQUIRED` code off a field Apollo Client 4 no longer has, so the code prompt never opened
  and the page said "Sign-in failed".
- **A business error that mentions "expired" no longer repeats the mutation.** The dashboard took
  any error whose message matched "expired", "jwt" or "invalid token" for an ended session,
  renewed it and sent the operation again - "gift card has expired" included. It now reads the
  backend's `UNAUTHENTICATED` code.
- **Going offline no longer signs the admin out.** A session refresh that couldn't reach the
  server, or met a 502 or a rate limit, cleared the session and whatever was staged on the page.
  Only the server refusing the refresh token does that now.
- **Money is entered and shown in the currency's own decimals.** Product prices, special and
  compare-at prices, cost, tier prices, per-channel prices, variant prices, shipping rates and
  their subtotal tiers, cart and offer line prices, shipment insurance and the promotion
  simulator multiplied by 100 whatever the currency, so 500 typed on a yen channel was stored as
  50000. They now use the channel's, product's or order's currency, and the number inputs step by
  its smallest unit.
- **One plugin can't blank the dashboard or a list.** A plugin registration a registry refuses - a
  duplicate id, a bad key - threw while the app loaded, before any error boundary existed. In a
  production build it is now logged and skipped; development still throws. A plugin's list column,
  row action or mass action that throws costs its own cell or menu item instead of the whole
  Products, Orders or Customers list.
- **The flow, experiment, signup form, web form, email and email block editors review before they
  save.** Their Save wrote at once; it now opens the same before → after dialog as every other
  detail page.

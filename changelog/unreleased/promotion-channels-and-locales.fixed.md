- **A promotion made in the dashboard can belong to a channel.** The rule form never sent a channel and had nowhere
  to pick one, so every rule made there ran on every channel, and an admin scoped to channels got an empty list and
  a refused create. The form now has a channel picker, limited to the channels the admin may manage promotions on,
  and the list shows each rule's channel.
- **The promotions page follows the channel picker.** The rule list, the performance figures, the rule page's chart
  and the home widget ignored the channel in view. They now show that channel's rules and the global ones, counting
  only its orders; with no channel picked they cover every channel the admin may view.
- **Money on the promotions pages is never added across currencies.** Discount and revenue totals summed euro and
  dollar orders into one bare number. Each figure is now per currency (`€43.00 · $7.00`), and the chart asks for a
  channel when the orders in view are in more than one.
- **The cart and the checkout show a promotion's translated label.** A German label showed on the product badge and
  in the offers list while the cart returned the untranslated one. The label, the terms and the pill text are now
  read the same way everywhere, down one ladder: the page's locale, its language (`de-at` reads `de`), the
  channel's default, the install's default, then the rule's own.
- **A product wears a promotion's badge only where the promotion runs.** A rule held to certain channels with
  `core.channel_in`, or outside its `core.schedule` window, still put its badge on products. Badges are now decided
  the way the cart decides them, nested `all_of` / `any_of` / `not` included, on product pages and listings alike.
- **A schedule that names no timezone runs on the channel's clock** (`general/store_information/timezone`), UTC
  where the rule has no channel. It used the server's.
- **The cart offers a free gift only when the order will include it.** A gift whose product is not listed,
  purchasable and in stock on the cart's channel was promised in the cart and then left off the order.
- **A cart counts a signed-in shopper's redemptions the way checkout does** - by the account and its email - so a
  per-customer limit no longer lets a code apply in the cart and then refuses it at placement.
- **The promotion simulator runs on a channel.** It built a cart with no channel, so a rule belonging to a channel
  never appeared and a `core.channel_in` rule read as not matching. It now runs on the channel in view, or asks for
  one, and formats the result in that channel's currency.
- **An end date, a start date or a cap can be taken off a rule.** Emptying the field in the dashboard saved nothing,
  because the API reads an absent value as "leave it". `updatePromotionRule` takes `clearValidFrom`, `clearValidTo`,
  `clearMaxUses` and `clearPerCustomerLimit`, and the form sends them.
- **A rule's coupon codes are read only by those who manage it.** `PromotionRule.codes` answered anyone with
  `promotions.view`; it now takes `promotions.manage` on the rule's channel.
- **A translation is saved only for a locale the install has**, under its lowercase code, by an admin whose grant
  reaches that locale. `DE` was stored apart from `de` and never read, and a locale nobody registered was accepted;
  a migration lowercases the stored codes, keeping the newer row where two collide.
- **The move controls on the promotions list show only to admins who can reorder.** Reordering renumbers every
  rule and takes `promotions.manage` on every channel, so a channel admin's click was refused. Rules an admin cannot
  manage are no longer selectable for bulk actions either.
- **A slug two rules of a channel would share is refused as `PROMOTION_SLUG_TAKEN`** on update too. Renaming a rule
  to a taken slug, or moving it to a channel that has it, returned an internal error.
- **A code reserved for another email is refused in words.** The shopper read `promotion: code_email_restricted`;
  `@skelet/storefront-core` now maps `PROMOTION_CODE_EMAIL_RESTRICTED` to a message of its own.
- **`nextjs-vetrina` words coupons in German.** `messages/de.json` had no coupon form, no coupon errors and no
  coupon lines for the checkout, so a German cart read English.

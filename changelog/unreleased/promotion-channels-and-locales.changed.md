- **A coupon code is unique per channel, not across the install.** Two channels can each run `WELCOME10`. A global
  rule's code is still taken everywhere, and a clash answers `PROMOTION_CODE_TAKEN` - on creating, renaming,
  generating and importing a code, and on moving a rule to a channel, or to every channel, where one of its codes
  is in use. `promotion_codes` gains `channel_id`, kept equal to its rule's by the database.
- **A rule holding a money amount must belong to a channel.** "Spend 50" and "5 off" are numbers in one currency,
  so creating such a rule with no channel, or changing the channel, conditions or actions of one so it ends that
  way, is refused with `PROMOTION_AMOUNT_NEEDS_CHANNEL`. Rules already stored that way keep firing; the dashboard
  marks them "Needs a channel". Percentages, free shipping and gifts can stay on every channel.
- **A per-customer limit counts per channel.** "Once per customer" on a rule that runs everywhere is once on each
  channel: only redemptions on orders of the cart's channel count.
- **An admin scoped to channels sees the global rules, read-only.** Holding `promotions.view` on any channel now
  lists and opens the rules that run on every channel, since they discount that channel too. Changing one still
  takes `promotions.manage` on every channel. The rule page opens with `promotions.view` and is read-only for
  whoever cannot manage the rule; creating one still takes `promotions.manage`.
- **Money amounts on the rule form are typed in the channel's currency** - `50.00`, not `5000` - once the rule has
  a channel. What is stored is unchanged.
- **`nextjs-vetrina`'s coupon messages are keyed by reason.** `cart.coupon.noLongerValid` and
  `checkout.noLongerValid`, which wrapped the backend's English sentence, are replaced by
  `cart.coupon.invalidated.*` and `checkout.invalidated.*`, and the `giftNudge` tag is `<gift>`, filled with the
  gift's name. A storefront forked from the template keeps working as it is; to pick the change up, take the two
  components and the message keys.

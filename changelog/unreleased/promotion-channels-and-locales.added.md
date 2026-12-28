- **A badge's pill text can be written per locale**, beside the label and the terms, in the header's locale on the
  rule page (`UpsertPromotionRuleContentInput.pillText`, `PromotionRuleContent.pillText`). A translation no longer
  needs a label: each of the three falls back on its own.
- **Why a code stopped discounting a cart is a code.** `AppliedPromotionCode.invalidatedCode` on the storefront API
  is `UNAVAILABLE`, `EXPIRED`, `USAGE_LIMIT_REACHED`, `EMAIL_RESTRICTED` or `NOT_QUALIFYING`, empty while the code
  still applies. `@skelet/storefront-core/promotions/applied-code` turns it into a message key
  (`invalidatedMessageKey`, `INVALIDATED_MESSAGE_KEYS`), and `nextjs-vetrina` words each in English and German.
- **A free gift has a name.** `PromotionFreeGift.name` is the product's name in the request's locale, and the
  storefront shows it where it showed the SKU.
- **Promotion analytics per currency and per channel.** `discountByCurrency` and `orderRevenueByCurrency`
  (`PromotionCurrencyAmount { currency, cents }`) on the three analytics types, and a `channelId` argument on
  `promotionRules`, `promotionAnalytics`, `promotionAnalyticsTotals` and `promotionAnalyticsDaily`.
- **`PromotionRule.canManage` and `needsChannel`** - whether the caller may change the rule, and whether it is a
  rule on every channel still holding a money amount.
- **`PromotionSimulationInput.channelId`** - the channel a simulated cart is on.
- **A promotion condition or action can mark a parameter as money**: `"x-widget": "money"` on the property in its
  params schema, with `"x-money-when"` for one that is an amount only for some value of a sibling. The dashboard
  takes it in the channel's currency and core holds the rule to a channel. Core's own types are marked; a plugin's
  unmarked type behaves as before.

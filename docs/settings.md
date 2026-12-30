# Settings

Every configurable knob in the store: where it lives, what scope it can be set at, and what
happens when it isn't set.

Settings are edited on the **Settings** page in the admin. They are also the mechanism
behind a lot of things that don't look like settings - search tuning, checkout behaviour,
retention windows, feature switches - so this page doubles as a map of what is tunable
without a deploy.

## How a path is built

Every setting has a three-part path:

```
section / group / field
     │       │       └── the input itself
     │       └────────── the fieldset it renders in
     └────────────────── the tab in the left nav
```

So `outreach/forms/enabled` is the *Enabled* field, in the *Signup Forms* group, on the *Outreach* tab.
The path is the identity of the setting - it is what appears in the reference below, what
the API takes, and what stays stable if a label is reworded.

## Scope, and how a value resolves

A setting resolves over two levels, the more specific winning:

```
default  (no channel)   ← the base value
  └─ channel            ← overrides the base for one channel
```

There is no locale level. A setting reads the same in every language a channel sells in, and
a write that names a locale is refused. Shopper-facing wording that differs by language is
translated on the thing it names - see [channels.md](channels.md#checkout-wording-per-locale)
for the checkout's.

Nothing set at a level means it falls through to the level above, and past the base level it
falls back to the **default** shipped in code - which is the *Default* column in the
reference.

Not every setting is overridable. The **Scope** column says which:

- `global` - settable only at the base level. Things that must be true install-wide. If the
  admin won't let you change a setting while a channel is selected, this is why: switch the
  header to Global scope, and understand you are changing it everywhere.
- `channel` - overridable per channel.

A setting that doesn't declare its own scoping inherits from its group, then its section,
then defaults to `global`. The reference resolves that inheritance for you, so the column is
the effective answer rather than the raw declaration.

**Locale is not a scope of its own.** There are only two scope kinds, `default` and
`channel`, and a locale is an optional refinement *inside* channel scope. A value at the
base level may not carry one at all - that's rejected, not ignored - so a `global` setting
can never vary by language. And there is no way to say "this value, in German, everywhere":
you set it per channel, on each channel that serves German.

Worth pinning down because [permissions](permissions.md) use the word differently - there,
locale really is an independent axis, and a grant of `(any channel, de)` is valid and means
German content on every channel. Same vocabulary, different shape.

For how channel scope works more broadly, see [channels](channels.md).

## Types

Most types are self-explanatory (`string`, `int`, `bool`, `select`). Four are worth knowing:

- **`secret`** - encrypted at rest and masked by the admin API, so the form shows an empty
  field even when a value is set and saving it empty leaves the stored one alone rather than
  clearing it. Gateway keys and the like. Defaults show as `-` here because printing one
  would publish a credential. Encryption needs a configured key; without one (dev) the value
  is stored as plaintext, which is why production boot refuses to start without it.
- **`json`** - any structured value, stored canonicalised, so what you read back is
  whitespace-normalised rather than byte-identical to what you typed.
- **`image`** - either a plain URL or a reference into the media library; opaque to the
  backend.
- **`multiselect`** and **`select`** - options can come from a static list or be generated
  at read time from the database (customer groups, for instance), so the choices you see
  depend on your data.

## Public settings

Settings marked **Public** in the reference are served by an *unauthenticated* query,
because the storefront needs them before anyone signs in - branding, currency display, which
features are switched on. That is a meaningful slice of the registry, so treat the Public
column as the list of values visible to the entire internet.

Never put a credential in one. `secret` and `public` are independent flags, and the public
query filters on `public` alone - it does not exclude secret-typed settings, and the masking
that hides them happens in the admin layer rather than underneath. A setting marked both
would therefore serve its decrypted value to anonymous callers.

That combination is now **rejected at startup**: the registry check refuses to validate a
definition that is both, so the server fails to boot with the offending path named rather
than quietly exposing it.

## Reference

Generated from the code-defined registry by `skelet gen`, so it lists what the running
server actually honours. Within a group, the order matches the admin's rendering order.

**What it does** is the setting's registry description, which is also rendered as help text
under the field in the admin. Descriptions are being backfilled, so where none is written
yet the column falls back to the label - useful for finding the knob, less so for
understanding it. If a row reads like a restatement of its own path, that's a description
waiting to be written rather than a setting with nothing to say.

<!-- BEGIN GENERATED SETTINGS -->
<!-- Generated by cmd/docsref via skelet gen. Edits here are overwritten. -->

235 settings in 14 sections.

### General

**Store Information**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/store_information/support_phone` | Served to storefronts over publicConfig; the bundled one doesn't show it. | phone | channel | yes | - |
| `general/store_information/description` | A short line about the store. Served to storefronts over publicConfig; the bundled one doesn't show it. | textarea | channel | yes | - |
| `general/store_information/phone_mobile` | A second number, for stores that publish one. Served to storefronts; the bundled one doesn't show it. | phone | channel | yes | - |
| `general/store_information/currency_list` | The currency every stored exchange rate is quoted against, refreshed twice daily from ECB. Storefront prices come from each channel's own currency, not from here. | select | global | yes | `USD` |
| `general/store_information/working_hours` | Per-day opening times. Served to storefronts over publicConfig; the bundled one doesn't show them. | working_hours | channel | yes | `{}` |
| `general/store_information/timezone` | Sets the clock shown in the admin sidebar, and the day checkout counts delivery estimates from - an order placed late on Friday here counts from Friday. Report boundaries, scheduled jobs and stored timestamps are unaffected - those are UTC, or carry their own timezone. | select | channel |  | `UTC` |

**Security**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/security/admin_single_session` | Signing in revokes every other admin session for that account. Stops a shared login being used from two places, at the cost of forcing a re-login when someone moves between machines. | bool | global |  | `false` |
| `general/security/catalog_query_throttle` | Soft per-IP budget for storefront catalog queries. Past the budget requests are slowed rather than refused; past three times it they are refused outright. 0 disables both. | int | channel |  | `0` |
| `general/security/upload_budget_review_media` | How many review photos and videos one visitor may start uploading in an hour. Each one reserves space in the store before the review is submitted. Counted per visitor address, per channel. This limit applies whether or not RATE_LIMIT_ENABLED is set; a visitor past it is told to try again later. A change takes up to 15 seconds to apply. 0 removes the limit. | int | channel |  | `30` |
| `general/security/upload_budget_option_file` | How many files one visitor may start uploading to product options that take a file, such as artwork for a custom print, in an hour. Counted per visitor address, per channel. This limit applies whether or not RATE_LIMIT_ENABLED is set; a visitor past it is told to try again later. A change takes up to 15 seconds to apply. 0 removes the limit. | int | channel |  | `30` |
| `general/security/upload_budget_web_form` | How many files one visitor may start uploading to the file fields of web forms in an hour. Counted per visitor address, per channel. This limit applies whether or not RATE_LIMIT_ENABLED is set; a visitor past it is told to try again later. A change takes up to 15 seconds to apply. 0 removes the limit. | int | channel |  | `30` |
| `general/security/storefront_query_complexity` | The most fields one storefront API query may ask for; a larger one is refused before it runs. Raise it when a storefront's own queries are refused with COMPLEXITY_LIMIT_EXCEEDED. Values under 300 are ignored, since the bundled storefronts need that much. Takes effect within 15 seconds. | int | global |  | `300` |
| `general/security/require_email_verification` | Require verified email to sign in | bool | channel |  | `false` |

**URLs & Redirects**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/urls/auto_redirect_on_change` | Keeps old links working after a slug edit. Off means the previous URL 404s. | bool | global |  | `true` |
| `general/urls/redirect_type` | Automatic redirect type | select | global |  | `301` |
| `general/urls/url_template_fallback` | Off means the save is rejected instead, which catches a broken template rather than papering over it. | bool | global |  | `true` |
| `general/urls/redirect_retention_days` | Only auto-created redirects are pruned - ones you added by hand are kept. | int | global |  | `365` |
| `general/urls/variant_own_url` | Each variant becomes its own indexable page. More pages to crawl, but a shopper landing from search arrives on the exact one. | bool | channel | yes | `true` |

**Country Options**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/country/allowed` | Allowed countries | multiselect | channel | yes | - |
| `general/country/default` | Default country | select | channel | yes | - |
| `general/country/required_region` | Countries requiring a region/state | multiselect | channel | yes | - |
| `general/country/allow_optional_state` | Show optional state field | bool | channel | yes | `false` |
| `general/country/top_destinations` | Top destinations | multiselect | channel | yes | - |
| `general/country/eu_countries` | EU countries (VAT grouping) | multiselect | channel | yes | - |
| `general/country/phone_countries` | Any country takes every valid number, typed with + and its country code. Allowed countries only takes numbers from the countries above - every active country when none are picked - and a store with one country takes only that country's numbers. | select | channel | yes | `any` |

**Privacy**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/privacy/cookie_consent` | Ask first shows a banner and sets no analytics or advertising cookies until the visitor agrees, which the EU and UK require. Opt-out shows no banner and turns everything on, with a "Your privacy choices" footer link to switch it off and a browser's Global Privacy Control signal turning advertising off - the US model. | select | channel | yes | `opt_in` |
| `general/privacy/aggregate_counts` | On, Signals still counts cart changes, orders and revenue from visitors who haven't allowed analytics, with no cookie, no visitor id and nothing that names them, so they appear in totals but never on a profile, in a funnel or as a unique visitor. This rests on legitimate interest - mention it in your privacy notice. Off, nothing is recorded for them. | bool | channel | yes | `true` |

**Branding**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/branding/store_name` | The name transactional emails sign off with. Empty falls back to the channel's own name, which is the operator-facing label. Also served to storefronts, though the bundled one shows the channel name. | string | channel | yes | - |
| `general/branding/logo_url` | Shown at the top of every outbound email, and used in place of the store name wherever a storefront has a brand slot. | image | channel | yes | - |
| `general/branding/favicon_url` | The tab icon. A square PNG or ICO of at least 32x32; storefronts fall back to their own bundled icon when unset. | image | channel | yes | - |
| `general/branding/primary_color` | The dominant brand color - storefronts use it for buttons and other solid fills. Empty keeps their own palette. | color | channel | yes | - |
| `general/branding/secondary_color` | The accent beside it, for highlights and small emphasis rather than large areas. | color | channel | yes | - |

**Contact**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/contact/support_email` | The address to show customers when they need help - not the one mail is sent from. Served to storefronts; the bundled one doesn't show it. | string | channel | yes | - |
| `general/contact/email_from_address` | The From address on every email the store sends. It has to be one your mail provider will accept, or delivery fails. | string | channel |  | - |
| `general/contact/email_from_name` | The From display name shown beside the address. | string | channel |  | - |

**Legal**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/legal/terms_url` | Served to storefronts to link from checkout and the footer; the bundled one doesn't. | string | channel | yes | - |
| `general/legal/privacy_url` | As above - served, not linked by the bundled storefront. | string | channel | yes | - |

**Admin sign-in**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/admin_sign_in/oidc_enabled` | Offers admins a button that signs them in with an outside provider, as well as their password - Google, Microsoft, Okta or any other that speaks OpenID Connect. Register this store's sign-in page as the redirect address at the provider. | bool | global |  | `false` |
| `general/admin_sign_in/oidc_issuer` | The provider's issuer, as its discovery document names it - https://accounts.google.com, say. Changing it clears the client secret, so a secret meant for one provider is never sent to another. | string | global |  | - |
| `general/admin_sign_in/oidc_client_id` | Client ID | string | global |  | - |
| `general/admin_sign_in/oidc_client_secret` | Used only with an issuer set at the same level - a channel with its own issuer needs its own secret. | secret | global |  | - |
| `general/admin_sign_in/oidc_button_label` | Button label | string | global |  | `Sign in with your company account` |
| `general/admin_sign_in/oidc_email_domains` | Comma-separated. When set, an admin's provider account has to have an address the provider verified at one of these domains, checked when it's connected and at every sign-in. Each admin connects their own provider account under Preferences, signed in with their password - nobody becomes an admin, or reaches another admin's account, by signing in. | string | global |  | - |
| `general/admin_sign_in/oidc_enforces_mfa` | On, an admin whose sign-in the provider marks as multi-factor (an amr claim naming mfa, or two different methods) skips this store's own two-factor code. Off, or without that mark, admins with two-factor on enter their code after the provider, as after a password. | bool | global |  | `false` |

**Customer sign-in**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `general/customer_sign_in/oidc_enabled` | Offers shoppers a button that signs them in with an outside provider, as well as their password - Google, Microsoft, Okta or any other that speaks OpenID Connect. Register this store's sign-in page as the redirect address at the provider. | bool | channel |  | `false` |
| `general/customer_sign_in/oidc_issuer` | The provider's issuer, as its discovery document names it - https://accounts.google.com, say. Changing it clears the client secret, so a secret meant for one provider is never sent to another. | string | channel |  | - |
| `general/customer_sign_in/oidc_client_id` | Client ID | string | channel |  | - |
| `general/customer_sign_in/oidc_client_secret` | Used only with an issuer set at the same level - a channel with its own issuer needs its own secret. | secret | channel |  | - |
| `general/customer_sign_in/oidc_button_label` | Button label | string | channel |  | `Sign in with your account` |

### Sales

**Checkout**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/checkout/allow_guest` | Whether someone can complete checkout without an account. Off forces registration or sign-in before the order can be placed. | bool | channel | yes | `true` |
| `sales/checkout/min_order` | Orders below this merchandise total are refused at checkout. In minor units, so 2500 is $25.00. 0 disables the floor. | int | channel | yes | `0` |
| `sales/checkout/phone_field` | Whether the details step asks for a phone number the carrier or store can reach the shopper on. Required refuses the order without one. | select | channel | yes | `optional` |
| `sales/checkout/business_purchase` | Adds a Personal / Business switch to the details step. Business asks for the company name, and the tax ID and PO number below when they are on. | bool | channel | yes | `false` |
| `sales/checkout/tax_id_field` | The one tax ID a business purchase asks for when the company's country defines no company ID fields of its own. Set a country's own (a company registry number, a VAT number) on the country's page. | select | channel | yes | `optional` |
| `sales/checkout/po_number_field` | An optional purchase-order reference on business purchases, stored on the order for invoicing. The Purchase Order payment method is offered only on a business purchase while this is on, since it bills against that reference. | bool | channel | yes | `false` |
| `sales/checkout/pickup_by_someone_else` | Adds "Someone else will collect it" to pickup orders, with the collector's name. The payer's billing address is then required so the order still names who paid. | bool | channel | yes | `true` |
| `sales/checkout/pickup_requires_billing_address` | Off, a pickup order needs only a name, email and the store. On, the shopper also enters a billing address - some markets need one on every invoice. | bool | channel | yes | `false` |
| `sales/checkout/threshold_progress` | Shows how much more unlocks the minimum order or free shipping, with a link back to the cart, instead of only refusing the order. | bool | channel | yes | `true` |
| `sales/checkout/terms_consent` | Checkbox makes the shopper tick that they accept the terms before paying, which many EU markets need, and placement refuses an order sent without it. Notice shows a line saying placing the order accepts them. Off shows neither. | select | channel | yes | `checkbox` |
| `sales/checkout/shipping_taxable` | Shipping is taxed like a product line under the shipping tax class below. Turn it off where shipping is exempt. | bool | channel |  | `true` |
| `sales/checkout/shipping_tax_class` | The tax class shipping is taxed under. Empty matches only the rules that apply to every product. | string | channel |  | - |
| `sales/checkout/risk_hold_threshold` | Orders scoring at or above this are placed on hold for manual review instead of flowing straight to fulfillment. 0 disables the hold. | int | channel |  | `0` |
| `sales/checkout/address_validator` | Which validator checks checkout addresses. Options come from what is registered, so an uninstalled provider stops being offered. An unrecognised value is treated as no checking rather than failing checkout. | select | channel | yes | `basic` |
| `sales/checkout/address_validation_strict` | Reject checkout addresses the validator marks invalid | bool | channel | yes | `false` |

**Invoices and packing slips**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/documents/logo` | Printed at the top of invoices, packing slips and credit memos. Empty uses the logo under Branding. A PNG, JPEG, GIF or WebP from the media library prints; an SVG, or an image hosted elsewhere, is left off. | image | channel |  | - |
| `sales/documents/seller_details` | The lines under the store name on every document, one per line - the company's legal name, address, tax number and registry entry. Most countries require them on an invoice. Each order keeps them, and the footers below, as they read when it was placed. | textarea | channel |  | - |
| `sales/documents/invoice_footer` | Closes every invoice - payment terms, bank details, the registered office. On a business purchase, a note set on the buyer's country prints above it. | textarea | channel |  | `Thank you for your order.` |
| `sales/documents/packing_slip_footer` | Closes every packing slip, for the warehouse or the customer opening the parcel. | textarea | channel |  | `Contents checked by: ____________ …` |
| `sales/documents/credit_memo_footer` | Closes every credit memo, under its own line about where the money went and, on a business purchase, the buyer's country's note. | textarea | channel |  | - |

**Orders**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/orders/number_format` | How a new order's number reads, in capitals. {seq} is the count, {seq:6} the count padded to six digits, {yyyy} {yy} and {mm} the date it was placed and {channel} the channel's slug, with letters, digits and - _ . / # around them. Orders already placed keep their number, and a new one skips any number already given out. | string | channel |  | `ORD-{seq:6}` |
| `sales/orders/number_count` | One count runs across every channel, or each channel counts its own - which needs {channel} in the format, so two channels never give out the same number. | select | channel |  | `store` |
| `sales/orders/number_reset` | Every year starts the count at 1 on January 1st in the store's timezone - which needs {yyyy} or {yy} in the format, so a number is never given out twice. | select | channel |  | `never` |
| `sales/orders/cancel_unpaid_after_hours` | An order placed with a card or another online payment that is still unpaid this many hours later is cancelled, which puts its stock back on sale and returns any gift card or store credit it used. A payment that failed or was abandoned otherwise holds them for good. Orders paid by bank transfer, cash on delivery and other offline methods are left alone, as is any order the payment provider still reports as paid or in progress. 0 never cancels. | int | channel |  | `0` |

**Inventory**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/inventory/ledger_enabled` | Holds stock per order line so two shoppers can't buy the last unit. Off means stock only moves on shipment, and oversells become possible. | bool | global |  | `true` |
| `sales/inventory/reservations_retention_days` | Reservation retention (days, keep well past the return window; 0 disables pruning) | int | global |  | `180` |
| `sales/inventory/default_location` | Applied when a channel is created, to seed its location assignment. Changing it does not move stock or affect channels that already exist - edit those under Inventory locations. | select | global |  | - |
| `sales/inventory/flat_mode` | The two modes store quantities in different places and nothing syncs them. Run `skelet inventory migrate-mode --to flat` (or `--to multi`) BEFORE changing this, or stock reads as zero in the new mode. | bool | global |  | `false` |
| `sales/inventory/deduction_step` | On shipment: placing an order holds stock (reservation) and the on-hand quantity drops when a shipment is created. On placement: the on-hand quantity drops the moment the order is placed - cancelling restores whatever hasn't shipped. Salable stock is identical either way; this changes what the per-location quantities mean. Multi-location mode only. | select | global |  | `fulfillment` |

**Cart**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/cart/retention_days` | How long an untouched cart survives before it is deleted. Abandoned-cart flows can't fire on a cart that is already gone. | int | global |  | `90` |
| `sales/cart/offer_expiry_days` | How long a new cart offer stays open by default. Each offer's expiry can still be changed before or after it is sent. | int | channel |  | `7` |
| `sales/cart/set_price_days` | How long a price an admin sets on a line of a shopper's cart holds. After that the line goes back to its catalog price at checkout. 0 holds it for as long as the cart lives. | int | channel |  | `7` |
| `sales/cart/max_price_cut_percent` | The most an admin may take off a line's catalog price when setting it on a shopper's cart. 100 allows any price, 0 none below the catalog's. | int | channel |  | `100` |

**Loyalty Program**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/loyalty/enabled` | Loyalty program enabled | bool | channel | yes | `false` |
| `sales/loyalty/earn_points_per_unit` | Points earned per currency unit of merchandise value | int | channel | yes | `1` |
| `sales/loyalty/redeem_cents_per_point` | Cents of store credit per redeemed point | int | channel | yes | `1` |

**Referral Program**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/referrals/enabled` | Referral program enabled | bool | channel | yes | `false` |
| `sales/referrals/referrer_reward_cents` | Store credit for the referrer when the referee first orders (cents) | int | channel | yes | `1000` |
| `sales/referrals/referee_reward_cents` | Store credit for the referee on their first order (cents) | int | channel | yes | `500` |

**Store availability**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/store_availability/enabled` | Customers can find public stores and check product stock before visiting. Choose public locations under Inventory. Stock checking requires multi-location inventory; flat mode shows the store directory only. | bool | channel | yes | `false` |

**Subscriptions**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/subscriptions/retry_days` | The days to wait before each retry of a renewal charge that failed, in order - 1, 3, 7 tries again a day later, then three days after that, then a week after that, and cancels the subscription when the last one fails. 0 cancels at the first failure, and empty uses 1, 3, 7. | string | channel |  | `1, 3, 7` |

**AI shopping agents**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/agents/mcp_enabled` | Let shoppers' AI agents search the catalog and build carts over the storefront MCP endpoint | bool | channel |  | `true` |
| `sales/agents/mcp_per_minute` | Hosted assistants call from a few shared addresses, so it's wide. A whole IPv6 /64 counts as one address, and the tools' searches by meaning count here instead of against the search page's own pace. | int | channel |  | `600` |
| `sales/agents/assistant_per_minute` | Counted per signed-in customer, else per address - a whole IPv6 /64 as one. The AI overviews written above search results are held to the same pace, counted apart from the chat. | int | channel |  | `10` |
| `sales/agents/assistant_enabled` | It answers through the store's AI provider, so every chat uses your model budget. It needs a provider set up under AI. | bool | channel |  | `false` |
| `sales/agents/assistant_transcripts` | Each message, the answer, and how the model got there - its tool calls and a summary of its thinking - kept in Signals for staff with assistant.view to read, for signals/assistant/retention_days. Only shoppers who accepted analytics are kept - signing in alone doesn't count - and nothing is kept while Signals is off. | bool | channel |  | `false` |
| `sales/agents/assistant_daily_tokens` | Input, output and cache writes together, per UTC day - a cap on the bill however long each answer runs. Past it the assistant says it isn't available until the next day. | int | channel |  | `0` |
| `sales/agents/assistant_daily_turns` | Counted across all shoppers on this store, in 24-hour windows starting at the first message. Past it the assistant says it isn't available until the window ends, so a busy day or a script can't run up the model bill - and the server logs that it's spent. | int | channel |  | `500` |

**Shopping assistant's voice**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `sales/assistant/name` | What it calls itself, and the title of its panel on the storefront. Empty keeps it the shopping assistant. | string | channel | yes | - |
| `sales/assistant/tone` | It answers in the shopper's language whatever the tone, and keeps answers short. | select | channel |  | `friendly` |
| `sales/assistant/instructions` | Written for the assistant in plain words - advice to give, products to favour, anything the store's pages don't say. It takes what you write here about the store as fact. Sent with every message, so a longer one costs a little more each time. | textarea | channel |  | - |

### Signals

**Analytics**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `signals/analytics/send_log_retention_months` | Email send-log retention (months, 0 = keep forever) | int | global |  | `24` |
| `signals/analytics/spine_retention_days` | The raw per-event log behind every Signals report. Rollups outlive it, so trends survive a short window - individual events do not. | int | global |  | `365` |
| `signals/analytics/retention_action` | Prune deletes; archive writes identity-stripped copies to your backup bucket first. | select | global |  | `prune` |

**Web Analytics**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `signals/lens/enabled` | Web analytics enabled | bool | channel |  | `true` |
| `signals/lens/sampling_rate` | Share of visitors recorded. Below 100 the totals are estimates, which is the trade for less storage on a busy store. | int | channel |  | `100` |
| `signals/lens/capture_moves` | Much the heaviest event stream - clicks and scroll depth are recorded either way. | bool | channel |  | `true` |
| `signals/lens/retention_days` | Web analytics retention (days) | int | global |  | `90` |
| `signals/lens/rollup_retention_days` | Daily traffic rollup retention (days, 0 = keep forever) | int | global |  | `0` |
| `signals/lens/ingest_rate_per_min` | How many batches of events, and how many pieces of a session recording, one visitor address may send in a minute. Past it the rest are dropped without an error, so a shopper never sees it. This limit applies whether or not RATE_LIMIT_ENABLED is set. A change takes up to 15 seconds to apply. | int | global |  | `300` |
| `signals/lens/replay_enabled` | Session replay enabled | bool | channel |  | `true` |
| `signals/lens/replay_sampling_rate` | Signed-in customers are recorded per their own consent; this covers everyone else. | int | channel |  | `10` |
| `signals/lens/replay_max_minutes` | Session replay max recording length (minutes; 0 = no cap) | int | channel |  | `30` |
| `signals/lens/replay_daily_mb` | The most session recording a channel stores in one day, counted from midnight UTC. Once it is reached, recordings stop being stored until the next day; everything else is still collected. Recordings arrive from visitors' browsers unauthenticated, so this is what keeps made-up sessions from filling the store. | int | channel |  | `5120` |
| `signals/lens/snapshot_max_pages` | The most pages a channel keeps a heatmap backdrop for. A page in each state it was captured in counts as one. At the limit a page that has no backdrop yet gets none, and pages that have one keep being updated. | int | channel |  | `5000` |
| `signals/lens/replay_retention_days` | Session replay retention (days) | int | global |  | `30` |

**Customer Analytics**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `signals/synapse/lifecycle_new_days` | Lifecycle: new within (days) | int | channel |  | `30` |
| `signals/synapse/lifecycle_active_days` | Lifecycle: active within (days) | int | channel |  | `90` |
| `signals/synapse/lifecycle_at_risk_days` | Lifecycle: at-risk within (days, lapsed beyond) | int | channel |  | `180` |
| `signals/synapse/return_window_days` | Engagement: return window (days) | int | channel |  | `30` |
| `signals/synapse/affinity_segment_min_actors` | Auto affinity segment: min customers per value | int | channel |  | `5` |
| `signals/synapse/affinity_segment_max_values` | Auto affinity segment: max values per attribute | int | channel |  | `20` |
| `signals/synapse/affinity_segment_window_days` | Auto affinity segment: affinity window (days) | int | channel |  | `90` |

**Deliverability**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `signals/deliverability/auto_suppress` | Stops mailing addresses that hard-bounced or complained. Off costs sender reputation. | bool | global |  | `true` |
| `signals/deliverability/soft_bounce_threshold` | A soft bounce is temporary (full mailbox, server down), so it takes several before the address is dropped. | int | global |  | `3` |

**Shopping Assistant**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `signals/assistant/retention_days` | Each message goes once it is this old, and a conversation with it once its last one is - never later than the event log's own retention. They are deleted, never archived, whatever the retention action. | int | global |  | `90` |

### Outreach

**Triggers**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `outreach/triggers/abandoned_cart_minutes` | How long a cart sits untouched before it counts as abandoned. | int | channel |  | `60` |
| `outreach/triggers/abandoned_cart_max_age_hours` | Past this the cart is too cold to chase and no flow fires - stops a backlog mailing week-old carts after downtime. | int | channel |  | `72` |
| `outreach/triggers/browse_abandoned_minutes` | Idle time after browsing with nothing added to the cart. | int | channel |  | `120` |
| `outreach/triggers/browse_abandoned_max_age_hours` | The same staleness cut-off as abandoned carts. | int | channel |  | `48` |
| `outreach/triggers/back_in_stock_min_qty` | Stops a one-unit blip mailing the whole waiting list for something that instantly resells. | int | global |  | `1` |

**Signup Forms**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `outreach/forms/enabled` | Signup forms enabled | bool | global | yes | `true` |

### Search

**General**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/general/result_limit_default` | Default result limit | int | global |  | `20` |
| `search/general/result_limit_max` | Maximum result limit | int | global |  | `100` |
| `search/general/min_query_length` | Minimum search query length | int | global |  | `1` |
| `search/general/out_of_stock_display` | Out-of-stock products in search & browse | select | global |  | `show` |

**Product Search**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/products/ranking_sales_weight` | Sales-rank weight (log1p factor on 30d units; 0 = off) | string | global |  | `0.5` |
| `search/products/ranking_in_stock_boost` | In-stock score boost (flat; 0 = off) | string | global |  | `0` |
| `search/products/attributes` | Searchable attributes | search_attributes | global |  | `[{"name":"name","searchable":true,"we…` |
| `search/products/meaning` | Needs embeddings under AI. For sentences, a query that reads like one - "something warm for winter hikes" - lists the products closest in what it means, and a keyword search that matches nothing tries meaning before giving up. Every search also blends meaning into keyword searches that find few products. Off keeps the assistant on words too. | select | channel |  | `natural` |
| `search/products/meaning_strictness` | How close to the best match a product must be to be listed by meaning. Strict lists only near twins of what was asked for, broad reaches further for related products. | select | channel |  | `balanced` |
| `search/products/meaning_per_minute` | Each is a paid call. A question already asked is free, and past the limit the shopper's searches run on their words. Counted per signed-in customer, else per address - a whole IPv6 /64 as one. | int | channel |  | `60` |
| `search/products/meaning_store_per_minute` | A ceiling on what search by meaning can spend however many shoppers are searching, counted across every server. Past it, searches run on their words until the minute is out. | int | channel |  | `1200` |
| `search/products/ai_overview` | A few sentences above the results that answer what the shopper asked, written from the products listed, with a button to carry on in the shopping assistant's chat. Only for searches meaning answers, and only while the assistant is on. | select | channel |  | `off` |

**Product Sort**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/products_sort/options` | Sort options | sort_options | global |  | `[{"slug":"relevance","label":"Relevan…` |

**Product Listing (PLP)**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/browse/page_size_default` | Products per page | int | global | yes | `24` |
| `search/browse/page_size_max` | Maximum per page | int | global |  | `100` |
| `search/browse/facet_max_values` | Max filter values per facet | int | global |  | `50` |
| `search/browse/pagination_style` | How listing pages page through products. Load more keeps every state at a real ?page=N URL, so crawlers and shared links lose nothing; hybrid shows numbered pages under the button as well. | select | global | yes | `pagination` |

**Blog Search**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/blog/attributes` | Searchable attributes | search_attributes | global |  | `[{"name":"title","searchable":true,"w…` |

**Index Mapping (reindex required)**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `search/mapping/analyzer` | Analyzer | select | global |  | `standard` |
| `search/mapping/edge_ngram_min` | Edge n-gram: min length | int | global |  | `2` |
| `search/mapping/edge_ngram_max` | Edge n-gram: max length | int | global |  | `15` |
| `search/mapping/shards` | Index shards | int | global |  | `1` |
| `search/mapping/replicas` | Index replicas | int | global |  | `0` |

### Reviews

**Submission Policy**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `reviews/policy/require_authentication` | Only signed-in customers can write a review. Off, a guest can write one under a name they give. | bool | channel |  | `true` |
| `reviews/policy/require_verified_purchase` | A customer can review a product only after an order of it was confirmed. | bool | channel |  | `true` |

**Vote Policy**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `reviews/votes/require_authentication` | Only signed-in customers can mark a review helpful or not. Off, anyone can, once per browser. | bool | channel |  | `true` |

**Company Reviews**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `reviews/company/enabled` | Buyers can rate the company itself, and the storefront shows the approved ratings. Off, nothing is asked or shown; reviews already written are kept. | bool | channel |  | `false` |
| `reviews/company/subject` | Each order: one review per fulfilled order. The company, once: one review per customer. Changing it keeps the reviews written so far, which can no longer be edited by their authors. | select | channel |  | `order` |
| `reviews/company/require_purchase` | When buyers review the company once: only a customer with a fulfilled order can write one. A review of an order always needs its order. | bool | channel |  | `true` |

### SEO

**Sitemap**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `seo/sitemap/include_products` | Include products in the sitemap | bool | channel | yes | `true` |
| `seo/sitemap/include_categories` | Include categories in the sitemap | bool | channel | yes | `true` |
| `seo/sitemap/include_collections` | Include collections in the sitemap | bool | channel | yes | `true` |
| `seo/sitemap/include_cms` | Include CMS pages in the sitemap | bool | channel | yes | `true` |
| `seo/sitemap/include_blog` | Include blog posts in the sitemap | bool | channel | yes | `true` |
| `seo/sitemap/max_urls_per_file` | Catalog feeds split into numbered files of at most this many URLs (the protocol caps a file at 50,000). | int | channel | yes | `45000` |
| `seo/sitemap/exclude_paths` | Exclude paths (one prefix per line) | textarea | channel | yes | - |
| `seo/sitemap/extra_urls` | Extra URLs (one per line) | textarea | channel | yes | - |

**robots.txt**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `seo/robots/robots_txt` | robots.txt (blank = managed default) | textarea | channel | yes | - |

**Facet indexing**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `seo/facets/indexable_combinations` | Filter pages combining several facets are indexable only when the combination is listed here - one per line, slugs joined by +. | textarea | channel | yes | - |
| `seo/facets/min_results` | Filter pages with fewer matching products go noindex; 0 disables the guard. | int | channel | yes | `0` |
| `seo/facets/robots_noindex` | Keep follow so crawlers still reach the products linked from the page. | select | channel | yes | `noindex,follow` |
| `seo/facets/robots_indexable` | Omitting the tag means index, follow - emit it explicitly only if an audit asks for it. | select | channel | yes | `omit` |
| `seo/facets/max_indexable_page` | Filter pages past this depth go noindex, so facets and pagination can't multiply into a crawl trap. 1 indexes a filtered listing's first page only; 0 removes the cap. | int | channel | yes | `1` |
| `seo/facets/max_indexable_page_unfiltered` | The same cap for listings with no filter applied. 0 removes the cap, so the whole pager stays indexable and deep products keep a route into the index. | int | channel | yes | `0` |

**Site crawl**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `seo/crawl/nightly_enabled` | Crawl this storefront nightly | bool | channel |  | `false` |
| `seo/crawl/max_pages` | The crawl stops here, so a big catalogue is covered across nights rather than in one run. | int | channel |  | `2000` |
| `seo/crawl/alert_threshold` | Broken links and redirect chains new since the last crawl. | int | channel |  | `1` |

### CMS

**Editorial Workflow**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cms/workflow/require_approval` | Require approval before publishing | bool | global |  | `false` |

**Custom Forms**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cms/forms/enabled` | Enable custom forms on the storefront | bool | global |  | `true` |
| `cms/forms/captcha_provider` | CAPTCHA provider for forms that require it | select | global |  | `none` |
| `cms/forms/captcha_site_key` | CAPTCHA site key (public) | string | global |  | - |
| `cms/forms/captcha_secret_key` | CAPTCHA secret key | secret | global |  | - |

### Payment

**Bank Transfer / Invoice**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `payment/bank-transfer/instructions` | Bank Transfer / Invoice - payment instructions shown to the customer | string | channel |  | `We'll email you our bank details. Ref…` |

**Cash on Delivery**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `payment/cod/instructions` | Cash on Delivery - payment instructions shown to the customer | string | channel |  | `Pay with cash when your order is deli…` |

**Pay on Pickup**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `payment/pay-on-pickup/instructions` | Pay on Pickup - payment instructions shown to the customer | string | channel |  | `Reserve now and pay in store when you…` |

**Purchase Order**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `payment/purchase-order/instructions` | Purchase Order - payment instructions shown to the customer | string | channel |  | `We'll invoice you on your agreed term…` |

### AI

**LLM provider**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `ai/llm/enabled` | Enable AI content assistant | bool | global |  | `false` |
| `ai/llm/provider` | Provider | select | global |  | `anthropic` |
| `ai/llm/api_key` | API key | secret | global |  | - |
| `ai/llm/model` | Model (e.g. claude-opus-5-5, claude-sonnet-5-5, gpt-4o, gemini-2.0-flash) | string | global |  | `claude-opus-5-5` |
| `ai/llm/vision_model` | Vision model for alt-text (blank = use Model) | string | global |  | - |
| `ai/llm/quick_model` | A smaller, faster model from the same provider, for pieces that should appear in a second - the overview above a store's search results. | string | global |  | - |
| `ai/llm/fallback_model` | Answers when the main or quick model is overloaded, rate-limited or failing, from the same provider - never for a request the provider turned down. A model that keeps failing rests 30 seconds, its calls going straight here. Short writing on the quick model falls back to the main model when this is blank. | string | global |  | - |
| `ai/llm/base_url` | API base URL (blank = provider default; set for Azure/OpenRouter/Ollama/local) | string | global |  | - |
| `ai/llm/tools` | Let the assistant query data via tools (turn off for models without tool/function calling) | bool | global |  | `true` |
| `ai/llm/allow_customer_data` | Allow the assistant and MCP clients to read individual customer data - profiles, records and the email on orders. Turn off to keep personal data out of AI providers. | bool | global |  | `true` |
| `ai/llm/history_retention_days` | Chat history retention (days; 0 = keep forever) | int | global |  | `90` |

**Usage pricing**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `ai/usage/price_input` | What your AI provider charges, for the shopping assistant's cost estimate on the dashboard. Leave it or the output price blank to show tokens only. | string | global |  | - |
| `ai/usage/price_output` | Output tokens, USD per million | string | global |  | - |
| `ai/usage/price_cache_read` | Blank prices them like input tokens. Most providers charge less for a cached read - enter your provider's price for a closer estimate. | string | global |  | - |
| `ai/usage/price_cache_write` | Blank prices them like input tokens. Enter your provider's price where writing to its cache costs more. | string | global |  | - |

**Embeddings**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `ai/embeddings/model` | Turns product and page text into vectors so the shopping assistant can find things by meaning. It has to give vectors of 1024 numbers - asked for where the provider can resize them. It's a provider of its own, since the one that writes the answers may not make embeddings. Changing the model embeds everything again. | string | global |  | - |
| `ai/embeddings/base_url` | Embeddings API base URL (blank = OpenAI) - any OpenAI-compatible /embeddings endpoint: Voyage, Azure, Ollama, LM Studio | string | global |  | - |
| `ai/embeddings/api_key` | Embeddings API key (blank for a local server; OPENAI_API_KEY is used for OpenAI's own endpoint when this is empty) | secret | global |  | - |

**Langfuse**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `ai/langfuse/enabled` | Each shopping assistant turn and admin chat message as a trace, with every model call's tokens and timing and every tool it ran. What shoppers wrote and what the assistant answered goes only for conversations the store keeps - the shopper agreed to analytics, with Keep the shopping assistant's conversations on - and everything else as numbers alone. | bool | global |  | `false` |
| `ai/langfuse/host` | https://cloud.langfuse.com for the EU cloud, https://us.cloud.langfuse.com for the US one, or your own Langfuse's address. | string | global |  | `https://cloud.langfuse.com` |
| `ai/langfuse/public_key` | pk-lf-... from the Langfuse project's settings. | string | global |  | - |
| `ai/langfuse/secret_key` | sk-lf-... from the same place. | secret | global |  | - |

### Cache

**Navigation (header, menus, currencies)**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cache/nav/enabled` | Navigation (header, menus, currencies) - cached | bool | global | yes | `true` |
| `cache/nav/ttl_seconds` | Navigation (header, menus, currencies) - TTL (seconds) | int | global | yes | `3600` |

**CMS pages**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cache/cms/enabled` | CMS pages - cached | bool | global | yes | `true` |
| `cache/cms/ttl_seconds` | CMS pages - TTL (seconds) | int | global | yes | `3600` |

**Products (PDP)**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cache/product/enabled` | Products (PDP) - cached | bool | global | yes | `true` |
| `cache/product/ttl_seconds` | Products (PDP) - TTL (seconds) | int | global | yes | `3600` |
| `cache/product/mode` | On product change | select | global |  | `invalidate` |
| `cache/product/on_update` | …when a product is updated (incl. price) | bool | global |  | `true` |
| `cache/product/on_stock_change` | …when stock changes | bool | global |  | `true` |
| `cache/product/on_delete` | …when a product is deleted (always invalidates) | bool | global |  | `true` |

**Catalog listings (categories, grids, collections)**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cache/catalog/enabled` | Catalog listings (categories, grids, collections) - cached | bool | global | yes | `true` |
| `cache/catalog/ttl_seconds` | Catalog listings (categories, grids, collections) - TTL (seconds) | int | global | yes | `3600` |

**Company reviews**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `cache/companyreviews/enabled` | Company reviews - cached | bool | global | yes | `true` |
| `cache/companyreviews/ttl_seconds` | Company reviews - TTL (seconds) | int | global | yes | `3600` |

### System

**Scheduled jobs**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/scheduler/enabled` | Scheduler enabled (master pause switch) | bool | global |  | `true` |
| `system/scheduler/alert_webhook_url` | Failure alert webhook URL | secret | global |  | - |
| `system/scheduler/history_retention_days` | Run-history retention (days) | int | global |  | `30` |

**Audit log**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/audit/retention_days` | Audit log retention (days) | int | global |  | `365` |

**Notifications**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/notifications/retention_days` | Notification retention after read (days) | int | global |  | `30` |

**Import & export**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/data_transfer/artifact_retention_days` | How long an export stays downloadable and an import's source file is kept for re-reading. The job history outlives the file | int | global |  | `7` |
| `system/data_transfer/history_retention_days` | How long finished import and export runs stay listed | int | global |  | `90` |

**Webhooks**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/webhooks/delivery_retention_days` | Webhook delivery-log retention (days) | int | global |  | `90` |

**Media files**

| Path | What it does | Type | Scope | Public | Default |
|---|---|---|---|---|---|
| `system/media/library_file` | How a file uploaded to the media library is named inside its folder. {name} is the uploaded file's name, {yyyy} {mm} {dd} the upload date, and it needs {id} or {short_id} so an address is never used twice, with {ext} at the end. Files already there keep their address until they're moved or renamed. | string | global |  | `{id}-{name}{ext}` |
| `system/media/product_image` | Where a product's pictures go under catalog/, folders included. Takes {product_id}, {sku} and {type} (gallery, main, thumbnail, og, description or short-description) on top of the library's placeholders. Pictures already uploaded stay where they are. | string | global |  | `products/{product_id}/{type}/{id}{ext}` |
| `system/media/category_cover` | Where a category's cover goes under catalog/. Takes {category_id} and {slug} on top of the library's placeholders. | string | global |  | `categories/{category_id}/cover/{id}{ext}` |
| `system/media/collection_cover` | Where a collection's cover goes under catalog/. Takes {collection_id} and {slug} on top of the library's placeholders. | string | global |  | `collections/{collection_id}/cover/{id…` |
<!-- END GENERATED SETTINGS -->

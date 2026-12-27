# Channels, scope and locale

How one Skelet install serves several storefronts, and what each of them can vary.

New here? [concepts.md](concepts.md) defines the vocabulary this page uses -
channel, scope, listing, the scope ladder - in a page you can read in one sitting.
This one is the full behaviour.

A **channel** is one subsidiary storefront: a market,
a brand, a language edition. It carries the commerce policy for that market - its currency,
which locales it serves, its public URL, whether prices are quoted tax-inclusive. The
catalog underneath is shared - one product row, however many storefronts - and the channel
decides which products that storefront shows and at what price. Customers and orders are
not shared; each belongs to the channel it was created on.

Two facts do most of the work in understanding the rest of this page:

- **A channel has exactly one currency.** Selling in two currencies means two channels.
- **Translations are not keyed by channel.** Content is keyed by *locale only*, an
  orthogonal axis. Two channels serving `de` show the same German text for a product,
  because there is one German translation, not one per channel.

## Picking a channel

**One storefront app serves exactly one channel.** It is pinned per deployment by
`STOREFRONT_CHANNEL_ID` and sends that uuid as `X-Channel-Id` on every request. Serving a
second market means a second channel *and* a second deployment - never one app switching
between them. A production storefront with the variable unset refuses to serve rather than
guess, because guessing means quietly rendering someone else's market.

**On the front API**, the backend resolves one channel per request, in this order:

1. The `X-Channel-Id` header, a channel UUID. This is what a storefront app always sends.
2. Otherwise the request's host, matched against the host of the channel's public URL.
   Case doesn't matter and the default ports (80, 443) are dropped, but any other port is
   part of the host - `http://localhost:3000` and `http://localhost:5174` are two different
   channels. Each host belongs to at most one channel, and only an admin with global
   `channels.manage` can change a channel's public URL.
3. Otherwise the channel flagged as default - at most one may be, and it's opt-in. Only an
   active channel can take the flag, the default can't be deactivated, and moving it takes
   global `channels.manage`.

Steps 2 and 3 exist for the other callers of the front API - a mobile client, a curl, an
integration - not for storefronts, which are pinned and never rely on them.

Every step requires the channel to be **active**; an inactive channel is skipped as though
it did not exist, including as the host match. If none resolve, the request simply has no
channel, and resolvers that need one fail with `STORE_REQUIRED`.

**A header that is present but doesn't resolve stops there** - unknown id, inactive channel
or malformed uuid all end resolution with no channel rather than falling through to host and
default. An explicit id is a directive: honouring a stale one by serving a different market's
catalog, prices and currency would look like it worked, which is worse than an error. That
also means deactivating a channel takes its storefront dark instead of quietly redirecting
its traffic somewhere else.

**In the admin**, the same header names your *viewing scope*, falling back to
`X-Store-Slug`. The rule is deliberately different: **no header means all channels, not the
default one.** Treat them as one rule and a global-scope admin silently sees only the
default store.

In the dashboard this is the scope selector in the header. It has two modes - **Global** and
one specific **Channel** - plus an optional locale, and it persists across page loads. It
decides what you are editing, so a setting saved in Global scope becomes the default for
every channel, while the same setting saved in Channel scope overrides it for that one.
Some screens require a channel and disable Global; if your grants are channel-scoped, the
header drops Global entirely and snaps you into a channel you can actually use.

## What varies per channel

Data falls into four patterns. Knowing which one an entity uses tells you what a second
channel actually costs you.

**1. Global - one row, identical everywhere.** Products, categories, collections,
attributes, product types, CMS pages, blog posts, menus, inventory items and locations,
locales, currencies. Editing one of these changes every channel at once.

**2. Global, with a per-channel listing.** The entity is global; a junction row decides
whether it appears on a channel and how. This is the pattern that makes multi-channel
retail work, and product listings are the fullest example - a listing carries
`is_published`, `price`, `compare_at_price`, `special_price` with its own from/to window,
and `url`. So the same product can be live in the US at one price, unpublished in the EU,
and on sale in the UK, with one catalog row underneath. Categories, CMS pages, blog posts,
menus and inventory locations use the same shape.

**3. Belongs to exactly one channel.** Carts, orders, **customers**, reviews, company reviews and the aspects they rate, tax rules, shipping zones, carriers and boxes, payment methods, experiments,
flows, email campaigns and templates library, signup and web forms, search boosts, pins and
redirects.

**4. Global by default, overridable per channel.** These carry a nullable channel id where
null means "applies everywhere": promotion rules, URL rewrites, webhooks, config values,
email templates, search synonyms, customer-group prices, per-product attribute slugs,
remote providers, subscriptions, gift cards. A gift card bought or refunded on a channel
belongs to it and spends only there. One issued from the dashboard spends on the store picked
when it's issued (that store's admins can issue it), or on every store if none is picked (that needs a global grant).

Three of these surprise people:

- **Customers are per-channel.** The same person signing up on `us` and on `eu` is two
  customer records with two passwords and two order histories. A session issued for one
  channel is refused on another. If you want one account across markets, that is one channel
  with several locales, not several channels.
- **Inventory is global but availability is per-channel.** There is one stock figure per
  item; a junction of (channel, location, priority) decides which locations a channel sells
  from and in what order they're drawn down. Two channels can serve different warehouses
  without duplicating stock, and the same warehouse can back both.
- **Content is per-locale, never per-channel** - covered above, and the single most common
  source of "why did editing the EU store change the US one?"

## Settings and the scope ladder

Settings are the clearest case of scope in action. Every setting resolves over two levels,
the more specific winning:

```
default  (no channel)   ← the base value
  └─ channel            ← this channel overrides the base
```

So a support email can be set once globally and overridden for the EU channel, which falls
back to the base where it sets nothing.

**Settings have no locale level.** A value is the same in every language a channel sells in,
and the API refuses a write that names a locale rather than storing a row nothing reads.
Wording that has to differ by language is content, not a setting, and is translated where it
is edited: a product, a page, a menu item, and at checkout the delivery options, shipping
methods and payment methods (see [Checkout wording](#checkout-wording-per-locale)).

Not every setting can be overridden. Each one declares its scoping in code as either
**global** (settable only at the base level - things that must be true install-wide) or
**channel** (overridable). A setting that doesn't declare one inherits from its group, then
its section, then defaults to global. In practice: if the dashboard won't let you change a
setting while a channel is selected, it's a global-scoped setting, and you need to switch
the header to Global scope to edit it - which changes it everywhere.

## Locale

The request's content locale comes from the `Locale` header - a single BCP-47 tag, not a
weighted `Accept-Language` list. A malformed tag is ignored rather than carried, so junk
can't reach cache keys and search term filters.

**On the storefront the locale is clamped to the channel's supported set.** If the header
asks for a locale this channel doesn't serve, it snaps to the channel's default rather than
returning empty content. The clamp is case-insensitive but returns the canonical stored
code, so cache keys and index filters stay uniform. One deliberate exception: a locale
deactivated globally is skipped *unless* it is the channel's default, so deactivating a
locale can never take a storefront dark.

**In the admin the locale is not clamped**, on purpose - translation tooling has to be able
to edit a locale the channel doesn't currently serve.

With no usable header the resolution order is: the active channel's default locale, then the
*default* channel's default locale, then `en`.

Missing translations fall back rather than blanking: an untranslated field keeps the
canonical value.

### Emails in the shopper's language

An order remembers the storefront language it was placed in, and a customer the one they
signed up and last signed in with. Signals sends an email in that language when the email
has a version written for it - pick the language at the top of the email's settings, and a
language with no version yet opens as a copy of the default to translate in place. A
regional locale reads its language's version (`de-at` gets `de`), and anything else gets the
email as written.

What decides the language:

- **Order emails** - the order's language. A draft or exchange order an admin makes takes
  the customer's language, or the original order's.
- **Account emails** (verification, password reset) - the storefront the shopper is on, and
  the customer's own language when the request doesn't say.
- **Campaigns, marketing flows and cart offers** - the customer's language, from the roster.
  A newsletter subscriber gets the language of the storefront they signed up on. An A/B
  test's second subject only goes to people reading the email as written, since it's written
  in that language.

The picker flags a version saved before the email last changed, so it's easy to spot one
that needs another look.

The built-in emails core sends when Signals is off are English only.

### Checkout wording per locale

Three things a merchant names at checkout have one name on their row and a translation per
locale beside it: a **delivery option** (name and description), a **shipping method** of the
built-in carrier (name), and a **payment method** (checkout label, and an offline method's
"how to pay" instructions). Each has a **Translations** button where it is edited - Checkout,
a shipping zone's methods, Payments - once the channel sells in more than one language.

The storefront API answers in the request's locale: that locale's translation, else its
language's (`de-at` reads `de`), else the name on the row. A translation's empty field falls
back the same way, so translating a label doesn't mean retyping the instructions. The
built-in defaults a channel offers before it saves an option of its own ("Delivery", "Store
pickup") can't be translated by anyone, so core words them itself, in English and German.

What core writes for the shopper rather than the merchant - a requirement's label and
message, the built-in carriers' names, an order event - goes out in English with a stable
code beside it (`type`, `code`, `kind`, `carrierSlug`), and the storefront looks its own
words up by that code. `templates/nextjs-vetrina` does, in `checkout/wording.ts`.

### What an order keeps

An order is a record in the language it was placed in (a draft: the customer's). Its lines
carry the product's name and the option wording in that language, falling back to the
default locale's - never the SKU - and its packages carry the delivery option and method
names the shopper chose between. Reading the order later in another language doesn't change
them. Invoices, packing slips and credit memos print in the order's language too; core words
them in English and German, and any other language prints in English unless a document
renderer plugin takes over.

The storefront's order timeline is the buyer's, not the operator's: placed, status changes,
shipments, returns and refunds, each with a stable `type`. Holds and their reasons, risk
scores, payment gateway messages and who did what stay in the dashboard.

### Reviews per channel and locale

A review belongs to the channel it was written on and never shows on another - not in a
product's list, not in its rating, not in the search index's star count, and not to a vote
or a media upload that names it from a different storefront. The dashboard's review queue,
its count tiles and the insights follow the channel picker, and an admin sees only the
channels `reviews.view` reaches.

The policy is set per channel (`reviews/policy/*`, `reviews/votes/*`, see
[settings.md](settings.md)): whether a guest may write one, whether a confirmed order of the
product is needed first, and whether voting needs an account.

What follows the locale:

- **A review keeps the language it was written in** - the locale of the page it was
  submitted from, updated when the customer edits it from another. Reviews are not
  translated and a channel's list shows them all, each with its `locale`, so a storefront
  can mark the ones in another language (`nextjs-vetrina` sets `lang` on them).
- **A question** has one wording per locale. The storefront reads the request's, else its
  language's (`de-at` reads `de`), else the channel's default, else the install's, else the
  slug - a form never shows a blank prompt.
- **The AI summary** is written per product, channel and locale, from that channel's
  reviews, in the locale's language. A page gets the summary in its own language or none -
  never another language's.
- **What core says about a review** - the nameless author, a refusal - goes out as data
  rather than English: `authorName` is null and `isGuest` says which word fits, and an error
  carries a stable `code` the storefront words itself (`reviews/codes.ts` in
  `@skelet/storefront-core`).

### Company reviews per channel and locale

A company review - a buyer's rating of the shop itself - belongs to the channel it was
written on, and so do the aspects it rates and the rating the storefront shows. Whether a
channel collects them, and whether a review is of an order or of the company as a whole,
is that channel's setting (`reviews/company/*`). The dashboard's list follows the channel
picker, and each permission is checked against the review's channel.

A company review keeps the language it was written in, like a product review; the
channel's rating counts every language. An aspect has one label per locale and falls back
from the request's locale to its language to the channel's default. Refusals go out as
codes the storefront words. All of it: [company-reviews.md](company-reviews.md).

## Currency

Each channel holds one currency, and that is what the cart charges and the order settles in.

The storefront can additionally *display* prices in other currencies through the
`presentmentCurrencies` query, which returns a conversion factor per currency computed from
stored rates. Two things to know: a currency whose rate hasn't been refreshed in seven days
is omitted rather than shown stale, and this is **presentment only** - checkout still
charges the channel's own currency. Selling and settling in a second currency means a second
channel.

`tax_inclusive_pricing` is also per channel. With it on, prices are stored gross and the tax
service splits the rate out of the gross amount at checkout instead of adding on top - the
normal arrangement for EU consumer stores.

## Common setups

**One market per channel** - `us`, `eu`, `uk`. Different currency, different tax treatment,
usually a different host. This is the case channels are designed for.

**One brand per channel** on a shared catalog, differing by theme, URL and which products
are listed.

**A language edition** is usually *not* a separate channel. One channel serving several
locales is the normal way; add a locale to the channel rather than cloning it. Reach for a
second channel when the *commerce policy* differs - currency, tax, pricing - not when only
the words do.

The exception worth knowing: because content is keyed by locale and not by channel, two
channels sharing a locale share its text. If you need genuinely different copy for the same
language in two markets, give them distinct locale codes (`en-US` and `en-GB`) rather than
expecting the channel to separate them. This is also why an admin scoped to one channel is
refused edits to shared content - see [permissions](permissions.md).

---

**Implementing against this?** [commerce-model.md](commerce-model.md) carries the
engineering side: the dashboard scope hook, the Go listing types, and the
per-domain footguns.

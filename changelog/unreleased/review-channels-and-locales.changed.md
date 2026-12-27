- **Review policy is set per channel.** `reviews/policy/require_authentication`,
  `reviews/policy/require_verified_purchase` and `reviews/votes/require_authentication` were store-wide; a channel
  can now override each, and one without its own value keeps the store-wide one.
- **AI review summaries are kept per language.** A product's summary was one text per channel, written from every
  review and shown on every locale. There is now one per product, channel and locale, written in that locale's
  language; `Product.reviewSummary` returns the request's or null. Existing summaries are kept as the channel's
  default locale's and marked stale, so they are rewritten on the next run.
- **`Review.customerDisplayName` is deprecated on the storefront API.** It fell back to the English words
  "Customer" and "Guest"; read `authorName` and `isGuest` and word the fallback in the page's language.
- **Review sorting and the media filter apply across every page**, in SQL. `Product.reviews` sorted and filtered
  only the rows it had already fetched, and takes at most 50 a call now.
- **`@skelet/storefront-core/reviews` changed shape for a forked storefront.** `getProductWithReviews` returns
  `reviewPage { items total }` instead of `reviews`; `loadReviewsPage` takes `{ sort, offset, withMediaOnly }` and
  returns the page with its total instead of a list; `productJsonLd` reads `authorName` and takes `anonymousAuthor`.
- **Review field limits count characters, not bytes**, and a question's free-text answer is capped at 2000. A
  Cyrillic or CJK review hit the old limits at half or a third of the length. `REVIEW_LIMITS` in
  `@skelet/storefront-core/reviews/schemas` carries the same numbers for a form.

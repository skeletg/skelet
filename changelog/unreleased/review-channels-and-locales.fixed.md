- **A vote can't reach another channel's review.** `voteReview` took any review id, so a storefront could vote on,
  and read back, a review from a channel it doesn't show - a pending or rejected one included. Any id the channel
  doesn't show is `REVIEW_NOT_FOUND` now.
- **Review media uploads check the product against the channel.** `requestReviewMediaUpload` accepted any product id.
- **The dashboard's review queue, count tiles and insights follow the channel picker.** They counted every channel
  the admin could see whatever was selected.
- **Verified purchase means a confirmed order of that product.** A cancelled or still-unpaid order counted, an
  order line removed by an edit counted, and a variant's order didn't always count for its product.
- **Editing a review updates its language and verified-purchase state** and sends it back to moderation. An edit
  kept the locale and the verified flag of the first submission and could stay published unreviewed.
- **A product's review count matches its list.** The aggregate counted only rated reviews while the list showed
  all of them, and an average over none read as 0 instead of nothing.
- **The AI summary is cleared when a product drops below the review threshold**, instead of describing reviews that
  were since rejected or deleted, and is written in the page's language rather than always English.
- **Review question wording falls back sensibly.** A locale without its own wording read the slug; it now reads its
  language's, then the channel's default, then the install's. Locale codes are stored lowercase, so `DE` and `de`
  are one translation - the migration folds existing duplicates, keeping the newest.
- **The dashboard's language filter on reviews ignores case**, and an integration token can reply to a review.
- **`nextjs-vetrina` words its reviews in the page's language.** The review count had no plural, the stars' label
  and the nameless author were English, ratings ignored the locale's decimal sign, backend refusals printed as
  English text, and the form cut a title at 140 and a name at 80 characters where the backend takes 200 and 120.
  German is filled in for the whole review section and form. The "thank you" banner after submitting shows again -
  the cached product page never saw the query string that triggers it.

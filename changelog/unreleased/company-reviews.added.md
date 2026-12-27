- **Buyers can review the shop itself.** A company review is an overall rating from one to five stars, a rating for
  each aspect the channel asks about, and a comment - its own thing beside product reviews, with its own queue and
  settings. Each channel turns it on (`reviews/company/enabled`) and chooses what a review is about
  (`reviews/company/subject`): every fulfilled order, or the company once per buyer, optionally only after a purchase
  (`reviews/company/require_purchase`). See [docs/company-reviews.md](../../docs/company-reviews.md).
- **Aspects are the merchant's own.** Under Reviews → Company reviews → Aspects buyers rate, a channel names up to ten
  aspects - delivery, support, anything - with a label per locale, an order and whether each is required. An aspect a
  review has rated is retired rather than removed.
- **Company reviews are moderated in the dashboard.** Reviews → Company reviews lists them per channel with filters for
  status, rating and language; a review is approved or rejected with a note and can be answered publicly. A buyer's
  change sends the review back to pending, and a new pending review lands in the notification inbox. Gated by
  `reviews.view`, `reviews.moderate` and `reviews.manage` on the review's channel.
- **A "Company reviews" block in the page builder** shows the channel's rating, how the stars spread, each aspect's
  average and, when asked, the approved reviews a page at a time. `nextjs-vetrina` renders it, offers "Write a review"
  there where the company is the subject, and puts the form on the account's and the guest's order pages - in English
  and German, each review kept in the language it was written in.
- **On the APIs:** `companyReviewSummary`, `companyReviews`, `companyReviewForm` and `submitCompanyReview` for
  storefronts; `companyReviews`, `companyReview`, `companyReviewAspects`, `approveCompanyReview`,
  `rejectCompanyReview`, `replyToCompanyReview` and `saveCompanyReviewAspects` for admins and integrations. Refusals
  carry `COMPANY_REVIEW_*` codes, and the `company_review.submitted`, `.approved` and `.rejected` webhooks announce
  each step. A customer's data export includes their company reviews, and erasing a customer deletes them.

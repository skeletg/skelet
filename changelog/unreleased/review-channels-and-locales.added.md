- **A customer editing their review starts from what they wrote.** `Product.myReview` returns the caller's own
  review in whatever state moderation left it, with the ids of its uploaded files, and `nextjs-vetrina` prefills the
  form from it.
- **Review lists page on the server.** `Product.reviewPage` returns a page and the total; `nextjs-vetrina` gains
  "Show more reviews". `Review.authorName`, `Review.isGuest` and `Review.locale` are new on the storefront API.
- **Review question translations can be removed** from a question's page in the dashboard (staged, applied by Save),
  through `deleteReviewQuestionContent`. The last one can't be.
- **The dashboard's review list shows each review's channel and language** and filters by language.

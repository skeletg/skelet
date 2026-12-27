# Company reviews

A company review is a buyer's rating of the shop itself - how ordering went - as opposed
to a review of a product. It is one to five stars overall, a rating for each *aspect* the
channel asks about (delivery, support, whatever the merchant names), and a comment.

Company reviews are their own thing, not product reviews with the product left out: their
own tables, their own settings, their own queue in the dashboard and their own block on
the storefront. Nothing here changes how product reviews work.

## Turning them on

Everything is per channel. A channel's reviews, aspects and rating are its own and never
show on another.

| Setting | What it does | Default |
|---|---|---|
| `reviews/company/enabled` | Buyers can write one, and the storefront shows the approved ones. Off, nothing is asked or shown; reviews already written are kept | off |
| `reviews/company/subject` | What a review is about: `order` or `company` - see below | `order` |
| `reviews/company/require_purchase` | Under the `company` subject: only a customer with a fulfilled order may write one | on |

Then put the **Company reviews** block on a page (see [the storefront](#on-the-storefront)),
and name the aspects if the form should ask more than the overall rating.

## What a review is about

**Each order** (`order`). A buyer reviews an order once it is fulfilled, from that order's
page - the signed-in customer on their account's order page, a guest on the guest order
page, where the order's email is the credential. One review per order, so a returning
customer can say how each one went.

**The company, once** (`company`). Each buyer has one review of the company on the channel
and keeps it up to date. A signed-in customer writes it from the block on the storefront; a
guest writes it from the guest order page of a fulfilled order. A guest is the same author
across every order placed with the same email. While `require_purchase` is on, a customer
needs a fulfilled order on the channel first.

Nobody writes a review without being signed in or holding an order. A review records
whether its author had a fulfilled order when it was written, and the storefront marks
those as from a verified buyer.

Changing the subject keeps every review written so far. They stay in the rating and in the
list, but their authors can no longer edit them - the next review is written under the new
subject.

## Aspects

**Reviews → Company reviews → Aspects buyers rate**, with a channel selected. Needs
`reviews.manage`.

An aspect has a label in the channel's default locale and may have one in each of its
other locales, an order, and whether rating it is required. The form shows the label in
the page's locale, else that locale's language (`de-at` reads `de`), else the channel's
default.

- At most 10 active aspects, and a label holds 80 characters
- An aspect that a review has rated can't be removed - **retire** it. A retired aspect is
  no longer asked and no longer averaged, and stays on the reviews that rated it
- With no active aspect the form asks for the overall rating and a comment only

The page saves as a whole through its one Save, like any other dashboard page.

## Moderation

Every review starts as **pending**, and goes back to pending each time its author changes
it - an approved review that is edited leaves the storefront until it is approved again.
Only approved reviews are shown or counted. A pending or rejected review is seen by its
author and by admins, nobody else.

**Reviews → Company reviews** lists them for the selected channel, or for every channel the
admin can read, with filters for status, rating and language. A new pending review also
lands in the notification inbox.

| Action | Permission |
|---|---|
| See the list and a review | `reviews.view` |
| Approve or reject, with an optional note | `reviews.moderate` |
| Reply publicly to an approved review, change the reply, or take it back | `reviews.moderate` |
| Edit the channel's aspects | `reviews.manage` |

Each is checked against the review's channel, and an integration token with the permission
moderates like an admin. The review page keeps who decided and when, the note, and how
many times the review has been revised.

## On the storefront

**The block.** *Company reviews* in the page builder, placeable on any page, the home page
included. It shows the channel's average, the number of approved reviews, how many gave
each number of stars, and the average of each active aspect. Set to *The rating and the
reviews* it also lists the approved reviews, newest first, 1 to 20 a page (5 when left
blank), with **Show more**. While the channel has company reviews off the block renders
nothing, and while there is no approved review it shows no rating rather than a zero.

Under the `company` subject the block also offers **Write a review**. The page is cached
and the same for everyone, so who is asking is only known once the button is pressed: a
customer gets the form with their own review in it, a signed-out visitor gets a sign-in
link that comes back to the form, and a customer who has to buy first is told so.

**The order pages.** The account's order page and the guest order page carry the form for
a fulfilled order: "Review this order" under the `order` subject, "Review us" under
`company`.

**Language.** A review keeps the language of the page it was written on and is never
translated. The rating counts reviews in every language, and the list shows them all,
marking the ones that are not in the page's language. What the storefront itself says -
labels, states, why a review was refused - is in the page's language: the backend answers
a refusal with a stable `code` and the storefront words it
(`company-reviews/codes.ts` in `@skelet/storefront-core`).

**The author** is shown as first name and last initial. An email address is never returned.

**Freshness.** The rating and the list are cached per channel and locale
(`cache/companyreviews/*` in [settings.md](settings.md)). Approving, rejecting or replying
to a review, its author changing it, erasing its author, changing the aspects and changing
the settings above each refresh that channel's data in every locale, so a moderator's
decision shows on the next page view, not when the cache runs out.

`nextjs-vetrina` ships all of this. `astro-shop` renders no page-builder blocks and has no
order pages to host the form.

## For integrators

The storefront API has `companyReviewSummary`, `companyReviews`, `companyReviewForm` and
the `submitCompanyReview` mutation. `companyReviewForm` answers whether this visitor may
write, why not, what the form asks and the review they would change; submitting again
replaces that review instead of adding a second.

The admin API has `companyReviews`, `companyReview`, `companyReviewAspects`,
`approveCompanyReview`, `rejectCompanyReview`, `replyToCompanyReview` and
`saveCompanyReviewAspects`.

A refusal carries one of these in `extensions.code`:

| Code | When |
|---|---|
| `COMPANY_REVIEWS_DISABLED` | The channel collects none |
| `COMPANY_REVIEW_SIGN_IN_REQUIRED` | Neither signed in nor proving an order |
| `COMPANY_REVIEW_ORDER_NOT_ELIGIBLE` | The order isn't the author's, isn't on this channel, or isn't fulfilled |
| `COMPANY_REVIEW_PURCHASE_REQUIRED` | `require_purchase` is on and the customer has no fulfilled order |
| `COMPANY_REVIEW_RATING_REQUIRED` | The overall rating is missing or not 1 to 5 |
| `COMPANY_REVIEW_ASPECT_REQUIRED` | A required aspect has no rating |
| `COMPANY_REVIEW_UNKNOWN_ASPECT` | A rating names an aspect the channel doesn't ask - the form is out of date |
| `COMPANY_REVIEW_FIELD_TOO_LONG` | The comment is over 5000 characters, or an aspect label over 80 |
| `COMPANY_REVIEW_NOT_FOUND` | No such review on a channel the caller can read |
| `COMPANY_REVIEW_NOT_APPROVED` | A reply to a review that isn't approved |
| `COMPANY_REVIEW_ASPECT_LABEL_REQUIRED` | An aspect has no label in the channel's default locale |
| `COMPANY_REVIEW_TOO_MANY_ASPECTS` | More than 10 active aspects |
| `COMPANY_REVIEW_ASPECT_IN_USE` | Removing an aspect a review has rated |
| `STORE_REQUIRED` | The request names no channel |

Webhooks: `company_review.submitted` (also on every change by the author),
`company_review.approved` and `company_review.rejected` - payloads in
[webhooks.md](webhooks.md).

## Privacy

A customer's data export includes their company reviews with the aspect ratings. Erasing a
customer deletes the reviews they wrote, as a customer and as a guest under the same
address on that channel, and the channel's rating is recounted without them.

## What isn't here

- An email asking a buyer for a review after their order ships
- Photos, helpfulness votes and an AI summary, which product reviews have

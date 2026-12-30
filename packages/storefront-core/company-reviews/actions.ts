// What the browser asks for after the page has rendered: saving a review, the next page of the list, and the form
// for a visitor who pressed "write a review" on a cached page. Each takes the page's locale as an argument

import { readBackendError } from "../errors/read";
import { gqlFetch } from "../graphql";
import { rethrowControlFlow } from "../request";
import { COMPANY_REVIEW_FAILED } from "./codes";
import { SubmitCompanyReviewDocument } from "./operations.gql";
import {
  type CompanyReviewFormView,
  type CompanyReviewOrder,
  type CompanyReviewsPage,
  getCompanyReviewForm,
  getCompanyReviews,
  type MyCompanyReview,
} from "./read";
import { companyReviewSchema } from "./schemas";

// A refusal is a code and never a sentence: the form words it in the page's language. ref is the request id to quote,
// when the review could not be saved and the shopper did nothing wrong
export type SubmitCompanyReviewResult = { ok: true; review: MyCompanyReview } | { ok: false; code: string; ref?: string };

// Writes the caller's review, or replaces it. It is stored as pending. The aspects are the backend's to check - only
// it knows what the channel asks right now
export async function submitCompanyReview(input: unknown): Promise<SubmitCompanyReviewResult> {
  const parsed = companyReviewSchema().safeParse(input);
  if (!parsed.success) return { ok: false, code: parsed.error.issues[0]?.message ?? COMPANY_REVIEW_FAILED };
  const v = parsed.data;
  try {
    const res = await gqlFetch(
      SubmitCompanyReviewDocument,
      {
        input: {
          orderId: v.orderId ?? null,
          guestEmail: v.guestEmail ?? null,
          rating: v.rating,
          comment: v.comment,
          aspectRatings: v.aspectRatings,
          locale: v.locale,
        },
      },
      { locale: v.locale },
    );
    return { ok: true, review: res.data.submitCompanyReview };
  } catch (err) {
    rethrowControlFlow(err);
    const failure = readBackendError(err);
    // A fault's code is INTERNAL, which the form has no words for: it reads as the plain failure, with its reference
    if (!failure || failure.fault) return { ok: false, code: COMPANY_REVIEW_FAILED, ref: failure?.requestId };
    return { ok: false, code: failure.code ?? COMPANY_REVIEW_FAILED };
  }
}

// The next page of the list for "Show more" - the cached page only carries the first
export async function loadCompanyReviewsPage(locale: string, offset: number, limit?: number): Promise<CompanyReviewsPage | null> {
  return getCompanyReviews(locale, { offset, limit });
}

// The form for the visitor in front of the page: who they are isn't known to a cached page, so it is asked for
// when they want to write
export async function loadCompanyReviewForm(locale: string, order?: CompanyReviewOrder): Promise<CompanyReviewFormView | null> {
  return getCompanyReviewForm(locale, order);
}

// Server-side review queries

import { REVIEW_VOTER_COOKIE } from "./voter-cookie";
import { perRequest, request } from "../request";
import { gqlFetch } from "../graphql";
import {
  MyReviewDocument,
  type OwnReviewFieldsFragment,
  ProductWithReviewsDocument,
  type ProductWithReviewsQuery,
  type ReviewSort,
} from "./operations.gql";

// How many reviews a page of the list holds - the first one in the cached HTML, and each "load more" after it
export const REVIEW_PAGE_SIZE = 20;

export type ProductReviews = NonNullable<ProductWithReviewsQuery["product"]>;
// What the reviews section renders
export type ReviewsView = Pick<
  ProductReviews,
  "reviewQuestions" | "reviewAggregates" | "customerCanReview" | "reviewPage" | "reviewSummary"
>;
export type ReviewListItem = ProductReviews["reviewPage"]["items"][number];
export type ReviewQuestionWire = ProductReviews["reviewQuestions"][number];
export type ReviewAggregatesWire = ProductReviews["reviewAggregates"];
export type ReviewEligibilityWire = ProductReviews["customerCanReview"];
export type OwnReview = OwnReviewFieldsFragment;

// Forward the anonymous voter cookie so the backend can populate Review.myVote for not-signed-in browsers -
// without it the storefront would only ever see myVote=0 for guests even when their vote is persisted server-side
async function voterHeaders() {
  const voterToken = (await request().cookies()).get(REVIEW_VOTER_COOKIE)?.value;
  return voterToken
    ? { extraHeaders: { "X-Review-Voter-Token": voterToken } }
    : undefined;
}

export const getProductWithReviews = perRequest(
  async (
    id: string,
    sort: ReviewSort = "NEWEST",
  ): Promise<{ product: ProductReviews | null }> => {
    try {
      const res = await gqlFetch(
        ProductWithReviewsDocument,
        { id, sort, limit: REVIEW_PAGE_SIZE },
        await voterHeaders(),
      );
      return { product: res.data.product };
    } catch {
      // Reviews are a soft dependency - a backend error shouldn't blow up the PDP.
      // Return null so the section renders an empty state
      return { product: null };
    }
  },
);

// The signed-in customer's own review of the product, for the form that edits it. null when they wrote none,
// nobody is signed in, or the backend couldn't say
export async function getMyReview(productId: string): Promise<OwnReview | null> {
  try {
    return (await gqlFetch(MyReviewDocument, { productId })).data.product?.myReview ?? null;
  } catch {
    return null;
  }
}

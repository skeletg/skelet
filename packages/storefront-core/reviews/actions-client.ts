import { REVIEW_VOTER_COOKIE } from "./voter-cookie";
import { request } from "../request";
import { gqlFetch } from "../graphql";
import {
  MyReviewStateDocument,
  type MyReviewStateQuery,
  type ReviewPageFieldsFragment,
  ReviewsPageDocument,
  type ReviewSort,
} from "./operations.gql";

// Mirrors REVIEW_PAGE_SIZE in ./read - this module is reachable from the browser, that one is server-only
const PAGE_SIZE = 20;

export type ReviewEligibility = NonNullable<
  MyReviewStateQuery["product"]
>["customerCanReview"];

export type MyReviewState = {
  eligibility: ReviewEligibility | null;
  votes: Record<string, number>;
};

const EMPTY: MyReviewState = { eligibility: null, votes: {} };

// Guests vote too - without this cookie the backend can only answer myVote=0 for them
async function voterHeaders() {
  const voterToken = (await request().cookies()).get(REVIEW_VOTER_COOKIE)?.value;
  return voterToken
    ? { extraHeaders: { "X-Review-Voter-Token": voterToken } }
    : undefined;
}

// The PDP is cached HTML, so its server render carries no session and no voter cookie - eligibility and per-review votes would bake in as
// anonymous for everyone. This runs after hydration instead, where the request's own cookies are readable
export async function loadMyReviewState(
  productId: string,
  sort: ReviewSort = "NEWEST",
): Promise<MyReviewState> {
  try {
    const res = await gqlFetch(
      MyReviewStateDocument,
      { productId, sort, limit: PAGE_SIZE },
      await voterHeaders(),
    );
    const product = res.data.product;
    if (!product) return EMPTY;
    return {
      eligibility: product.customerCanReview,
      votes: Object.fromEntries(product.reviews.map((r) => [r.id, r.myVote])),
    };
  } catch {
    // Soft dependency - the section keeps its server-rendered anonymous state
    return EMPTY;
  }
}

export type ReviewsPage = ReviewPageFieldsFragment;
export type ReviewsPageItem = ReviewsPage["items"][number];

export type ReviewsPageRequest = {
  sort: ReviewSort;
  // How many reviews the section already shows in this order - the next page starts after them
  offset?: number;
  withMediaOnly?: boolean;
};

// A page of reviews for the section's buttons - another order, the media filter, or the next page down.
// The cached page HTML only ever carries the first NEWEST page, so the rest is fetched here instead of via URL
// params. The backend sorts and filters across every review, so "highest rated" is the highest rated of all of
// them and not of the ones already on screen
export async function loadReviewsPage(
  productId: string,
  { sort, offset = 0, withMediaOnly = false }: ReviewsPageRequest,
): Promise<ReviewsPage | null> {
  const page = { sort, limit: PAGE_SIZE, offset: Math.max(0, offset), withMediaOnly };
  try {
    const res = await gqlFetch(ReviewsPageDocument, { productId, ...page }, await voterHeaders());
    return res.data.product?.reviewPage ?? null;
  } catch {
    // Soft dependency - the caller keeps the list it already shows
    return null;
  }
}

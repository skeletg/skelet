// Server-side reads of company reviews. Each takes the locale of the page it is for and sends that one: aspect
// labels come back in it, and a cached copy is kept per locale. Nothing here reads the locale off the request -
// a server action runs outside the page's route, where the request's locale need not be the page's

import { surfaceCacheOpts } from "../config/read";
import { gqlFetch } from "../graphql";
import { getCurrentChannelId } from "../locale/read";
import { perRequest } from "../request";
import {
  CompanyReviewFormDocument,
  type CompanyReviewFormQuery,
  CompanyReviewSummaryDocument,
  type CompanyReviewSummaryQuery,
  CompanyReviewsDocument,
  type CompanyReviewsQuery,
  type MyCompanyReviewFieldsFragment,
} from "./operations.gql";

// The backend's names (internal/companyreview/cache.go): it purges this surface by these tags whenever a review is
// approved, rejected, changed or answered, an aspect changes, or a setting does
export const COMPANY_REVIEWS_SURFACE = "companyreviews";
export const COMPANY_REVIEWS_ALL_TAG = "company-reviews:all";
export const companyReviewsTag = (channelId: string) => `company-reviews:${channelId}`;

// How many reviews the block lists at a time when the page doesn't say, and the most it may ask for
export const COMPANY_REVIEW_PAGE_SIZE = 5;
export const COMPANY_REVIEW_PAGE_MAX = 20;

export type CompanyReviewSummary = CompanyReviewSummaryQuery["companyReviewSummary"];
export type CompanyReviewAspectAverage = CompanyReviewSummary["aspects"][number];
export type CompanyReviewsPage = CompanyReviewsQuery["companyReviews"];
export type CompanyReviewItem = CompanyReviewsPage["items"][number];
export type CompanyReviewFormView = CompanyReviewFormQuery["companyReviewForm"];
export type CompanyReviewAspect = CompanyReviewFormView["aspects"][number];
export type MyCompanyReview = MyCompanyReviewFieldsFragment;
// The order a review is about, or the order a guest proves themselves with
export type CompanyReviewOrder = { orderId: string; guestEmail?: string };

// The block's "reviews per page": a whole number from 1 to the most a page may hold, the default for anything else
export function companyReviewPageSize(raw: unknown): number {
  const n = typeof raw === "number" ? raw : typeof raw === "string" && raw.trim() !== "" ? Number(raw) : Number.NaN;
  if (!Number.isInteger(n) || n < 1) return COMPANY_REVIEW_PAGE_SIZE;
  return Math.min(n, COMPANY_REVIEW_PAGE_MAX);
}

async function publicOpts(locale: string) {
  const channelId = await getCurrentChannelId();
  const cache = await surfaceCacheOpts(COMPANY_REVIEWS_SURFACE, {
    tags: [COMPANY_REVIEWS_ALL_TAG, companyReviewsTag(channelId)],
    keyExtra: [channelId, locale],
  });
  return { ...cache, locale };
}

// The channel's rating. null when the backend couldn't say - the block then renders nothing, as it does while the
// channel collects no reviews
export const getCompanyReviewSummary = perRequest(async (locale: string): Promise<CompanyReviewSummary | null> => {
  try {
    return (await gqlFetch(CompanyReviewSummaryDocument, {}, await publicOpts(locale))).data.companyReviewSummary;
  } catch {
    return null;
  }
});

// A page of the channel's approved reviews, newest first. null when the backend couldn't say
export async function getCompanyReviews(locale: string, page: { limit?: number; offset?: number } = {}): Promise<CompanyReviewsPage | null> {
  const limit = companyReviewPageSize(page.limit);
  const offset = Number.isInteger(page.offset) && (page.offset as number) > 0 ? (page.offset as number) : 0;
  try {
    return (await gqlFetch(CompanyReviewsDocument, { limit, offset }, await publicOpts(locale))).data.companyReviews;
  } catch {
    return null;
  }
}

// Whether the caller may write a review here and now, what the form asks, and their own review to fill it with.
// The caller is the signed-in customer, or a guest holding an order's id and email. Never cached: it is theirs.
// null when the backend couldn't say - the page then offers no form
export async function getCompanyReviewForm(locale: string, order?: CompanyReviewOrder): Promise<CompanyReviewFormView | null> {
  try {
    const res = await gqlFetch(
      CompanyReviewFormDocument,
      { orderId: order?.orderId ?? null, guestEmail: order?.guestEmail ?? null, locale },
      { locale },
    );
    return res.data.companyReviewForm;
  } catch {
    return null;
  }
}

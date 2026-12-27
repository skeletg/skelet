"use server";
import "../setup";

import * as core from "@skelet/storefront-core/company-reviews/actions";

export type * from "@skelet/storefront-core/company-reviews/actions";

export async function submitCompanyReview(...args: Parameters<typeof core.submitCompanyReview>) {
  return core.submitCompanyReview(...args);
}

export async function loadCompanyReviewsPage(...args: Parameters<typeof core.loadCompanyReviewsPage>) {
  return core.loadCompanyReviewsPage(...args);
}

export async function loadCompanyReviewForm(...args: Parameters<typeof core.loadCompanyReviewForm>) {
  return core.loadCompanyReviewForm(...args);
}

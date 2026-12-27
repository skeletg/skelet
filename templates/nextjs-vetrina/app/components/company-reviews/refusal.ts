"use client";

import { useTranslations } from "next-intl";

import { companyReviewCodeKey } from "@skelet/storefront-core/company-reviews/codes";
import { COMPANY_REVIEW_LIMITS } from "@skelet/storefront-core/company-reviews/schemas";

// Words a refusal from its code, in the language of the page. The one untyped lookup: a code is only known at
// runtime, and has() is what vets its key - a template that dropped a key says the plain failure, never the key
export function useRefusalText(): (code: string) => string {
  const te = useTranslations("companyReviews.errors");
  return (code) => {
    const key = companyReviewCodeKey(code) as Parameters<typeof te>[0];
    return te(te.has(key) ? key : "failed", { max: COMPANY_REVIEW_LIMITS.comment });
  };
}

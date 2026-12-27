// Why a company review was turned away, as the key a template keeps its wording under (companyReviews.errors in the
// bundled one). The actions answer with a code and never with text, and the form words it in the browser - so a
// refusal reads in the page's language whichever locale the action happened to run in.
// On its own, apart from the actions, so a client component can import it
const CODE_KEYS: Record<string, string> = {
  COMPANY_REVIEWS_DISABLED: "disabled",
  COMPANY_REVIEW_SIGN_IN_REQUIRED: "signInRequired",
  COMPANY_REVIEW_PURCHASE_REQUIRED: "purchaseRequired",
  COMPANY_REVIEW_ORDER_NOT_ELIGIBLE: "orderNotEligible",
  COMPANY_REVIEW_RATING_REQUIRED: "ratingRequired",
  COMPANY_REVIEW_ASPECT_REQUIRED: "aspectRequired",
  // The form was open while the merchant changed what it asks
  COMPANY_REVIEW_UNKNOWN_ASPECT: "formChanged",
  COMPANY_REVIEW_FIELD_TOO_LONG: "tooLong",
  // No channel on the request - nothing the shopper can put right
  STORE_REQUIRED: "failed",
};

// The storefront's own code for "it could not be saved": the backend couldn't be reached, or it refused with a code
// the form has no words for
export const COMPANY_REVIEW_FAILED = "COMPANY_REVIEW_FAILED";
const FALLBACK_KEY = "failed";

// Every key a template needs wording for, each once
export const COMPANY_REVIEW_CODE_MESSAGE_KEYS: readonly string[] = [...new Set([...Object.values(CODE_KEYS), FALLBACK_KEY])];

// Always a key: a code the storefront doesn't know is worded as the plain failure, not shown as the backend's English
export function companyReviewCodeKey(code: string | null | undefined): string {
  return (code && CODE_KEYS[code]) || FALLBACK_KEY;
}

// Whether the storefront has words of its own for the code
export function isCompanyReviewCode(code: string | null | undefined): boolean {
  return !!code && code in CODE_KEYS;
}

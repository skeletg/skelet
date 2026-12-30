import { FILE_CODE_KEYS } from "../uploads/codes";

// Backend review codes whose message the storefront says itself, in the shopper's language: each names the key a
// template keeps its wording under (forms.errors in the bundled one). On its own, apart from the actions, so a client
// component can word an upload's refusal the way the form words a submission's
export const REVIEW_CODE_KEYS: Readonly<Record<string, string>> = {
  // The review's photos and videos are read when it is submitted, so a file's refusal arrives with the submission
  ...FILE_CODE_KEYS,
  REVIEW_TOO_MANY_FILES: "reviewTooManyFiles",
  REVIEW_REQUIRED_ANSWER_MISSING: "reviewAnswerRequired",
  REVIEW_ANSWER_MISSING: "reviewAnswerRequired",
  REVIEW_ANSWER_OUT_OF_RANGE: "reviewAnswerInvalid",
  // The form was open while the merchant changed its questions
  REVIEW_UNKNOWN_QUESTION: "reviewFormChanged",
  REVIEW_FIELD_TOO_LONG: "tooLong",
  REVIEW_GUEST_NAME_REQUIRED: "reviewNameRequired",
  REVIEW_GUEST_NOT_ALLOWED: "reviewSignInRequired",
  REVIEW_NOT_PURCHASED: "reviewNotPurchased",
  REVIEW_NOT_FOUND: "reviewNotFound",
  REVIEW_VOTE_AUTH_REQUIRED: "reviewSignInRequired",
  PRODUCT_NOT_FOUND: "reviewProductUnavailable",
  PRODUCT_NOT_PUBLISHED: "reviewProductUnavailable",
};

// Every key a template needs wording for, each once
export const REVIEW_CODE_MESSAGE_KEYS: readonly string[] = [...new Set(Object.values(REVIEW_CODE_KEYS))];

// The message key for a backend code, undefined for one the storefront leaves to the backend's own text -
// a plugin's refusal from the review.submitting hook, say
export function reviewCodeKey(code: string | null | undefined): string | undefined {
  return code ? REVIEW_CODE_KEYS[code] : undefined;
}

import { describe, expect, it } from "vitest";

import { reviewCodeKey } from "./codes";

describe("reviewCodeKey", () => {
  // The refusals a shopper can cause from the review form (the backend's review/register.go) - the form says each
  // in the page's language, so one without a key would show the backend's English on every locale
  it.each([
    "REVIEW_REQUIRED_ANSWER_MISSING",
    "REVIEW_ANSWER_MISSING",
    "REVIEW_ANSWER_OUT_OF_RANGE",
    "REVIEW_UNKNOWN_QUESTION",
    "REVIEW_FIELD_TOO_LONG",
    "REVIEW_GUEST_NAME_REQUIRED",
    "REVIEW_GUEST_NOT_ALLOWED",
    "REVIEW_NOT_PURCHASED",
    // A review's photos and videos are read when it is submitted
    "REVIEW_TOO_MANY_FILES",
    "MEDIA_TYPE_MISMATCH",
    "MEDIA_UPLOAD_INVALID",
    "MEDIA_UPLOAD_NOT_RECEIVED",
    "MEDIA_INVALID_MIME_TYPE",
  ])("has a message key for %s", (code) => {
    expect(reviewCodeKey(code)).toMatch(/^[a-zA-Z]+$/);
  });

  // Submitting a review has no upload budget: the general limit's refusal is not about uploads, and keeps its own text
  it("does not call a rate-limited submission too many uploads", () => {
    expect(reviewCodeKey("RATE_LIMITED")).toBeUndefined();
  });

  it("leaves a code it doesn't know, and no code at all, to the backend's own text", () => {
    expect(reviewCodeKey("ACME_REVIEW_BLOCKED")).toBeUndefined();
    expect(reviewCodeKey("")).toBeUndefined();
    expect(reviewCodeKey(null)).toBeUndefined();
  });
});

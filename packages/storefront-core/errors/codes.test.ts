import { describe, expect, it } from "vitest";

import { CHECKOUT_CODE_KEYS } from "../checkout/codes";
import { REVIEW_CODE_KEYS } from "../reviews/codes";
import { UPLOAD_REQUEST_CODE_KEYS } from "../uploads/codes";
import { CODE_MESSAGE_KEYS, codeKey, wordingOf, WORDED_CODES } from "./codes";
import { SHOPPER_CODES } from "./codes.gen";

describe("codeKey", () => {
  // A coupon the backend refuses: the rule and the code each have a code of their own for the same reason
  it.each([
    ["PROMOTION_CODE_NOT_FOUND", "couponNotFound"],
    ["PROMOTION_RULE_INACTIVE", "couponInactive"],
    ["PROMOTION_CODE_INACTIVE", "couponInactive"],
    ["PROMOTION_RULE_MAX_USES", "couponMaxUses"],
    ["PROMOTION_CODE_MAX_USES", "couponMaxUses"],
    ["PROMOTION_RULE_NOT_YET_VALID", "couponNotYetValid"],
    ["PROMOTION_CODE_NOT_YET_VALID", "couponNotYetValid"],
    ["PROMOTION_RULE_EXPIRED", "couponExpired"],
    ["PROMOTION_CODE_EXPIRED", "couponExpired"],
    ["PROMOTION_CODE_ON_AUTO_APPLY_RULE", "couponAutoApply"],
    ["PROMOTION_PER_CUSTOMER_LIMIT_RULE", "couponAlreadyUsed"],
    ["PROMOTION_PER_CUSTOMER_LIMIT_CODE", "couponAlreadyUsed"],
    // A code reserved for one recipient had no key, so the shopper read "promotion: code_email_restricted"
    ["PROMOTION_CODE_EMAIL_RESTRICTED", "couponEmailRestricted"],
  ])("says %s as %s", (code, key) => {
    expect(codeKey(code)).toBe(key);
  });

  // One table: a code is said the same whichever action it comes back to
  it("says a checkout's, a review's and a file's code from any action", () => {
    expect(codeKey("PHONE_INVALID")).toBe(CHECKOUT_CODE_KEYS.PHONE_INVALID);
    expect(codeKey("REVIEW_NOT_PURCHASED")).toBe(REVIEW_CODE_KEYS.REVIEW_NOT_PURCHASED);
    expect(codeKey("MEDIA_TYPE_MISMATCH")).toBe("fileTypeMismatch");
    expect(codeKey("BUNDLE_SELECTION_MISSING")).toBe("bundleSelectionMissing");
    expect(codeKey("EMAIL_NOT_VERIFIED")).toBe("emailNotVerified");
    expect(codeKey("PRODUCT_OPTIONS_REQUIRED")).toBe("needsOptions");
  });

  // "An item in your cart is no longer available" is the checkout's sentence, and wrong on the product's own page
  it("looks in the page's own table first", () => {
    expect(codeKey("PRODUCT_NOT_PUBLISHED")).toBe("productNotSold");
    expect(codeKey("PRODUCT_NOT_PUBLISHED", CHECKOUT_CODE_KEYS)).toBe("productUnavailable");
    expect(codeKey("PRODUCT_NOT_PUBLISHED", REVIEW_CODE_KEYS)).toBe("reviewProductUnavailable");
    // Only a request to upload has an upload budget
    expect(codeKey("RATE_LIMITED", UPLOAD_REQUEST_CODE_KEYS)).toBe("tooManyUploads");
    expect(codeKey("PHONE_INVALID", REVIEW_CODE_KEYS)).toBe("phoneInvalid");
  });

  it("leaves a code it has no words for, and no code at all, to the backend's own sentence", () => {
    expect(codeKey("ACME_AGE_CHECK_REQUIRED")).toBeUndefined();
    expect(codeKey("ACME_AGE_CHECK_REQUIRED", CHECKOUT_CODE_KEYS)).toBeUndefined();
    expect(codeKey("")).toBeUndefined();
    expect(codeKey(null)).toBeUndefined();
    expect(codeKey(undefined)).toBeUndefined();
    // Not a property an object has anyway
    expect(codeKey("constructor")).toBeUndefined();
    expect(codeKey("toString", CHECKOUT_CODE_KEYS)).toBeUndefined();
  });
});

describe("the table", () => {
  // Requirement 9.1: a shopper is answered in their own language for every code the backend lists as theirs. One
  // without words here would be read in the backend's English on every locale
  it("has words for every code the backend lists as a shopper's", () => {
    expect(SHOPPER_CODES.length).toBeGreaterThan(150);
    expect(SHOPPER_CODES.filter((code) => !wordingOf(code))).toEqual([]);
  });

  // A company review and the assistant are worded by their own forms, from their own tables
  it("says where a code gets its words", () => {
    expect(wordingOf("PROMOTION_CODE_EXPIRED")).toEqual({ said: "form", key: "couponExpired" });
    expect(wordingOf("COMPANY_REVIEW_RATING_REQUIRED")).toEqual({ said: "companyReview", key: "ratingRequired" });
    expect(wordingOf("ASSISTANT_BUSY")).toEqual({ said: "assistant", key: "busy" });
    // The general limit is a form's error first; the assistant's panel words it from its own table
    expect(wordingOf("RATE_LIMITED")).toEqual({ said: "form", key: "tooManyRequests" });
    expect(wordingOf("ACME_AGE_CHECK_REQUIRED")).toBeUndefined();
  });

  // A code nothing declares any more, or one a shopper cannot be answered with, is a row that says nothing
  it("holds only codes the backend lists as a shopper's", () => {
    const listed = new Set<string>(SHOPPER_CODES);
    expect(WORDED_CODES.filter((code) => !listed.has(code))).toEqual([]);
  });

  it("names each key once, and every key is one a message file can hold", () => {
    expect(new Set(CODE_MESSAGE_KEYS).size).toBe(CODE_MESSAGE_KEYS.length);
    expect(CODE_MESSAGE_KEYS.filter((key) => !/^[a-z][a-zA-Z]+$/.test(key))).toEqual([]);
  });
});

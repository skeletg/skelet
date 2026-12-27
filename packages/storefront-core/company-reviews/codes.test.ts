import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";

import { COMPANY_REVIEW_CODE_MESSAGE_KEYS, COMPANY_REVIEW_FAILED, companyReviewCodeKey, isCompanyReviewCode } from "./codes";

// The codes the backend registers for company reviews (internal/companyreview/register.go), read from the source so
// a code added there without wording here fails this test rather than showing a shopper English
const registered = [
  ...readFileSync(fileURLToPath(new URL("../../../apps/backend/core/internal/companyreview/register.go", import.meta.url)), "utf8").matchAll(
    /RegisterSentinel\(\w+, "([A-Z_]+)"/g,
  ),
].map((m) => m[1]);

// Refusals only an admin can cause: moderating, answering and editing aspects are the dashboard's, never the storefront's
const ADMIN_ONLY = new Set([
  "COMPANY_REVIEW_NOT_FOUND",
  "COMPANY_REVIEW_NOT_APPROVED",
  "COMPANY_REVIEW_ASPECT_LABEL_REQUIRED",
  "COMPANY_REVIEW_TOO_MANY_ASPECTS",
  "COMPANY_REVIEW_ASPECT_IN_USE",
]);

describe("companyReviewCodeKey", () => {
  it("reads the backend's codes", () => {
    expect(registered.length).toBeGreaterThanOrEqual(13);
    expect(registered).toContain("COMPANY_REVIEW_RATING_REQUIRED");
    for (const code of ADMIN_ONLY) expect(registered, code).toContain(code);
  });

  it("has wording of its own for every code a shopper can be refused with", () => {
    const shopper = registered.filter((code) => !ADMIN_ONLY.has(code));
    expect(shopper.length).toBeGreaterThanOrEqual(9);
    for (const code of shopper) {
      expect(isCompanyReviewCode(code), code).toBe(true);
      expect(companyReviewCodeKey(code), code).toMatch(/^[a-zA-Z]+$/);
    }
  });

  it("words a code it doesn't know, and no code at all, as the plain failure", () => {
    for (const code of ["ACME_REVIEW_BLOCKED", COMPANY_REVIEW_FAILED, "", null, undefined]) {
      expect(companyReviewCodeKey(code)).toBe("failed");
    }
    expect(isCompanyReviewCode("ACME_REVIEW_BLOCKED")).toBe(false);
  });

  it("lists every key a template has to word, each once", () => {
    expect(new Set(COMPANY_REVIEW_CODE_MESSAGE_KEYS).size).toBe(COMPANY_REVIEW_CODE_MESSAGE_KEYS.length);
    expect([...COMPANY_REVIEW_CODE_MESSAGE_KEYS].sort()).toEqual(
      ["aspectRequired", "disabled", "failed", "formChanged", "orderNotEligible", "purchaseRequired", "ratingRequired", "signInRequired", "tooLong"].sort(),
    );
  });
});

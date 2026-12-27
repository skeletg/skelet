import { describe, expect, it } from "vitest";

import { characterCount, COMPANY_REVIEW_LIMITS, companyReviewIssue, companyReviewSchema } from "./schemas";

// What these pin: the form refuses what the backend refuses, with the backend's own code, so a mistake caught in the
// browser reads the same as one the server caught - and the comment is counted in characters, as it is there

const ok = { rating: 4, comment: "Fast", aspectRatings: [], locale: "de" };
const delivery = { id: "a-delivery", isRequired: true };
const support = { id: "a-support", isRequired: false };

describe("companyReviewSchema", () => {
  it("takes a rating, a comment, the aspect ratings and the page's locale", () => {
    const res = companyReviewSchema([delivery, support]).safeParse({
      ...ok,
      orderId: " o1 ",
      comment: "  Fast  ",
      aspectRatings: [{ aspectId: "a-delivery", rating: 5 }],
    });
    expect(res.success && res.data).toEqual({
      orderId: "o1",
      rating: 4,
      comment: "Fast",
      aspectRatings: [{ aspectId: "a-delivery", rating: 5 }],
      locale: "de",
    });
  });

  it("needs no comment and no aspect ratings", () => {
    const res = companyReviewSchema().safeParse({ rating: 1, locale: "en" });
    expect(res.success && res.data).toEqual({ rating: 1, comment: "", aspectRatings: [], locale: "en" });
  });

  it.each([[undefined], [0], [6], [3.5], ["4"]])("refuses an overall rating of %s as COMPANY_REVIEW_RATING_REQUIRED", (rating) => {
    expect(companyReviewIssue({ ...ok, rating })).toBe("COMPANY_REVIEW_RATING_REQUIRED");
  });

  it("refuses an aspect rating outside 1 to 5 the same way", () => {
    expect(companyReviewIssue({ ...ok, aspectRatings: [{ aspectId: "a-delivery", rating: 9 }] })).toBe("COMPANY_REVIEW_RATING_REQUIRED");
  });

  it("counts the comment in characters, not bytes or UTF-16 units", () => {
    // 5000 characters that are 15000 bytes, and 5000 emoji that a browser's maxlength would count as 10000
    const cyrillic = "ж".repeat(COMPANY_REVIEW_LIMITS.comment);
    const emoji = "🙂".repeat(COMPANY_REVIEW_LIMITS.comment);
    expect(characterCount(emoji)).toBe(COMPANY_REVIEW_LIMITS.comment);
    expect(companyReviewIssue({ ...ok, comment: cyrillic })).toBeNull();
    expect(companyReviewIssue({ ...ok, comment: emoji })).toBeNull();
    expect(companyReviewIssue({ ...ok, comment: `${emoji}🙂` })).toBe("COMPANY_REVIEW_FIELD_TOO_LONG");
    // Padding is trimmed before it is counted, as the backend trims it
    expect(companyReviewIssue({ ...ok, comment: `  ${cyrillic}  ` })).toBeNull();
  });

  it("asks for each required aspect once it knows what the form asks", () => {
    expect(companyReviewIssue(ok, [delivery, support])).toBe("COMPANY_REVIEW_ASPECT_REQUIRED");
    expect(companyReviewIssue({ ...ok, aspectRatings: [{ aspectId: "a-delivery", rating: 5 }] }, [delivery, support])).toBeNull();
    // Without the aspects - the server action - they are the backend's to check
    expect(companyReviewIssue(ok)).toBeNull();
  });

  it("refuses a rating for an aspect the form no longer asks", () => {
    const values = { ...ok, aspectRatings: [{ aspectId: "a-delivery", rating: 5 }, { aspectId: "a-gone", rating: 2 }] };
    expect(companyReviewIssue(values, [delivery, support])).toBe("COMPANY_REVIEW_UNKNOWN_ASPECT");
  });

  it("will not send a review without the page's locale", () => {
    expect(companyReviewIssue({ ...ok, locale: " " })).toBe("COMPANY_REVIEW_FAILED");
  });
});

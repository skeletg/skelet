import { describe, expect, it } from "vitest";

import { parseForm } from "../forms/schema";
import { REVIEW_LIMITS, reviewMediaIds, reviewSchema } from "./schemas";

describe("reviewSchema", () => {
  it("reads per-question answers keyed by question id", () => {
    const fd = new FormData();
    fd.set("productId", "p1");
    fd.set("answer.3f2a-q1.inputType", "RATING_1_5");
    fd.set("answer.3f2a-q1.rating", "4");
    fd.set("answer.q2.inputType", "YES_NO");
    fd.set("answer.q2.bool", "false");
    const s = parseForm(fd, reviewSchema({ guest: false }));
    expect(s.status === "success" && s.value.answer).toEqual({
      "3f2a-q1": { inputType: "RATING_1_5", rating: "4" },
      q2: { inputType: "YES_NO", bool: "false" },
    });
  });

  it("requires a display name only from a guest", () => {
    const fd = new FormData();
    fd.set("productId", "p1");
    const guest = parseForm(fd, reviewSchema({ guest: true }));
    expect(guest.status === "error" && guest.error?.guestName).toEqual([
      "required",
    ]);
    expect(parseForm(fd, reviewSchema({ guest: false })).status).toBe("success");
  });

  // The backend refuses an eleventh file with REVIEW_TOO_MANY_FILES. The form stops before that, and this is what
  // holds a post that did not come from the form
  it("takes ten files and refuses an eleventh, counting a file named twice once", () => {
    const withFiles = (ids: string[]) => {
      const fd = new FormData();
      fd.set("productId", "p1");
      fd.set("mediaAssetIds", ids.join(","));
      return parseForm(fd, reviewSchema({ guest: false }));
    };
    const ids = Array.from({ length: REVIEW_LIMITS.mediaFiles + 1 }, (_, i) => `asset-${i}`);
    expect(REVIEW_LIMITS.mediaFiles).toBe(10);
    expect(withFiles(ids.slice(0, REVIEW_LIMITS.mediaFiles)).status).toBe("success");
    const over = withFiles(ids);
    expect(over.status === "error" && over.error?.mediaAssetIds).toEqual(["reviewTooManyFiles"]);
    expect(withFiles([...ids.slice(0, REVIEW_LIMITS.mediaFiles), "asset-0", " asset-1 "]).status).toBe("success");
    expect(reviewMediaIds(" a, b ,,a ")).toEqual(["a", "b"]);
    expect(reviewMediaIds(null)).toEqual([]);
  });

  it("asks for the product the review is of", () => {
    const fd = new FormData();
    const product = parseForm(fd, reviewSchema({ guest: false }));
    expect(product.status === "error" && product.error?.productId).toEqual(["required"]);
  });

  // The caps are the backend's, in characters - the old 140 and 80 refused text the backend takes
  it("holds each field to the backend's cap", () => {
    const at = (field: string, value: string) => {
      const fd = new FormData();
      fd.set("productId", "p1");
      fd.set(field, value);
      return parseForm(fd, reviewSchema({ guest: true }));
    };
    const named = (field: string, value: string) => {
      const fd = new FormData();
      fd.set("productId", "p1");
      fd.set("guestName", "Ana");
      fd.set(field, value);
      return parseForm(fd, reviewSchema({ guest: true }));
    };
    expect(named("title", "ж".repeat(REVIEW_LIMITS.title)).status).toBe("success");
    const longTitle = named("title", "ж".repeat(REVIEW_LIMITS.title + 1));
    expect(longTitle.status === "error" && longTitle.error?.title).toEqual(["tooLong"]);
    expect(at("guestName", "名".repeat(REVIEW_LIMITS.guestName)).status).toBe("success");
    const longName = at("guestName", "名".repeat(REVIEW_LIMITS.guestName + 1));
    expect(longName.status === "error" && longName.error?.guestName).toEqual(["tooLong"]);
    const longBody = named("body", "a".repeat(REVIEW_LIMITS.body + 1));
    expect(longBody.status === "error" && longBody.error?.body).toEqual(["tooLong"]);
    const fd = new FormData();
    fd.set("productId", "p1");
    fd.set("guestName", "Ana");
    fd.set("answer.q1.inputType", "FREE_TEXT");
    fd.set("answer.q1.text", "a".repeat(REVIEW_LIMITS.answerText + 1));
    expect(parseForm(fd, reviewSchema({ guest: true })).status).toBe("error");
  });
});

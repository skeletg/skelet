import { beforeEach, describe, expect, it, vi } from "vitest";

const { gqlFetch } = vi.hoisted(() => ({ gqlFetch: vi.fn() }));
vi.mock("../graphql", async (original) => ({ ...(await original<typeof import("../graphql")>()), gqlFetch }));
vi.mock("../config/read", () => ({ surfaceCacheOpts: async () => ({}) }));

const { BackendUnavailableError, GraphQLRequestError } = await import("../graphql");
const { useTestRequest } = await import("../testing");
const { SubmitCompanyReviewDocument } = await import("./operations.gql");
const { loadCompanyReviewForm, loadCompanyReviewsPage, submitCompanyReview } = await import("./actions");

// What these pin: a review goes out in the locale of the page it was written on - the request's own is "en" here -
// and whatever goes wrong comes back as a code, never as a sentence in some language

beforeEach(() => {
  gqlFetch.mockReset();
  useTestRequest({ locale: async () => "en", channelId: async () => "ch-1" });
});

const review = { id: "r1", subject: "ORDER", status: "PENDING", editable: true, rating: 4, comment: "Schnell", locale: "de", aspectRatings: [], orderNumber: "ORD-1", reply: null, submittedAt: "2026-01-01T00:00:00Z" };
const input = { orderId: "o1", rating: 4, comment: " Schnell ", aspectRatings: [{ aspectId: "a1", rating: 5 }], locale: "de" };

describe("submitCompanyReview", () => {
  it("sends the review with the page's locale and answers with the review as stored", async () => {
    gqlFetch.mockResolvedValue({ data: { submitCompanyReview: review } });
    expect(await submitCompanyReview(input)).toEqual({ ok: true, review });
    const [doc, vars, opts] = gqlFetch.mock.calls[0];
    expect(doc).toBe(SubmitCompanyReviewDocument);
    expect(vars).toEqual({
      input: { orderId: "o1", guestEmail: null, rating: 4, comment: "Schnell", aspectRatings: [{ aspectId: "a1", rating: 5 }], locale: "de" },
    });
    expect(opts).toEqual({ locale: "de" });
  });

  it("answers with the backend's code when it refuses", async () => {
    gqlFetch.mockRejectedValue(
      new GraphQLRequestError("a required aspect has no rating", [{ message: "a required aspect has no rating", extensions: { code: "COMPANY_REVIEW_ASPECT_REQUIRED", class: "VALIDATION" } }]),
    );
    expect(await submitCompanyReview(input)).toEqual({ ok: false, code: "COMPANY_REVIEW_ASPECT_REQUIRED" });
  });

  it("answers with its own code when the backend gave none or couldn't be reached", async () => {
    gqlFetch.mockRejectedValue(new GraphQLRequestError("boom", [{ message: "boom" }]));
    expect(await submitCompanyReview(input)).toEqual({ ok: false, code: "COMPANY_REVIEW_FAILED" });
    gqlFetch.mockRejectedValue(new Error("We couldn't reach the store just now."));
    expect(await submitCompanyReview(input)).toEqual({ ok: false, code: "COMPANY_REVIEW_FAILED" });
  });

  // INTERNAL is a code the form has no words for, and its sentence is "internal error"
  it("answers a fault with its own code and the request id to quote", async () => {
    gqlFetch.mockRejectedValue(
      new GraphQLRequestError("internal error", [{ message: "internal error", extensions: { code: "INTERNAL", class: "INTERNAL", request_id: "req-3" } }]),
    );
    expect(await submitCompanyReview(input)).toEqual({ ok: false, code: "COMPANY_REVIEW_FAILED", ref: "req-3" });
    gqlFetch.mockRejectedValue(new BackendUnavailableError("down", "req-4"));
    expect(await submitCompanyReview(input)).toEqual({ ok: false, code: "COMPANY_REVIEW_FAILED", ref: "req-4" });
  });

  it("sends nothing that the backend would refuse anyway", async () => {
    expect(await submitCompanyReview({ ...input, rating: 0 })).toEqual({ ok: false, code: "COMPANY_REVIEW_RATING_REQUIRED" });
    expect(await submitCompanyReview({ ...input, comment: "x".repeat(5001) })).toEqual({ ok: false, code: "COMPANY_REVIEW_FIELD_TOO_LONG" });
    expect(await submitCompanyReview(null)).toMatchObject({ ok: false });
    expect(gqlFetch).not.toHaveBeenCalled();
  });
});

describe("what the page asks for later", () => {
  it("loads the next page of reviews in the page's locale", async () => {
    const page = { total: 9, items: [] };
    gqlFetch.mockResolvedValue({ data: { companyReviews: page } });
    expect(await loadCompanyReviewsPage("de", 5, 5)).toEqual(page);
    expect(gqlFetch.mock.calls[0][1]).toEqual({ limit: 5, offset: 5 });
    expect(gqlFetch.mock.calls[0][2]).toMatchObject({ locale: "de" });
  });

  it("loads the visitor's form in the page's locale", async () => {
    const form = { canWrite: false, refusal: "COMPANY_REVIEW_SIGN_IN_REQUIRED", subject: "COMPANY", aspects: [], existing: null };
    gqlFetch.mockResolvedValue({ data: { companyReviewForm: form } });
    expect(await loadCompanyReviewForm("de")).toEqual(form);
    expect(gqlFetch.mock.calls[0][1]).toEqual({ orderId: null, guestEmail: null, locale: "de" });
    expect(gqlFetch.mock.calls[0][2]).toEqual({ locale: "de" });
  });
});

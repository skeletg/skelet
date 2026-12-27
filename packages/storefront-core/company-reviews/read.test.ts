import { beforeEach, describe, expect, it, vi } from "vitest";

const { gqlFetch, surfaceCacheOpts } = vi.hoisted(() => ({ gqlFetch: vi.fn(), surfaceCacheOpts: vi.fn() }));
vi.mock("../graphql", () => ({ gqlFetch }));
vi.mock("../config/read", () => ({ surfaceCacheOpts }));

const { useTestRequest } = await import("../testing");
const { CompanyReviewFormDocument, CompanyReviewSummaryDocument, CompanyReviewsDocument } = await import("./operations.gql");
const { companyReviewPageSize, getCompanyReviewForm, getCompanyReviewSummary, getCompanyReviews } = await import("./read");

// What these pin: the locale a read is given is the locale it sends - never the request's own, which is "en" here
// throughout - and the public reads are cached under the backend's surface and tags, one copy per channel and locale

beforeEach(() => {
  gqlFetch.mockReset();
  surfaceCacheOpts.mockReset();
  surfaceCacheOpts.mockImplementation(async (surface: string, opts: { tags: string[]; keyExtra?: string[] }) => ({
    cache: "force-cache",
    surface,
    tags: opts.tags,
    cacheKeyExtra: opts.keyExtra,
  }));
  useTestRequest({ locale: async () => "en", channelId: async () => "ch-1" });
});

const summary = { enabled: true, subject: "ORDER", count: 2, average: 4.5, distribution: [0, 0, 0, 1, 1], aspects: [] };

describe("the public reads", () => {
  it("asks for the summary in the locale it was given, cached per channel and locale", async () => {
    gqlFetch.mockResolvedValue({ data: { companyReviewSummary: summary } });
    expect(await getCompanyReviewSummary("de")).toEqual(summary);
    expect(gqlFetch).toHaveBeenCalledTimes(1);
    const [doc, vars, opts] = gqlFetch.mock.calls[0];
    expect(doc).toBe(CompanyReviewSummaryDocument);
    expect(vars).toEqual({});
    expect(opts).toEqual({
      cache: "force-cache",
      surface: "companyreviews",
      tags: ["company-reviews:all", "company-reviews:ch-1"],
      cacheKeyExtra: ["ch-1", "de"],
      locale: "de",
    });
  });

  it("asks for a page of reviews in the locale it was given", async () => {
    const page = { total: 12, items: [] };
    gqlFetch.mockResolvedValue({ data: { companyReviews: page } });
    expect(await getCompanyReviews("de", { limit: 3, offset: 6 })).toEqual(page);
    const [doc, vars, opts] = gqlFetch.mock.calls[0];
    expect(doc).toBe(CompanyReviewsDocument);
    expect(vars).toEqual({ limit: 3, offset: 6 });
    expect(opts.locale).toBe("de");
    expect(opts.cacheKeyExtra).toEqual(["ch-1", "de"]);
    expect(opts.tags).toEqual(["company-reviews:all", "company-reviews:ch-1"]);
  });

  it("keeps a page within what the backend hands out", async () => {
    gqlFetch.mockResolvedValue({ data: { companyReviews: { total: 0, items: [] } } });
    await getCompanyReviews("en", { limit: 500, offset: -4 });
    expect(gqlFetch.mock.calls[0][1]).toEqual({ limit: 20, offset: 0 });
    await getCompanyReviews("en");
    expect(gqlFetch.mock.calls[1][1]).toEqual({ limit: 5, offset: 0 });
  });

  it("answers null when the backend can't say, so the block renders nothing", async () => {
    gqlFetch.mockRejectedValue(new Error("down"));
    expect(await getCompanyReviewSummary("fr")).toBeNull();
    expect(await getCompanyReviews("fr")).toBeNull();
  });
});

describe("the form", () => {
  const form = { canWrite: true, refusal: null, subject: "ORDER", aspects: [], existing: null };

  it("is asked for in the page's locale, as a variable and as the request's locale, and is never cached", async () => {
    gqlFetch.mockResolvedValue({ data: { companyReviewForm: form } });
    expect(await getCompanyReviewForm("de", { orderId: "o1", guestEmail: "greta@example.test" })).toEqual(form);
    const [doc, vars, opts] = gqlFetch.mock.calls[0];
    expect(doc).toBe(CompanyReviewFormDocument);
    expect(vars).toEqual({ orderId: "o1", guestEmail: "greta@example.test", locale: "de" });
    expect(opts).toEqual({ locale: "de" });
    expect(surfaceCacheOpts).not.toHaveBeenCalled();
  });

  it("names no order for a customer reviewing the company", async () => {
    gqlFetch.mockResolvedValue({ data: { companyReviewForm: form } });
    await getCompanyReviewForm("de");
    expect(gqlFetch.mock.calls[0][1]).toEqual({ orderId: null, guestEmail: null, locale: "de" });
  });

  it("answers null when the backend can't say", async () => {
    gqlFetch.mockRejectedValue(new Error("down"));
    expect(await getCompanyReviewForm("de")).toBeNull();
  });
});

describe("companyReviewPageSize", () => {
  it.each([
    [5, 5],
    ["8", 8],
    [20, 20],
    [21, 20],
    [0, 5],
    [-3, 5],
    [2.5, 5],
    ["", 5],
    ["many", 5],
    [undefined, 5],
    [null, 5],
  ])("reads %s as %i", (raw, want) => {
    expect(companyReviewPageSize(raw)).toBe(want);
  });
});

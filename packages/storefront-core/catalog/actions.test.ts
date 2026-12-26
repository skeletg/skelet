import { beforeEach, expect, it, vi } from "vitest";

const browseFacetValues = vi.fn();
vi.mock("./read", () => ({ browseFacetValues: (...a: unknown[]) => browseFacetValues(...a) }));

const { facetValuesAction } = await import("./actions");

beforeEach(() => {
  browseFacetValues.mockReset();
  browseFacetValues.mockResolvedValue({ buckets: [], hasMore: false });
});

it("asks for one page of the facet under the listing's own query and filter", async () => {
  const filter = { categoryId: "c1", attributes: [{ slug: "color", values: ["red"] }] };
  await facetValuesAction({ slug: "brand", scope: { query: "tyre", filter }, search: "  mich ", offset: 50 });
  expect(browseFacetValues).toHaveBeenCalledWith({ slug: "brand", query: "tyre", filter, search: "mich", limit: 50, offset: 50 });
});

it("never reaches the backend without a facet to ask about", async () => {
  // An action is a public endpoint - the argument is whatever the caller sent
  for (const input of [null, {}, { slug: "" }, { slug: 7 }]) {
    expect(await facetValuesAction(input as never)).toEqual({ buckets: [], hasMore: false });
  }
  expect(browseFacetValues).not.toHaveBeenCalled();
});

it("bounds what it forwards", async () => {
  await facetValuesAction({ slug: "brand", scope: "nope" as never, search: "x".repeat(500), offset: -3 });
  const sent = browseFacetValues.mock.calls[0][0];
  expect(sent.search).toHaveLength(64);
  expect(sent).toMatchObject({ query: null, filter: null, offset: 0, limit: 50 });

  await facetValuesAction({ slug: "brand", scope: { query: "   " }, offset: 1.5 });
  expect(browseFacetValues.mock.calls[1][0]).toMatchObject({ query: null, search: null, offset: 0 });
});

import { beforeEach, expect, it, vi } from "vitest";

const { gqlFetch } = vi.hoisted(() => ({ gqlFetch: vi.fn() }));
vi.mock("../graphql", () => ({ gqlFetch }));
vi.mock("../config/read", () => ({ surfaceCacheOpts: async () => ({}) }));

const { getCollection } = await import("./read");

// Braces on purpose: a function returned from beforeEach is run as its teardown, and mockReset returns the mock
beforeEach(() => {
  gqlFetch.mockReset();
});

it("answers no collection when the backend says there is none", async () => {
  gqlFetch.mockImplementation(async () => {
    throw new Error("collection not found");
  });
  expect(await getCollection("c1")).toEqual({ collection: null });
});

it("throws when the backend can't answer, so an outage isn't rendered and cached as a 404", async () => {
  gqlFetch.mockImplementation(async () => {
    throw new Error("We couldn't reach the store just now.");
  });
  await expect(getCollection("c2")).rejects.toThrow("couldn't reach the store");
});

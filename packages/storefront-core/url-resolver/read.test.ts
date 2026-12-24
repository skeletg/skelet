import { beforeEach, expect, it, vi } from "vitest";

const { gqlFetch } = vi.hoisted(() => ({ gqlFetch: vi.fn() }));
vi.mock("../graphql", () => ({ gqlFetch }));
vi.mock("../config/read", () => ({ surfaceCacheOpts: async () => ({}) }));
vi.mock("../catalog/read", () => ({ CATALOG_SURFACE: "catalog" }));

const { resolveRoute } = await import("./read");

// Braces on purpose: a function returned from beforeEach is run as its teardown, and mockReset returns the mock
beforeEach(() => {
  gqlFetch.mockReset();
});

// The catch-all 404s on null and a static page keeps that answer for its revalidate window, so null has to mean the
// backend said "nothing here" - never that it couldn't be asked
it("answers what lives at a path", async () => {
  const route = { kind: "PRODUCT", entityId: "p1", redirectTo: null, redirectStatusCode: null };
  gqlFetch.mockResolvedValue({ data: { route } });
  expect(await resolveRoute("/red-shoes")).toEqual(route);
});

it("answers null when the backend knows the path and nothing lives there", async () => {
  gqlFetch.mockResolvedValue({ data: { route: null } });
  expect(await resolveRoute("no-such-page")).toBeNull();
});

it("asks nothing for an empty path", async () => {
  expect(await resolveRoute("  ")).toBeNull();
  expect(gqlFetch).not.toHaveBeenCalled();
});

it("throws when the backend can't answer, instead of calling it not found", async () => {
  gqlFetch.mockImplementation(async () => {
    throw new Error("We couldn't reach the store just now.");
  });
  await expect(resolveRoute("red-shoes")).rejects.toThrow("couldn't reach the store");
});

import { beforeEach, expect, it, vi } from "vitest";

const gqlFetch = vi.hoisted(() => vi.fn());
vi.mock("../graphql", async (original) => ({ ...(await original<typeof import("../graphql")>()), gqlFetch }));
vi.mock("../cart/read", () => ({ getCart: async () => ({ id: "cart-1" }) }));
vi.mock("../revalidate", () => ({ revalidateAccount: vi.fn() }));

const { moveToCartAction } = await import("./actions");
const { GraphQLRequestError } = await import("../graphql");

vi.spyOn(console, "warn").mockImplementation(() => {});
beforeEach(() => {
  gqlFetch.mockReset();
});

const refuse = (code: string, cls: string, message: string, requestId?: string) =>
  gqlFetch.mockRejectedValue(new GraphQLRequestError(message, [{ message, extensions: { code, class: cls, request_id: requestId } }]));

it("answers with the cart when the item moved", async () => {
  gqlFetch.mockResolvedValue({ data: {} });
  expect(await moveToCartAction("p1")).toEqual({ ok: true, cart: { id: "cart-1" } });
});

it("says a product that needs options chosen by its key", async () => {
  refuse("PRODUCT_OPTIONS_REQUIRED", "VALIDATION", "add to cart rejected: product has required options");
  expect(await moveToCartAction("p1")).toEqual({ ok: false, error: "needsOptions" });
});

it("shows the backend's sentence for a refusal it has no words for, without the prefix of a refused add", async () => {
  refuse("ACME_REGION_BLOCKED", "FORBIDDEN", "add to cart rejected: not sold in your region");
  expect(await moveToCartAction("p1")).toEqual({ ok: false, error: "not sold in your region" });
});

it("says a fault as the shop's, with the request id to quote", async () => {
  refuse("INTERNAL", "INTERNAL", "internal error", "req-1");
  expect(await moveToCartAction("p1")).toEqual({ ok: false, error: "serverFault", ref: "req-1" });
});

import type { TypedDocumentNode } from "@graphql-typed-document-node/core";
import { parse } from "graphql";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

const CHANNEL = "56d051bc-0131-4476-bc0b-121d80290684";
let gqlMod: typeof import("./gql");

beforeAll(async () => {
  process.env.BACKEND_INTERNAL_URL = "http://backend.test";
  gqlMod = await import("./gql");
  // The request the core's client reads the channel from - Astro's middleware answers it in the app
  (await import("@skelet/storefront-core/testing")).useTestRequest({ channelId: async () => CHANNEL });
});

afterEach(() => vi.unstubAllGlobals());

type Ping = { ping: boolean };
const doc = parse("query Ping { ping }") as TypedDocumentNode<Ping, Record<string, never>>;
const withVars = doc as unknown as TypedDocumentNode<Ping, { a: number }>;

function stubFetch(res: Response | Error) {
  const fetch = vi.fn(async () => {
    if (res instanceof Error) throw res;
    return res;
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

describe("gql", () => {
  it("sends the pinned channel, the operation name and the variables", async () => {
    const fetch = stubFetch(Response.json({ data: { ping: true } }));
    const data = await gqlMod.gql(withVars, { a: 1 });
    expect(data).toEqual({ ping: true });
    const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("http://backend.test/api/front/graphql");
    expect((init.headers as Record<string, string>)["X-Channel-Id"]).toBe(CHANNEL);
    expect(JSON.parse(String(init.body))).toMatchObject({ operationName: "Ping", variables: { a: 1 } });
  });

  it("surfaces the backend's error code", async () => {
    stubFetch(Response.json({ errors: [{ message: "only 2 left", extensions: { code: "CART_INSUFFICIENT_STOCK", class: "CONFLICT" } }] }));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ message: "only 2 left", code: "CART_INSUFFICIENT_STOCK" });
  });

  it("reports a non-200 or an unreachable backend as UNAVAILABLE", async () => {
    stubFetch(new Response("nope", { status: 502 }));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ code: "UNAVAILABLE", fault: true });
    stubFetch(new TypeError("ECONNREFUSED"));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ code: "UNAVAILABLE", fault: true });
  });

  // The class says whose failure it is. A fault can carry a code of its own, and its message is "internal error"
  it("tells a fault from a refusal by the class, and keeps the request id", async () => {
    stubFetch(Response.json({ errors: [{ message: "internal error", extensions: { code: "SEARCH_UNAVAILABLE", class: "UNAVAILABLE", request_id: "req-7" } }] }));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ code: "SEARCH_UNAVAILABLE", fault: true, requestId: "req-7" });
    stubFetch(Response.json({ errors: [{ message: "only 2 left", extensions: { code: "CART_INSUFFICIENT_STOCK", class: "CONFLICT", request_id: "req-8" } }] }));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ fault: false, requestId: "req-8" });
  });

  it("hands on what else the refusal carried", async () => {
    stubFetch(Response.json({ errors: [{ message: "the total changed", extensions: { code: "CHECKOUT_TOTAL_CHANGED", class: "CONFLICT", totalCents: 4600 } }] }));
    await expect(gqlMod.gql(doc)).rejects.toMatchObject({ code: "CHECKOUT_TOTAL_CHANGED", extensions: { totalCents: 4600 } });
  });
});

describe("shopperMessage", () => {
  it("passes a resolver's own message through", () => {
    expect(gqlMod.shopperMessage(new gqlMod.GqlError("only 2 left", "CART_INSUFFICIENT_STOCK"), "fallback")).toBe("only 2 left");
  });

  it("hides outages and internal errors behind the fallback", () => {
    const spy = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(gqlMod.shopperMessage(new gqlMod.GqlError("backend HTTP 502", "UNAVAILABLE"), "fallback")).toBe("fallback");
    expect(gqlMod.shopperMessage(new Error("boom"), "fallback")).toBe("fallback");
    spy.mockRestore();
  });

  // A fault with a code of its own used to be read as a refusal, and the shopper read "internal error"
  it("hides a fault whatever its code, and gives the id to quote", () => {
    const fault = new gqlMod.GqlError("internal error", "SEARCH_UNAVAILABLE", {}, { requestId: "req-7", fault: true });
    expect(gqlMod.shopperMessage(fault, "That didn't work - please try again.")).toBe("That didn't work - please try again. (ref: req-7)");
  });
});

// A core action names a message key. This template keeps no message file
describe("actionError", () => {
  it("says a key this template has words for", () => {
    expect(gqlMod.shopperMessage(gqlMod.actionError({ error: "missingProduct" }), "fallback")).toBe("That product isn't available.");
  });

  it("shows the backend's own sentence for a key it has no words for", () => {
    const err = gqlMod.actionError({ error: "notEnoughStock", backendText: "only 2 left in stock", code: "CART_INSUFFICIENT_STOCK" });
    expect(err).toMatchObject({ code: "CART_INSUFFICIENT_STOCK", fault: false });
    expect(gqlMod.shopperMessage(err, "fallback")).toBe("only 2 left in stock");
  });

  // A code the storefront has no key for: the action answers with the backend's sentence in both places
  it("shows a sentence the action passed through as it is", () => {
    const passed = { error: "you must be 18 to order this", backendText: "you must be 18 to order this", code: "ACME_AGE_CHECK_REQUIRED" };
    expect(gqlMod.shopperMessage(gqlMod.actionError(passed), "fallback")).toBe("you must be 18 to order this");
  });

  it("never shows a key: one with no words and no sentence reads as the plain failure", () => {
    expect(gqlMod.shopperMessage(gqlMod.actionError({ error: "notEnoughStock" }), "fallback")).toBe("We couldn't add that to your cart - please try again.");
  });

  it.each(["serverFault", "storeUnreachable"])("reads %s as the store's failure, with the id to quote", (key) => {
    const err = gqlMod.actionError({ error: key, ref: "req-9" });
    expect(err.fault).toBe(true);
    expect(gqlMod.shopperMessage(err, "That didn't work - please try again.")).toBe("That didn't work - please try again. (ref: req-9)");
  });
});

describe("referenceOf", () => {
  it("reads the request id off whatever was thrown", () => {
    expect(gqlMod.referenceOf(new gqlMod.GqlError("x", "UNAVAILABLE", {}, { requestId: "req-1" }))).toBe("req-1");
    expect(gqlMod.referenceOf({ requestId: "01JH30C5V2W9K7D4" })).toBe("01JH30C5V2W9K7D4");
  });

  // It is printed on a page: only an id in the shape the backend accepts
  it("has nothing for an error that names no request, or one that is not an id", () => {
    expect(gqlMod.referenceOf(new Error("boom"))).toBeUndefined();
    expect(gqlMod.referenceOf(undefined)).toBeUndefined();
    expect(gqlMod.referenceOf({ requestId: "<script>alert(1)</script>" })).toBeUndefined();
  });
});

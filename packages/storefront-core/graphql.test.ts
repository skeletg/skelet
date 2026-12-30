import { parse } from "graphql";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { useTestRequest } from "./testing";

useTestRequest({ headers: async () => new Headers(), cookies: async () => ({ get: () => undefined }) });
vi.mock("./locale/read", () => ({
  getCurrentChannelId: async () => "ch-1",
  getCurrentLocale: async () => "en",
}));

const { gqlFetch, GraphQLRequestError, BackendUnavailableError, logUnlessBackend, loadErrorMessage } = await import("./graphql");

const applyCoupon = parse("mutation ApplyCoupon { __typename }");
const product = parse("query Product { __typename }");

const fetchMock = vi.fn();
vi.stubGlobal("fetch", fetchMock);
const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
const error = vi.spyOn(console, "error").mockImplementation(() => {});
beforeEach(() => {
  fetchMock.mockReset();
  warn.mockClear();
  error.mockClear();
});
afterEach(() => vi.useRealTimers());

const sentHeaders = (call = 0) => fetchMock.mock.calls[call][1].headers as Record<string, string>;
const answer = (body: unknown, init: ResponseInit = {}) => new Response(JSON.stringify(body), init);
const refusal = (extensions: Record<string, unknown>, message = "promotion: code not found") => ({ errors: [{ message, extensions }] });

// Requirement 4.2: the storefront names each call, and the backend logs and answers under that name
it("sends each call an id of its own, in a shape the backend accepts", async () => {
  fetchMock.mockImplementation(async () => answer({ data: { __typename: "Mutation" } }));
  await gqlFetch(applyCoupon, {});
  await gqlFetch(applyCoupon, {});
  const first = sentHeaders(0)["X-Request-Id"];
  const second = sentHeaders(1)["X-Request-Id"];
  expect(first).toMatch(/^[A-Za-z0-9._-]{4,64}$/); // httpx.ValidRequestID
  expect(second).toMatch(/^[A-Za-z0-9._-]{4,64}$/);
  expect(first).not.toBe(second);
});

// Every header is part of the framework's cache key: an id per call would give each call an entry of its own
it("sends no id with a read the framework caches", async () => {
  fetchMock.mockImplementation(async () => answer({ data: { __typename: "Query" } }));
  await gqlFetch(product, {}, { cache: "force-cache", tags: ["product:p1"] });
  expect(sentHeaders()).not.toHaveProperty("X-Request-Id");
});

it("logs nothing for a call that went through", async () => {
  fetchMock.mockResolvedValue(answer({ data: { __typename: "Mutation" } }));
  await gqlFetch(applyCoupon, {});
  expect(warn).not.toHaveBeenCalled();
  expect(error).not.toHaveBeenCalled();
});

// Requirement 9.5: one line, with the operation, the code, the class and the request id
it("logs a refusal once, as a warning, and carries the backend's id on the error", async () => {
  fetchMock.mockResolvedValue(
    answer(refusal({ code: "PROMOTION_CODE_NOT_FOUND", class: "VALIDATION", request_id: "req-from-body" }), { headers: { "X-Request-Id": "req-from-header" } }),
  );
  const err = await gqlFetch(applyCoupon, {}).catch((e: unknown) => e);
  expect(err).toBeInstanceOf(GraphQLRequestError);
  const refused = err as InstanceType<typeof GraphQLRequestError>;
  expect(refused.requestId).toBe("req-from-body");
  expect(refused.digest).toBe("req-from-body"); // what Next hands error.tsx
  expect(refused.message).toBe("promotion: code not found");

  expect(error).not.toHaveBeenCalled();
  expect(warn).toHaveBeenCalledTimes(1);
  expect(warn.mock.calls[0][0]).toBe(
    "backend call ApplyCoupon was answered: promotion: code not found code=PROMOTION_CODE_NOT_FOUND class=VALIDATION request_id=req-from-body",
  );
});

it("logs a fault as an error", async () => {
  fetchMock.mockResolvedValue(answer(refusal({ code: "INTERNAL", class: "INTERNAL", request_id: "req-9" }, "internal error")));
  await expect(gqlFetch(applyCoupon, {})).rejects.toBeInstanceOf(GraphQLRequestError);
  expect(warn).not.toHaveBeenCalled();
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toBe("backend call ApplyCoupon was answered: internal error code=INTERNAL class=INTERNAL request_id=req-9");
});

it("falls back to the answer's header, then to the id it sent, when the error names none", async () => {
  fetchMock.mockResolvedValueOnce(answer(refusal({ code: "CART_EMPTY", class: "VALIDATION" }), { headers: { "X-Request-Id": "req-from-header" } }));
  const fromHeader = (await gqlFetch(applyCoupon, {}).catch((e: unknown) => e)) as InstanceType<typeof GraphQLRequestError>;
  expect(fromHeader.requestId).toBe("req-from-header");

  fetchMock.mockResolvedValueOnce(answer(refusal({ code: "CART_EMPTY", class: "VALIDATION" })));
  const fromSent = (await gqlFetch(applyCoupon, {}).catch((e: unknown) => e)) as InstanceType<typeof GraphQLRequestError>;
  expect(fromSent.requestId).toBe(sentHeaders(1)["X-Request-Id"]);
});

it("logs a backend that answered with a bad status once, with the id it answered under", async () => {
  fetchMock.mockResolvedValue(new Response("upstream down", { status: 503, statusText: "Service Unavailable", headers: { "X-Request-Id": "req-503" } }));
  const err = (await gqlFetch(applyCoupon, {}).catch((e: unknown) => e)) as InstanceType<typeof BackendUnavailableError>;
  expect(err).toBeInstanceOf(BackendUnavailableError);
  expect(err.requestId).toBe("req-503");
  expect(err.digest).toBe("req-503");
  expect(err.message).not.toMatch(/503|http|ApplyCoupon/i); // what a page may show the shopper
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(/^backend call ApplyCoupon answered HTTP 503 Service Unavailable from \S+ code=- class=- request_id=req-503$/);
});

it("logs a backend that could not be reached once, with the id the call was sent with", async () => {
  fetchMock.mockRejectedValue(new TypeError("fetch failed"));
  const err = (await gqlFetch(applyCoupon, {}).catch((e: unknown) => e)) as InstanceType<typeof BackendUnavailableError>;
  expect(err).toBeInstanceOf(BackendUnavailableError);
  const sent = sentHeaders()["X-Request-Id"];
  expect(err.requestId).toBe(sent);
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(new RegExp(`^backend call ApplyCoupon could not reach \\S+: fetch failed code=- class=- request_id=${sent}$`));
});

it("leaves an error with no id for Next to hash", async () => {
  fetchMock.mockRejectedValue(new TypeError("fetch failed"));
  const err = (await gqlFetch(product, {}, { cache: "force-cache" }).catch((e: unknown) => e)) as InstanceType<typeof BackendUnavailableError>;
  expect(err.requestId).toBeUndefined();
  expect(err.digest).toBeUndefined();
});

// The catch around an action used to log the error a second time
it("does not log a backend failure again where it is caught, and still logs anything else", () => {
  logUnlessBackend("address delete failed", new GraphQLRequestError("address not found", [], "req-1"));
  logUnlessBackend("address delete failed", new BackendUnavailableError("down", "req-2"));
  expect(loadErrorMessage("orders load failed", new GraphQLRequestError("x", []), "Orders could not be loaded.")).toBe("Orders could not be loaded.");
  expect(error).not.toHaveBeenCalled();

  const bug = new TypeError("cannot read properties of undefined");
  logUnlessBackend("address delete failed", bug);
  expect(error).toHaveBeenCalledExactlyOnceWith("address delete failed:", bug);
});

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

// Requirement 15.1: a call gives up after a deadline, and that reads as the store being out of reach

// A backend that takes the connection and says nothing - until the call is aborted, as fetch does
const neverAnswers = (_url: string, init: RequestInit) =>
  new Promise<Response>((_resolve, reject) => {
    init.signal?.addEventListener("abort", () => reject(init.signal!.reason));
  });

// A backend that sends its headers at once and then never finishes the body
const stallsInTheBody = async (_url: string, init: RequestInit) =>
  new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('{"data":'));
        init.signal?.addEventListener("abort", () => controller.error(init.signal!.reason));
      },
    }),
  );

// Where a call stands once `ms` have gone by on the clock
async function after<T>(ms: number, call: Promise<T>): Promise<"waiting" | { error: unknown } | { data: T }> {
  let outcome: "waiting" | { error: unknown } | { data: T } = "waiting";
  call.then(
    (data) => (outcome = { data }),
    (error: unknown) => (outcome = { error }),
  );
  await vi.advanceTimersByTimeAsync(ms);
  return outcome;
}

const placeOrder = parse("mutation PlaceOrder { order: placeOrder { __typename } }");

it.each([
  ["a read", product, 10_000],
  ["a write", applyCoupon, 30_000],
  ["a checkout write, which the backend gives 60 seconds, by its field and not its alias", placeOrder, 65_000],
])("gives up on %s that is never answered, and not a moment sooner", async (_what, document, limit) => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(neverAnswers);
  const call = gqlFetch(document, {});

  expect(await after(limit - 1, call)).toBe("waiting");
  const out = (await after(1, call)) as { error: InstanceType<typeof BackendUnavailableError> };

  expect(out.error).toBeInstanceOf(BackendUnavailableError);
  const sent = sentHeaders()["X-Request-Id"];
  expect(out.error.requestId).toBe(sent);
  expect(out.error.message).not.toMatch(/ms|deadline|http/i); // what a page may show the shopper
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(new RegExp(`^backend call \\w+ gave up after ${limit} ms waiting for \\S+ code=- class=- request_id=${sent}$`));
  expect(fetchMock).toHaveBeenCalledTimes(1);
});

it("waits as long as the caller says, in place of the operation's own limit", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(neverAnswers);

  const short = gqlFetch(product, {}, { timeoutMs: 2_000 });
  expect(await after(1_999, short)).toBe("waiting");
  expect(((await after(1, short)) as { error: unknown }).error).toBeInstanceOf(BackendUnavailableError);

  const long = gqlFetch(product, {}, { timeoutMs: 45_000 });
  expect(await after(44_999, long)).toBe("waiting");
  expect(((await after(1, long)) as { error: unknown }).error).toBeInstanceOf(BackendUnavailableError);
});

it("counts a body that never finishes against the same deadline", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(stallsInTheBody);
  const call = gqlFetch(product, {});

  expect(await after(9_999, call)).toBe("waiting");
  const out = (await after(1, call)) as { error: unknown };

  expect(out.error).toBeInstanceOf(BackendUnavailableError);
  expect(error.mock.calls[0][0]).toMatch(/gave up after 10000 ms/);
});

it("leaves the caller's own cancel to the caller: no outage, no log line", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(neverAnswers);
  const caller = new AbortController();
  const call = gqlFetch(product, {}, { signal: caller.signal });

  expect(await after(500, call)).toBe("waiting");
  const left = new DOMException("the shopper left", "AbortError");
  caller.abort(left);
  const out = (await after(0, call)) as { error: unknown };

  expect(out.error).toBe(left);
  expect(out.error).not.toBeInstanceOf(BackendUnavailableError);
  expect(error).not.toHaveBeenCalled();
});

it("leaves no timer behind a call that was answered, or one that failed", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(async () => answer({ data: { __typename: "Query" } }));
  await gqlFetch(product, {});
  expect(vi.getTimerCount()).toBe(0);

  fetchMock.mockRejectedValue(new TypeError("fetch failed"));
  await gqlFetch(applyCoupon, {}).catch(() => {});
  expect(vi.getTimerCount()).toBe(0);

  // A read is tried twice, and leaves nothing behind once the second try has failed too
  const read = gqlFetch(product, {});
  await after(1_000, read);
  expect(fetchMock).toHaveBeenCalledTimes(4);
  expect(vi.getTimerCount()).toBe(0);
});

// Requirements 15.2-15.4: a read that ran into an outage is tried once more, a write never, and a read that was tried
// twice leaves one line for both tries

const outage = (requestId: string) => refusal({ code: "DEPENDENCY_UNAVAILABLE", class: "UNAVAILABLE", retryable: true, request_id: requestId }, "internal error");
const timedOut = (requestId: string) => refusal({ code: "TIMEOUT", class: "UNAVAILABLE", request_id: requestId }, "internal error");
const went = (requestId: string) => answer({ data: { __typename: "Query" } }, { headers: { "X-Request-Id": requestId } });
// No jitter, so the pause can be read off the clock
const steady = () => vi.spyOn(Math, "random").mockReturnValue(0);

it("asks a read once more, a quarter of a second later, when the backend could not be reached", async () => {
  vi.useFakeTimers();
  const random = steady();
  fetchMock.mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementationOnce(async () => went("req-second"));
  const call = gqlFetch(product, {});

  expect(await after(249, call)).toBe("waiting");
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(await after(1, call)).toEqual({ data: { data: { __typename: "Query" } } });
  expect(fetchMock).toHaveBeenCalledTimes(2);

  // Each try names itself, so each is found in the backend's log
  const first = sentHeaders(0)["X-Request-Id"];
  const sentAgain = fetchMock.mock.calls[1][1].headers["X-Request-Id"] as string;
  expect(sentAgain).toMatch(/^[A-Za-z0-9._-]{4,64}$/);
  expect(sentAgain).not.toBe(first);
  // One line for both tries - a warning, since the shopper got their page
  expect(error).not.toHaveBeenCalled();
  expect(warn).toHaveBeenCalledTimes(1);
  expect(warn.mock.calls[0][0]).toMatch(
    /^backend call Product was tried twice: first could not reach \S+: fetch failed code=- class=- request_id=\S+; then went through request_id=req-second$/,
  );
  random.mockRestore();
});

it("stretches the pause by up to a fifth", async () => {
  vi.useFakeTimers();
  const random = vi.spyOn(Math, "random").mockReturnValue(1);
  fetchMock.mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementationOnce(async () => went("req-2"));
  const call = gqlFetch(product, {});

  expect(await after(299, call)).toBe("waiting");
  expect(await after(1, call)).not.toBe("waiting");
  random.mockRestore();
});

it.each([502, 503, 504])("asks a read once more after a %i", async (status) => {
  vi.useFakeTimers();
  fetchMock
    .mockImplementationOnce(async () => new Response("down", { status, statusText: "Unavailable", headers: { "X-Request-Id": "req-first" } }))
    .mockImplementationOnce(async () => went("req-second"));

  const out = await after(400, gqlFetch(product, {}));

  expect(out).toEqual({ data: { data: { __typename: "Query" } } });
  expect(warn.mock.calls[0][0]).toMatch(
    new RegExp(`^backend call Product was tried twice: first answered HTTP ${status} Unavailable from \\S+ code=- class=- request_id=req-first; then went through request_id=req-second$`),
  );
});

it("asks a read once more when the backend marked its error retryable", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementationOnce(async () => answer(outage("req-first"))).mockImplementationOnce(async () => went("req-second"));

  const out = await after(400, gqlFetch(product, {}));

  expect(out).toEqual({ data: { data: { __typename: "Query" } } });
  expect(warn.mock.calls[0][0]).toBe(
    "backend call Product was tried twice: first was answered: internal error code=DEPENDENCY_UNAVAILABLE class=UNAVAILABLE request_id=req-first; then went through request_id=req-second",
  );
});

it("tries a read twice and no more: the second failure is the one the page gets, and the line has both", async () => {
  vi.useFakeTimers();
  fetchMock.mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementation(async () => answer(outage("req-second")));

  const out = (await after(5_000, gqlFetch(product, {}))) as { error: InstanceType<typeof GraphQLRequestError> };

  expect(out.error).toBeInstanceOf(GraphQLRequestError);
  expect(out.error.requestId).toBe("req-second");
  expect(fetchMock).toHaveBeenCalledTimes(2);
  expect(warn).not.toHaveBeenCalled();
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(
    /^backend call Product was tried twice: first could not reach \S+: fetch failed code=- class=- request_id=\S+; then was answered: internal error code=DEPENDENCY_UNAVAILABLE class=UNAVAILABLE request_id=req-second$/,
  );
});

it("says a second try that was refused as the refusal it is", async () => {
  vi.useFakeTimers();
  fetchMock
    .mockImplementationOnce(async () => new Response("down", { status: 503, statusText: "Service Unavailable" }))
    .mockImplementationOnce(async () => answer(refusal({ code: "PRODUCT_NOT_FOUND", class: "NOT_FOUND", request_id: "req-second" }, "no such product")));

  const out = (await after(400, gqlFetch(product, {}))) as { error: InstanceType<typeof GraphQLRequestError> };

  expect(out.error.message).toBe("no such product");
  expect(error).not.toHaveBeenCalled();
  expect(warn).toHaveBeenCalledTimes(1);
  expect(warn.mock.calls[0][0]).toMatch(/; then was answered: no such product code=PRODUCT_NOT_FOUND class=NOT_FOUND request_id=req-second$/);
});

it("never sends a write twice, whatever it failed with", async () => {
  vi.useFakeTimers();
  for (const failure of [
    async () => Promise.reject(new TypeError("fetch failed")),
    async () => new Response("down", { status: 503, statusText: "Service Unavailable" }),
    async () => answer(outage("req-1")),
  ]) {
    fetchMock.mockReset();
    error.mockClear();
    fetchMock.mockImplementation(failure);

    const out = await after(5_000, gqlFetch(applyCoupon, {}));

    expect(out).toHaveProperty("error");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(error).toHaveBeenCalledTimes(1);
    expect(error.mock.calls[0][0]).not.toMatch(/tried twice/);
  }
});

it("does not ask again for a TIMEOUT, a refusal, a fault nobody marked, or a status that is not a gateway's", async () => {
  vi.useFakeTimers();
  for (const failure of [
    async () => answer(timedOut("req-1")),
    // One part of the answer timing out is enough, even beside a part marked retryable
    async () => answer({ errors: [...outage("req-1").errors, ...timedOut("req-1").errors] }),
    async () => answer(refusal({ code: "PRODUCT_NOT_FOUND", class: "NOT_FOUND" })),
    async () => answer(refusal({ code: "INTERNAL", class: "INTERNAL" }, "internal error")),
    async () => new Response("boom", { status: 500, statusText: "Internal Server Error" }),
    async () => new Response("slow down", { status: 429, statusText: "Too Many Requests" }),
  ]) {
    fetchMock.mockReset();
    fetchMock.mockImplementation(failure);

    const out = await after(5_000, gqlFetch(product, {}));

    expect(out).toHaveProperty("error");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  }
});

it("does not ask again once the caller has left, during the first try or during the pause", async () => {
  vi.useFakeTimers();
  const left = new DOMException("the shopper left", "AbortError");

  fetchMock.mockImplementation(neverAnswers);
  const during = new AbortController();
  const first = gqlFetch(product, {}, { signal: during.signal });
  await after(100, first);
  during.abort(left);
  expect(await after(5_000, first)).toEqual({ error: left });
  expect(fetchMock).toHaveBeenCalledTimes(1);

  fetchMock.mockReset();
  fetchMock.mockRejectedValue(new TypeError("fetch failed"));
  const pausing = new AbortController();
  const second = gqlFetch(product, {}, { signal: pausing.signal });
  expect(await after(100, second)).toBe("waiting"); // in the pause
  pausing.abort(left);
  expect(await after(5_000, second)).toEqual({ error: left });
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(error).not.toHaveBeenCalled();
  expect(warn).not.toHaveBeenCalled();
  expect(vi.getTimerCount()).toBe(0);
});

it("holds both tries and the pause to the one deadline", async () => {
  vi.useFakeTimers();
  // The first try fails at once, the second is never answered: the page waits ten seconds in all, not ten more
  fetchMock.mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementation(neverAnswers);
  const call = gqlFetch(product, {});

  expect(await after(9_999, call)).toBe("waiting");
  const out = (await after(1, call)) as { error: unknown };

  expect(out.error).toBeInstanceOf(BackendUnavailableError);
  expect(fetchMock).toHaveBeenCalledTimes(2);
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(/was tried twice: first could not reach .*; then gave up after 10000 ms waiting for \S+ code=- class=- request_id=\S+$/);
});

it("does not start a second try the deadline leaves no time for", async () => {
  vi.useFakeTimers();
  fetchMock.mockImplementation(async () => new Response("down", { status: 503, statusText: "Service Unavailable", headers: { "X-Request-Id": "req-first" } }));

  const out = (await after(1_000, gqlFetch(product, {}, { timeoutMs: 100 }))) as { error: unknown };

  expect(out.error).toBeInstanceOf(BackendUnavailableError);
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(/was tried twice: first answered HTTP 503 .* request_id=req-first; then gave up after 100 ms waiting for \S+ code=- class=- request_id=-$/);
});

it("tries a read the framework caches again too, still without an id of its own", async () => {
  vi.useFakeTimers();
  fetchMock.mockRejectedValueOnce(new TypeError("fetch failed")).mockImplementationOnce(async () => went("req-named-by-the-backend"));

  const out = await after(400, gqlFetch(product, {}, { cache: "force-cache", tags: ["product:p1"] }));

  expect(out).toHaveProperty("data");
  expect(sentHeaders(0)).not.toHaveProperty("X-Request-Id");
  expect(sentHeaders(1)).not.toHaveProperty("X-Request-Id");
  expect(warn.mock.calls[0][0]).toMatch(/first could not reach \S+: fetch failed code=- class=- request_id=-; then went through request_id=req-named-by-the-backend$/);
});

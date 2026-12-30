import { parse } from "graphql";
import { beforeEach, expect, it, vi } from "vitest";
import { useTestRequest } from "./testing";

useTestRequest({ headers: async () => new Headers(),
  cookies: async () => ({ get: () => undefined }) });
vi.mock("./locale/read", () => ({
  getCurrentChannelId: async () => "ch-1",
  getCurrentLocale: async () => "en",
}));

const { gqlFetch } = await import("./graphql");
const { ProductDocument } = await import("./catalog/operations.gql");

const fetchMock = vi.fn();
vi.stubGlobal("fetch", fetchMock);
beforeEach(() => {
  fetchMock.mockReset().mockResolvedValue(new Response(JSON.stringify({ data: { product: null } })));
});
const body = () => JSON.parse(fetchMock.mock.calls[0][1].body as string) as Record<string, unknown>;

// The backend's response cache allowlists by operationName - a body without it is never cached, however public the read
it("names the operation in the request body", async () => {
  await gqlFetch(ProductDocument, { id: "p1" });
  expect(body().operationName).toBe("Product");
  expect(body().query).toMatch(/^query Product\b/);
});

it("sends no operationName for an unnamed document", async () => {
  await gqlFetch(parse("{ __typename }"), {});
  expect(body()).not.toHaveProperty("operationName");
});

// A read is asked a second time before it fails (graphql.test.ts), so the outage here lasts through both tries
it("turns a transport failure or a bad status into the backend-unavailable error", async () => {
  const { BackendUnavailableError } = await import("./graphql");
  const quiet = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.useFakeTimers();
  try {
    fetchMock.mockRejectedValue(new TypeError("fetch failed"));
    const unreachable = gqlFetch(ProductDocument, { id: "p1" }).catch((e: unknown) => e);
    await vi.advanceTimersByTimeAsync(400);
    expect(await unreachable).toBeInstanceOf(BackendUnavailableError);

    fetchMock.mockReset().mockImplementation(async () => new Response("down", { status: 502 }));
    const refused = gqlFetch(ProductDocument, { id: "p1" }).catch((e: unknown) => e);
    await vi.advanceTimersByTimeAsync(400);
    const err = await refused;
    expect(err).toBeInstanceOf(BackendUnavailableError);
    expect((err as Error).message).not.toMatch(/Product|8080|http/);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  } finally {
    vi.useRealTimers();
    quiet.mockRestore();
  }
});

it("sends no session with a read asked for as public", async () => {
  useTestRequest({ headers: async () => new Headers(), cookies: async () => ({ get: (n: string) => (n === "storefront_access_token" ? { value: "tok" } : undefined) }) });
  const { parse: parseDoc } = await import("graphql");
  const doc = parseDoc("query ShopHome { __typename }");
  fetchMock.mockImplementation(async () => new Response(JSON.stringify({ data: { __typename: "Query" } })));
  await gqlFetch(doc, {});
  expect((fetchMock.mock.calls[0][1].headers as Record<string, string>).Authorization).toBe("Bearer tok");
  await gqlFetch(doc, {}, { public: true });
  expect((fetchMock.mock.calls[1][1].headers as Record<string, string>).Authorization).toBeUndefined();
});

// Next hashes every request header into its data-cache key, so a cached read that names its shopper is cached once per
// shopper. Two different shoppers asking the same cached thing have to make the same request
it("sends nothing of the shopper with a read the framework caches for everyone", async () => {
  const shopper = (ip: string, ua: string, aid: string) => {
    const jar = new Map([["storefront_consent", "v2:a1.d0.p0"], ["lens_aid", aid]]);
    useTestRequest({
      headers: async () => new Headers({ "x-forwarded-for": ip, "user-agent": ua }),
      cookies: async () => ({ get: (n: string) => (jar.has(n) ? { value: jar.get(n) } : undefined) }),
    });
  };
  const sent = (call: number) => fetchMock.mock.calls[call][1].headers as Record<string, string>;
  fetchMock.mockImplementation(async () => new Response(JSON.stringify({ data: { product: null } })));

  shopper("203.0.113.7", "Firefox", "visitor-a");
  await gqlFetch(ProductDocument, { id: "p1" }, { cache: "force-cache", revalidate: 300 });
  shopper("198.51.100.9", "Safari", "visitor-b");
  await gqlFetch(ProductDocument, { id: "p1" }, { cache: "force-cache", revalidate: 300 });
  expect(sent(0)).toEqual(sent(1));
  expect(Object.keys(sent(0)).sort()).toEqual(["Content-Type", "Locale", "X-Channel-Id"]);

  // The same read uncached is made for that shopper, and says so - the backend's per-IP limits and the visitor's own
  // activity depend on it
  await gqlFetch(ProductDocument, { id: "p1" });
  expect(sent(2)).toMatchObject({ "X-Forwarded-For": "198.51.100.9", "User-Agent": "Safari", "X-Anon-Id": "visitor-b" });
});

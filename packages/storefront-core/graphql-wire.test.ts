import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { parse } from "graphql";
import { afterAll, beforeEach, expect, it, vi } from "vitest";
import { useTestRequest } from "./testing";

// graphql.test.ts holds the rules, against a fetch it makes up. This is the same client with the real fetch and a real
// socket on the other end: a backend that drops the connection, one that takes it and says nothing, one that stops
// halfway through its answer, and one that comes back

// What the backend does with each request, in order; once the script runs out it answers
type Step = "answer" | "reset" | "unavailable" | "silence" | "half";
let script: Step[] = [];
const seen: { id: string | undefined; hungUp: Promise<void> }[] = [];
const held = new Set<ServerResponse>();

const server = createServer((req: IncomingMessage, res: ServerResponse) => {
  // Hung up on: the caller closed the connection before this side had finished answering
  const hungUp = new Promise<void>((resolve) => res.on("close", () => !res.writableEnded && resolve()));
  seen.push({ id: req.headers["x-request-id"] as string | undefined, hungUp });
  const step = script.shift() ?? "answer";
  req.resume();
  switch (step) {
    case "reset":
      req.socket.destroy();
      return;
    case "unavailable":
      res.writeHead(503, { "X-Request-Id": "req-proxy" }).end("upstream down");
      return;
    case "silence":
      held.add(res);
      return;
    case "half":
      held.add(res);
      res.writeHead(200, { "Content-Type": "application/json" });
      res.write('{"data":');
      return;
    default:
      res.writeHead(200, { "Content-Type": "application/json", "X-Request-Id": "req-answered" }).end(JSON.stringify({ data: { __typename: "Query" } }));
  }
});
await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
vi.stubEnv("BACKEND_INTERNAL_URL", `http://127.0.0.1:${(server.address() as AddressInfo).port}`);

useTestRequest({ headers: async () => new Headers(), cookies: async () => ({ get: () => undefined }) });
vi.mock("./locale/read", () => ({
  getCurrentChannelId: async () => "ch-1",
  getCurrentLocale: async () => "en",
}));
const { gqlFetch, BackendUnavailableError } = await import("./graphql");

const product = parse("query Product { __typename }");
const applyCoupon = parse("mutation ApplyCoupon { __typename }");
const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
const error = vi.spyOn(console, "error").mockImplementation(() => {});

beforeEach(() => {
  script = [];
  seen.length = 0;
  warn.mockClear();
  error.mockClear();
});
afterAll(async () => {
  for (const res of held) res.destroy();
  server.closeAllConnections();
  await new Promise((resolve) => server.close(resolve));
  vi.unstubAllEnvs();
});

it("gets a read through a backend that dropped the first connection", async () => {
  script = ["reset"];

  const { data } = await gqlFetch(product, {});

  expect(data).toEqual({ __typename: "Query" });
  expect(seen).toHaveLength(2);
  expect(seen[0].id).not.toBe(seen[1].id);
  expect(error).not.toHaveBeenCalled();
  expect(warn).toHaveBeenCalledTimes(1);
  expect(warn.mock.calls[0][0]).toMatch(
    new RegExp(`^backend call Product was tried twice: first could not reach \\S+: .+ code=- class=- request_id=${seen[0].id}; then went through request_id=req-answered$`),
  );
});

it("gets a read through a proxy that answered 503 for a backend on its way back", async () => {
  script = ["unavailable"];

  const { data } = await gqlFetch(product, {});

  expect(data).toEqual({ __typename: "Query" });
  expect(seen).toHaveLength(2);
  expect(warn.mock.calls[0][0]).toMatch(/first answered HTTP 503 Service Unavailable from \S+ code=- class=- request_id=req-proxy; then went through/);
});

it("fails a read when the backend is still gone the second time, with both tries in one line", async () => {
  script = ["reset", "reset"];

  const err = await gqlFetch(product, {}).catch((e: unknown) => e);

  expect(err).toBeInstanceOf(BackendUnavailableError);
  expect(seen).toHaveLength(2);
  expect(warn).not.toHaveBeenCalled();
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(/^backend call Product was tried twice: first could not reach .+; then could not reach .+$/);
});

it("sends a write once, though the connection was dropped under it", async () => {
  script = ["reset"];

  const err = await gqlFetch(applyCoupon, {}).catch((e: unknown) => e);

  expect(err).toBeInstanceOf(BackendUnavailableError);
  expect(seen).toHaveLength(1);
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(/^backend call ApplyCoupon could not reach /);
});

it("gives up on a backend that takes the connection and says nothing, and hangs up on it", async () => {
  script = ["silence"];
  const began = Date.now();

  const err = await gqlFetch(product, {}, { timeoutMs: 300 }).catch((e: unknown) => e);

  const took = Date.now() - began;
  expect(err).toBeInstanceOf(BackendUnavailableError);
  expect(took).toBeGreaterThanOrEqual(290);
  expect(took).toBeLessThan(2_000);
  // Not asked again: time is what ran out. And the backend is not left holding a request nobody is waiting for
  expect(seen).toHaveLength(1);
  await seen[0].hungUp;
  expect(error).toHaveBeenCalledTimes(1);
  expect(error.mock.calls[0][0]).toMatch(new RegExp(`^backend call Product gave up after 300 ms waiting for \\S+ code=- class=- request_id=${seen[0].id}$`));
});

it("gives up on an answer that stops halfway through its body", async () => {
  script = ["half"];
  const began = Date.now();

  const err = await gqlFetch(product, {}, { timeoutMs: 300 }).catch((e: unknown) => e);

  expect(err).toBeInstanceOf(BackendUnavailableError);
  expect(Date.now() - began).toBeLessThan(2_000);
  expect(seen).toHaveLength(1);
  await seen[0].hungUp;
  expect(error.mock.calls[0][0]).toMatch(/^backend call Product gave up after 300 ms waiting for /);
});

it("hangs up when the caller leaves, and says nothing about it", async () => {
  script = ["silence"];
  const caller = new AbortController();
  const call = gqlFetch(product, {}, { signal: caller.signal }).catch((e: unknown) => e);
  await vi.waitFor(() => expect(seen).toHaveLength(1));

  caller.abort();
  const err = await call;

  expect(err).not.toBeInstanceOf(BackendUnavailableError);
  expect((err as Error).name).toBe("AbortError");
  await seen[0].hungUp;
  expect(seen).toHaveLength(1);
  expect(error).not.toHaveBeenCalled();
  expect(warn).not.toHaveBeenCalled();
});

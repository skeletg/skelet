import { afterEach, describe, expect, it, vi } from "vitest";

vi.mock("./shopper-headers", () => ({
  shopperHeaders: async () => ({ "X-Consent": "v2:a1.d0.p0", "X-Anon-Id": "visitor-1" }),
}));

const { proxyToBackend, MAX_PROXIED_BODY_BYTES, PROXY_HEADER_DEADLINE_MS } = await import("./backend-proxy");

afterEach(() => vi.unstubAllGlobals());

describe("proxyToBackend", () => {
  it("sends the shopper's consent and visitor from the storefront, not what the browser claimed", async () => {
    const fetchMock = vi.fn(async () => new Response("{}", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);
    const req = new Request("http://shop.example/t/forms/submit", {
      method: "POST",
      body: "{}",
      headers: {
        "X-Consent": "v2:a1.d1.p1",
        "X-Click-Ids": "gclid=forged",
        "X-Anon-Id": "someone-else",
        "X-Skelet-Client-IP": "1.1.1.1",
        "X-Skelet-Proxy-Key": "guess",
      },
    });
    await proxyToBackend(req, "http://backend");
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    const sent = init.headers as Headers;
    expect(url).toBe("http://backend/t/forms/submit");
    expect(sent.get("x-consent")).toBe("v2:a1.d0.p0");
    expect(sent.get("x-anon-id")).toBe("visitor-1");
    expect(sent.get("x-click-ids")).toBeNull();
    expect(sent.get("x-skelet-client-ip")).toBeNull();
    expect(sent.get("x-skelet-proxy-key")).toBeNull();
  });
});

// The backend refuses more than this on every proxied route, so the storefront in front of it has no reason to hold more
describe("proxyToBackend body limit", () => {
  const MiB = 1 << 20;

  function backend() {
    const fetchMock = vi.fn(async (_url: string, _init: RequestInit) => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", fetchMock);
    return fetchMock;
  }

  // A body that keeps coming a mebibyte at a time, and says how much of it was asked for and whether it was let go
  function endless(chunks: number) {
    const state = { pulled: 0, cancelled: false };
    const body = new ReadableStream<Uint8Array>({
      pull(controller) {
        if (state.pulled === chunks) return controller.close();
        state.pulled++;
        controller.enqueue(new Uint8Array(MiB));
      },
      cancel() {
        state.cancelled = true;
      },
    });
    return { body, state };
  }

  it("refuses a body that declares more than the limit, without reading it", async () => {
    const fetchMock = backend();
    const { body, state } = endless(64);
    const req = new Request("http://shop.example/t/collect", {
      method: "POST",
      body,
      headers: { "content-length": String(MAX_PROXIED_BODY_BYTES + 1) },
      duplex: "half",
    } as RequestInit);
    const res = await proxyToBackend(req, "http://backend");
    expect(res.status).toBe(413);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(state.pulled).toBeLessThanOrEqual(1);
  });

  it("stops reading a body that runs past the limit without declaring a length", async () => {
    const fetchMock = backend();
    const { body, state } = endless(64);
    const req = new Request("http://shop.example/t/rec", { method: "POST", body, duplex: "half" } as RequestInit);
    const res = await proxyToBackend(req, "http://backend");
    expect(res.status).toBe(413);
    expect(fetchMock).not.toHaveBeenCalled();
    expect(state.cancelled).toBe(true);
    // the limit and the few chunks a stream reads ahead - nowhere near the 64 on offer
    expect(state.pulled).toBeLessThanOrEqual(MAX_PROXIED_BODY_BYTES / MiB + 3);
  });

  it("forwards a body that is exactly at the limit, byte for byte", async () => {
    const fetchMock = backend();
    const sent = new Uint8Array(MAX_PROXIED_BODY_BYTES);
    for (let i = 0; i < sent.length; i += 4099) sent[i] = i % 251;
    const req = new Request("http://shop.example/t/collect", { method: "POST", body: sent });
    const res = await proxyToBackend(req, "http://backend");
    expect(res.status).toBe(204);
    const got = new Uint8Array(fetchMock.mock.calls[0]![1].body as ArrayBuffer);
    expect(got.byteLength).toBe(sent.byteLength);
    expect(Buffer.compare(Buffer.from(got), Buffer.from(sent))).toBe(0);
  });

  it("forwards a POST with no body, and a GET with none to read", async () => {
    const fetchMock = backend();
    await proxyToBackend(new Request("http://shop.example/t/collect", { method: "POST" }), "http://backend");
    expect((fetchMock.mock.calls[0]![1].body as ArrayBuffer).byteLength).toBe(0);
    await proxyToBackend(new Request("http://shop.example/media/t/w320/a.jpg"), "http://backend");
    expect(fetchMock.mock.calls[1]![1].body).toBeUndefined();
  });
});

// The backend is given a limit to start answering, and none to finish: a download is as long as it is
describe("proxyToBackend header deadline", () => {
  afterEach(() => vi.useRealTimers());

  it("answers 504 when the backend takes the connection and never answers", async () => {
    vi.useFakeTimers();
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (_url: string, init: RequestInit) =>
          new Promise<Response>((_resolve, reject) => {
            init.signal?.addEventListener("abort", () => reject(init.signal!.reason));
          }),
      ),
    );
    let res: Response | undefined;
    void proxyToBackend(new Request("http://shop.example/download/abc"), "http://backend").then((r) => (res = r));

    await vi.advanceTimersByTimeAsync(PROXY_HEADER_DEADLINE_MS - 1);
    expect(res).toBeUndefined();
    await vi.advanceTimersByTimeAsync(1);
    expect(res?.status).toBe(504);
  });

  it("still answers 502 for a backend that could not be reached", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => Promise.reject(new TypeError("fetch failed"))));
    const res = await proxyToBackend(new Request("http://shop.example/download/abc"), "http://backend");
    expect(res.status).toBe(502);
  });

  it("lets a download that has started stream past the limit", async () => {
    vi.useFakeTimers();
    let aborted = false;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_url: string, init: RequestInit) => {
        init.signal?.addEventListener("abort", () => (aborted = true));
        // Headers at once; the file in two parts, the second long after the header limit
        return new Response(
          new ReadableStream<Uint8Array>({
            start(controller) {
              controller.enqueue(new TextEncoder().encode("first half, "));
              setTimeout(() => {
                controller.enqueue(new TextEncoder().encode("second half"));
                controller.close();
              }, PROXY_HEADER_DEADLINE_MS * 3);
            },
          }),
          { status: 200, headers: { "content-type": "application/pdf" } },
        );
      }),
    );
    const res = await proxyToBackend(new Request("http://shop.example/download/abc"), "http://backend");
    expect(res.status).toBe(200);
    const whole = res.text();

    await vi.advanceTimersByTimeAsync(PROXY_HEADER_DEADLINE_MS * 3);

    expect(await whole).toBe("first half, second half");
    expect(aborted).toBe(false);
    expect(vi.getTimerCount()).toBe(0);
  });
});

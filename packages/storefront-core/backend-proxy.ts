import { BACKEND_INTERNAL_URL } from "./backend-url";
import { shopperHeaders } from "./shopper-headers";

// The backend's same-origin links: thumbnails, downloads, unsubscribe and signup confirmation, email pixels and clicks, and the /t beacons
export const PROXIED_PREFIXES = ["/media/t/", "/download/", "/unsubscribe/", "/subscribe/", "/e/", "/t/"] as const;

const HOP_BY_HOP = [
  "connection",
  "keep-alive",
  "proxy-connection",
  "transfer-encoding",
  "te",
  "trailer",
  "upgrade",
  "host",
  "content-length",
];

// The most a proxied request may carry. The backend takes no more than this on any of these routes, so a storefront that
// held a larger body would be the one place in front of it without a limit
export const MAX_PROXIED_BODY_BYTES = 8 << 20;

// The body, or null once it is known to be over the limit - from its declared length without reading a byte, or by reading
// it a chunk at a time and letting the rest go the moment the total passes the limit
async function bodyWithin(req: Request, limit: number): Promise<ArrayBuffer | null> {
  const declared = Number(req.headers.get("content-length"));
  if (Number.isFinite(declared) && declared > limit) return null;
  if (!req.body) return new ArrayBuffer(0);
  const reader = req.body.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    total += value.byteLength;
    if (total > limit) {
      await reader.cancel().catch(() => {});
      return null;
    }
    chunks.push(value);
  }
  const whole = new Uint8Array(total);
  let at = 0;
  for (const chunk of chunks) {
    whole.set(chunk, at);
    at += chunk.byteLength;
  }
  return whole.buffer;
}

// How long the backend may take to start answering a proxied request. It bounds the wait for the response's headers and
// nothing after them: a download that has started streams for as long as it takes
export const PROXY_HEADER_DEADLINE_MS = 30_000;

// Who the request is for is the storefront's word, read from its own cookies - never what the browser put in these
const SHOPPER = ["x-consent", "x-anon-id", "x-session-id", "x-click-ids", "x-skelet-client-ip", "x-skelet-proxy-key"];

export async function proxyToBackend(req: Request, backend: string = BACKEND_INTERNAL_URL): Promise<Response> {
  const src = new URL(req.url);
  // As parsed - /t/%2e%2e/api/admin matches the /t/ route, then resolves outside it
  if (!PROXIED_PREFIXES.some((p) => src.pathname.startsWith(p))) return new Response("Not found", { status: 404 });
  const headers = new Headers(req.headers);
  for (const h of [...HOP_BY_HOP, ...SHOPPER]) headers.delete(h);
  for (const [k, v] of Object.entries(await shopperHeaders())) headers.set(k, v);
  headers.set("accept-encoding", "identity");
  const hasBody = req.method !== "GET" && req.method !== "HEAD";
  let res: Response;
  // Aborted only while the headers are awaited: the timer is cleared the moment they arrive, and the signal then never fires
  const waiting = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    let body: ArrayBuffer | undefined;
    if (hasBody) {
      const within = await bodyWithin(req, MAX_PROXIED_BODY_BYTES);
      if (within === null) return new Response("Payload too large", { status: 413 });
      body = within;
    }
    timer = setTimeout(() => waiting.abort(), PROXY_HEADER_DEADLINE_MS);
    res = await fetch(backend.replace(/\/+$/, "") + src.pathname + src.search, {
      method: req.method,
      headers,
      body,
      redirect: "manual",
      cache: "no-store",
      signal: waiting.signal,
    });
  } catch {
    // The backend took the connection and never answered, as against one that could not be reached at all
    if (waiting.signal.aborted) return new Response("Gateway timeout", { status: 504 });
    return new Response("Bad gateway", { status: 502 });
  } finally {
    clearTimeout(timer);
  }
  const out = new Headers(res.headers);
  for (const h of HOP_BY_HOP) out.delete(h);
  if (out.has("content-encoding")) out.delete("content-encoding");
  else if (res.headers.has("content-length")) out.set("content-length", res.headers.get("content-length")!);
  return new Response(req.method === "HEAD" ? null : res.body, {
    status: res.status,
    statusText: res.statusText,
    headers: out,
  });
}

export const backendRoute = (req: Request) => proxyToBackend(req);

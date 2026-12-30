// What a plain endpoint of the backend - a beacon, the file store, a download - answers when it refuses:
// {"error":{"code","class","message","request_id"}}, the same code, class and request id a GraphQL error carries in
// its extensions. Nothing here needs a framework, so a client component can read a refused upload with it
export type HttpRefusal = { code: string; class: string; message: string; requestId?: string; field?: string };

// A fault's message is scrubbed to "internal error" on the server: there is no sentence in it to show
const FAULTS = new Set(["INTERNAL", "UNAVAILABLE"]);

const text = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);

// The error a parsed body carries, undefined when the body is not that shape - object storage's XML, a proxy's page
export function httpRefusalOf(body: unknown): HttpRefusal | undefined {
  const error = (body as { error?: unknown } | null)?.error;
  if (!error || typeof error !== "object") return undefined;
  const e = error as Record<string, unknown>;
  const code = text(e.code);
  const cls = text(e.class);
  if (!code || !cls) return undefined;
  return { code, class: cls, message: text(e.message) ?? "", requestId: text(e.request_id), field: text(e.field) };
}

// The sentence a refusal gives the shopper, undefined for a fault and for a body that is not the backend's. A backend
// from before the one body answered {"error": "the sentence"}, and that still reads
export function refusalMessage(body: unknown): string | undefined {
  const legacy = text((body as { error?: unknown } | null)?.error);
  if (legacy) return legacy;
  const refusal = httpRefusalOf(body);
  return refusal && !FAULTS.has(refusal.class) ? text(refusal.message) : undefined;
}

// The same, off a response nothing else will read - a PUT to a signed upload link the store refused. It consumes the body
export async function responseRefusalMessage(res: Response): Promise<string | undefined> {
  if (!(res.headers.get("content-type") ?? "").includes("json")) return undefined;
  return refusalMessage(await res.json().catch(() => null));
}

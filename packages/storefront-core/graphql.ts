// Server-side GraphQL client for the storefront

import { request, rethrowControlFlow } from "./request";
import type { TypedDocumentNode } from "@graphql-typed-document-node/core";
import type { DocumentNode } from "graphql";
import { print } from "graphql";

import { getAccessToken } from "./auth/session";
import { getCurrentLocale, getCurrentChannelId } from "./locale/read";
import { shopperHeaders } from "./shopper-headers";
import { isPublicOp } from "./public-ops";
import { FRONT_API_URL } from "./backend-url";
import { decodeOfferSession, OFFER_COOKIE, OFFER_HEADER } from "./cart/offer-cookie";
import { randomId } from "./random-id";
import { SLOW_WRITES } from "./slow-writes";

// The operation name drives the public-op check below, so an unnamed document is
// treated as private rather than silently sharing a cache entry
function extractOpName<TData, TVariables>(
  document: TypedDocumentNode<TData, TVariables>,
): string {
  for (const def of (document as DocumentNode).definitions ?? []) {
    if (def.kind === "OperationDefinition" && def.name?.value) return def.name.value;
  }
  return "(anonymous)";
}

// How long this server waits for the backend before it stops waiting and treats the store as out of reach. Without a
// limit a backend that accepts the connection and then says nothing holds the page, and the server's worker, for good.
// A page is waiting on a read, so it gets ten seconds - less than the backend allows itself, since a shopper is gone by
// then. A write gets longer than the backend allows itself, so that the backend is the one to give up: its answer - a
// refusal, or TIMEOUT - is what the shopper should be told, and this limit is only for a backend that never answers
export const READ_DEADLINE_MS = 10_000;
export const WRITE_DEADLINE_MS = 30_000;
// The checkout's writes, which the backend gives 60 seconds (slow-writes.ts)
export const SLOW_WRITE_DEADLINE_MS = 65_000;

// What kind of operation a document is, and how long it is waited for unless the caller says otherwise. An aliased
// field is still the field. A document that is not a mutation is a read
function operationOf<TData, TVariables>(document: TypedDocumentNode<TData, TVariables>): { write: boolean; deadlineMs: number } {
  for (const def of (document as DocumentNode).definitions ?? []) {
    if (def.kind !== "OperationDefinition" || def.operation !== "mutation") continue;
    const slow = def.selectionSet.selections.some((sel) => sel.kind === "Field" && SLOW_WRITES.has(sel.name.value));
    return { write: true, deadlineMs: slow ? SLOW_WRITE_DEADLINE_MS : WRITE_DEADLINE_MS };
  }
  return { write: false, deadlineMs: READ_DEADLINE_MS };
}

export type GraphQLError = {
  message: string;
  path?: (string | number)[];
  extensions?: Record<string, unknown>;
};

export class GraphQLRequestError extends Error {
  // The id the backend logged this request under - what a shopper is given to quote, and the key to its log lines
  readonly requestId: string | undefined;
  // What Next hands error.tsx in place of a server error's message. It hashes one for an error that has none and
  // keeps one that is already there, so naming the request id here is what puts the reference on the error page
  readonly digest: string | undefined;

  constructor(
    message: string,
    readonly errors: GraphQLError[],
    requestId?: string,
  ) {
    super(message);
    this.name = "GraphQLRequestError";
    this.requestId = requestId;
    this.digest = requestId;
  }
}

// What a shopper is allowed to see when the backend itself is the problem - the status,
// the internal host and the op name are operator detail and stay in the server log
const BACKEND_ERROR_MESSAGE =
  "We couldn't reach the store just now. Please try again in a moment.";

export class BackendUnavailableError extends Error {
  // The id this call was sent with, or the one the backend answered with - undefined for a cached read that never
  // reached it, which is sent without one
  readonly requestId: string | undefined;
  // See GraphQLRequestError.digest
  readonly digest: string | undefined;

  constructor(
    readonly detail: string,
    requestId?: string,
  ) {
    super(BACKEND_ERROR_MESSAGE);
    this.name = "BackendUnavailableError";
    this.requestId = requestId;
    this.digest = requestId;
  }
}

// The backend's error presenter stamps extensions.class (UNAUTHENTICATED / NOT_FOUND / VALIDATION / INTERNAL ...) on
// every front error - the only reliable way to tell "sign in again" from "the backend fell over"
export function errorClass(err: unknown): string | null {
  if (!(err instanceof GraphQLRequestError)) return null;
  for (const e of err.errors) {
    const cls = e.extensions?.class;
    if (typeof cls === "string") return cls;
  }
  return null;
}

export function isAuthError(err: unknown): boolean {
  const cls = errorClass(err);
  return cls === "UNAUTHENTICATED" || cls === "FORBIDDEN";
}

// True when the store is the problem rather than the request - transport, a non-200, or
// a resolver reporting UNAVAILABLE. Callers use it to tell "no such thing" (404) from
// "try again later" (error boundary)
// Not INTERNAL: the front presenter scrubs those, and today's backend reports plain
// "order not found" that way, so treating INTERNAL as an outage would 500 on a typo
export function isBackendFailure(err: unknown): boolean {
  if (err instanceof BackendUnavailableError) return true;
  return errorClass(err) === "UNAVAILABLE";
}

// A failed call to the backend is logged once, where it is made, with the operation, the code, the class and the
// request id. This is for whoever catches it afterwards: it logs what did not come from the backend - a bug in the
// action, a cookie that would not parse - and leaves the backend's refusals and outages to the line they already have
export function logUnlessBackend(context: string, err: unknown): void {
  if (err instanceof GraphQLRequestError || err instanceof BackendUnavailableError) return;
  console.error(`${context}:`, err);
}

// For pages that render a load failure inline - the operator gets the error in the server log, the shopper gets a
// sentence that names no host, status or query
export function loadErrorMessage(
  context: string,
  err: unknown,
  fallback: string,
): string {
  logUnlessBackend(context, err);
  return fallback;
}

const FAULT_CLASSES = new Set(["INTERNAL", "UNAVAILABLE"]);

// Whether a class says the shop is at fault and not the shopper. An answer with no class at all is not one of the
// backend's refusals - a proxy's, an older backend's - and nothing in it was written for a shopper to read
export function isFaultClass(cls: string | null | undefined): boolean {
  return !cls || FAULT_CLASSES.has(cls);
}

const extension = (errors: GraphQLError[], key: string): string | undefined => {
  for (const e of errors) {
    const v = e.extensions?.[key];
    if (typeof v === "string" && v !== "") return v;
  }
  return undefined;
};

// The one line a failed call leaves here. A refusal is a warning - a coupon that has run out is the shop working -
// and a fault or a backend that could not be reached is an error, as the backend's own log has it
function logFailedCall(level: "warn" | "error", op: string, what: string, f: { code?: string; class?: string; requestId?: string }) {
  console[level](`backend call ${op} ${what} code=${f.code ?? "-"} class=${f.class ?? "-"} request_id=${f.requestId ?? "-"}`);
}

export type GqlResult<T> = {
  data: T;
};

export type FetchOptions = {
  public?: boolean;
  extraHeaders?: Record<string, string>;
  // Overrides the cookie-derived `Locale` header for this request
  locale?: string;
  cache?: "force-cache";
  tags?: string[];
  revalidate?: number;
  // Channel + locale (and anything else) folded into the cache key
  cacheKeyExtra?: string[];
  surface?: string;
  // Cancels the backend call with the caller's request, so a turn nobody waits for stops costing anything
  signal?: AbortSignal;
  // How long to wait for the backend, in place of the limit the operation would get (READ_DEADLINE_MS and its
  // neighbours). For a call that is known to take longer, or one a page cannot afford to wait that long for
  timeoutMs?: number;
};

// `cached` is a read whose answer the framework keeps and hands to other shoppers. It carries nothing of the one who
// happened to ask: Next hashes every request header into its data-cache key, so one shopper's address, browser or
// visitor id on the request gave each of them an entry of their own - no shared hits, and a cache that grows with
// traffic. The backend sees this server as the caller for those reads, as it already does on statically rendered routes
export async function backendHeaders(options: { shared?: boolean; locale?: string; cached?: boolean } = {}): Promise<Record<string, string>> {
  const [locale, channelId] = await Promise.all([getCurrentLocale(), getCurrentChannelId()]);
  const accessToken = options.shared ? null : await getAccessToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    Locale: options.locale ?? locale,
  };
  // A request no channel claims still names one, so the backend answers "no store" rather than for its default channel
  headers["X-Channel-Id"] = channelId || "unresolved";
  if (accessToken) {
    headers.Authorization = `Bearer ${accessToken}`;
  }
  if (!options.cached) Object.assign(headers, await shopperHeaders());
  // An offer cart answers to its link, not its id - the link's token goes with every private call
  if (!options.shared) {
    try {
      const offerToken = decodeOfferSession((await request().cookies()).get(OFFER_COOKIE)?.value)?.token;
      if (offerToken) headers[OFFER_HEADER] = offerToken;
    } catch (err) {
      rethrowControlFlow(err);
      // not in a request scope - nothing to forward
    }
  }
  return headers;
}

// The `variables` argument is required when the document declares any - the generated TypedDocumentNode<TData,
// TVariables> binds both sides so passing the wrong shape (or omitting required vars) fails tsc
export async function gqlFetch<TData, TVariables>(
  document: TypedDocumentNode<TData, TVariables>,
  ...args: TVariables extends Record<string, never>
    ? [variables?: TVariables, options?: FetchOptions]
    : [variables: TVariables, options?: FetchOptions]
): Promise<GqlResult<TData>> {
  const variables = args[0];
  const options = (args[1] as FetchOptions | undefined) ?? {};
  const opName = extractOpName(document); // resolved first so a public op never touches the auth cookie - reading one forces the route dynamic
  // Default: never cache (every request hits the backend fresh)
  const hint = options.cache === "force-cache" ? { tags: options.tags, revalidate: options.revalidate } : undefined;
  const headers = await backendHeaders({
    shared: options.public === true || isPublicOp(opName),
    locale: options.locale,
    cached: hint !== undefined,
  });
  if (options.surface) headers["X-Skelet-Cache-Surface"] = options.surface;
  // Each call names itself, and the backend logs and answers under that name - so a line here and a line there are
  // found by the same id. Not on a read the framework caches: every header is part of its cache key, and an id of its
  // own would give each call an entry nobody else ever hits. The backend names those itself, and says how in its answer
  const sentId = hint === undefined ? randomId() : undefined;
  if (sentId) headers["X-Request-Id"] = sentId;
  if (options.extraHeaders) {
    for (const [k, v] of Object.entries(options.extraHeaders)) {
      if (v) headers[k] = v;
    }
  }

  // The deadline covers the whole call, the body included: a backend that sends its headers and then stalls is no more
  // use to the page than one that sends nothing. A timer of this call's own, cleared when the call ends, so a finished
  // call leaves nothing behind it
  const { deadlineMs: defaultMs } = operationOf(document);
  const deadlineMs = options.timeoutMs ?? defaultMs;
  const deadline = new AbortController();
  const timer = setTimeout(() => deadline.abort(new DOMException(`no answer in ${deadlineMs} ms`, "TimeoutError")), deadlineMs);
  const signal = options.signal ? AbortSignal.any([options.signal, deadline.signal]) : deadline.signal;
  // The caller leaving is the caller's to handle, as it always was. Running out of time is the store being out of reach
  const gaveUp = () => {
    logFailedCall("error", opName, `gave up after ${deadlineMs} ms waiting for ${FRONT_API_URL}`, { requestId: sentId });
    return new BackendUnavailableError(`GraphQL deadline of ${deadlineMs} ms passed calling ${FRONT_API_URL} (${opName || "op"})`, sentId);
  };

  try {
    return await call();
  } finally {
    clearTimeout(timer);
  }

  async function call(): Promise<GqlResult<TData>> {
    let res: Response;
    try {
      res = await request().fetch(
        FRONT_API_URL,
        {
          method: "POST",
          headers,
          signal,
          body: JSON.stringify({
            query: print(document as DocumentNode),
            variables,
            // The backend's response cache allowlists by operationName, so without it no storefront read was ever cached there
            ...(opName !== "(anonymous)" ? { operationName: opName } : {}),
            ...(options.cacheKeyExtra ? { __cacheKey: options.cacheKeyExtra } : {}),
          }),
        },
        hint,
      );
    } catch (err) {
      rethrowControlFlow(err);
      if (options.signal?.aborted) throw err;
      if (deadline.signal.aborted) throw gaveUp();
      const detail = `GraphQL transport failure calling ${FRONT_API_URL} (${opName || "op"}): ${err instanceof Error ? err.message : String(err)}`;
      logFailedCall("error", opName, `could not reach ${FRONT_API_URL}: ${err instanceof Error ? err.message : String(err)}`, { requestId: sentId });
      throw new BackendUnavailableError(detail, sentId);
    }

    // The backend echoes the id it was sent and makes one up when it was sent none; a proxy in front of a backend that
    // is down answers with neither, and the id this call was sent with is then all there is
    const answeredId = res.headers.get("x-request-id") || sentId;

    if (!res.ok) {
      // Body deliberately not read into the message - pages render err.message to the shopper
      const detail = `GraphQL HTTP ${res.status} ${res.statusText} from ${FRONT_API_URL} (${opName || "op"})`;
      logFailedCall("error", opName, `answered HTTP ${res.status} ${res.statusText} from ${FRONT_API_URL}`, { requestId: answeredId });
      throw new BackendUnavailableError(detail, answeredId);
    }

    let body: { data?: TData; errors?: GraphQLError[] };
    try {
      body = (await res.json()) as typeof body;
    } catch (err) {
      if (options.signal?.aborted) throw err;
      if (deadline.signal.aborted) throw gaveUp();
      throw err;
    }
    if (body.errors?.length) {
      // Auth failures (UNAUTHENTICATED) are not retried here - the adapter's proxy keeps the
      // access token fresh before render
      const requestId = extension(body.errors, "request_id") ?? answeredId;
      const cls = extension(body.errors, "class");
      const message = body.errors.map((e) => e.message).join("; ");
      logFailedCall(isFaultClass(cls) ? "error" : "warn", opName, `was answered: ${message}`, {
        code: extension(body.errors, "code"),
        class: cls,
        requestId,
      });
      throw new GraphQLRequestError(message, body.errors, requestId);
    }
    if (body.data === undefined) {
      throw new Error("GraphQL response had neither data nor errors");
    }
    return { data: body.data };
  }
}


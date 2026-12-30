// Server-side GraphQL through the storefront core's client - the channel, the locale, the shopper's address and visitor
// id and a signed-in customer's token go with every call. Never imported by browser code
import type { TypedDocumentNode } from "@graphql-typed-document-node/core";

import { backendErrorExtensions, readBackendError } from "@skelet/storefront-core/errors/read";
import { SERVER_FAULT_KEY, STORE_UNREACHABLE_KEY } from "@skelet/storefront-core/errors/reference";
import { BackendUnavailableError, gqlFetch, type FetchOptions } from "@skelet/storefront-core/graphql";

export class GqlError extends Error {
  // The id the backend logged the request under - what the shopper quotes, and what 500.astro shows
  readonly requestId: string | undefined;
  // The store's failure and not the shopper's: nothing in the message is for them to read
  readonly fault: boolean;

  constructor(
    message: string,
    // The backend's extensions.code (PRODUCT_NOT_FOUND ...), or UNAVAILABLE when the store itself failed
    readonly code: string,
    // Whatever else the backend said about it - the totals a refused placement comes to now
    readonly extensions: Record<string, unknown> = {},
    about: { requestId?: string; fault?: boolean } = {},
  ) {
    super(message);
    this.requestId = about.requestId;
    this.fault = about.fault ?? (code === "UNAVAILABLE" || code === "INTERNAL");
  }
}

const COPY: Record<string, string> = {
  addFailed: "We couldn't add that to your cart - please try again.",
  missingProduct: "That product isn't available.",
  invalidBundle: "That bundle isn't available as chosen.",
  invalidOption: "Pick the options this product needs.",
  invalidSelection: "Pick what you'd like to add.",
  chooseAtLeastOne: "Choose at least one item.",
  uploadFailed: "That file didn't upload - please try again.",
};

// What a core action answered, as the error a page here throws. The action names a message key, which a template
// with message files translates. This one keeps none: it has words for the few keys its own forms cause, and for the
// rest it shows the backend's own sentence - which the action hands over beside the key
export function actionError(failed: { error?: string; backendText?: string; ref?: string; code?: string }, fallbackKey = "addFailed"): GqlError {
  const key = failed.error ?? fallbackKey;
  if (key === SERVER_FAULT_KEY || key === STORE_UNREACHABLE_KEY) {
    return new GqlError(key, failed.code ?? "UNAVAILABLE", {}, { requestId: failed.ref, fault: true });
  }
  return new GqlError(COPY[key] ?? failed.backendText ?? COPY[fallbackKey] ?? key, failed.code ?? "VALIDATION", {}, { fault: false });
}

// The id to quote for whatever was thrown: this page's own error, or the core client's, both of which carry the id
// the backend logged the request under. undefined for anything else - a bug here has no request to name
export function referenceOf(err: unknown): string | undefined {
  const id = (err as { requestId?: unknown } | null)?.requestId;
  return typeof id === "string" && /^[A-Za-z0-9._-]{4,64}$/.test(id) ? id : undefined;
}

// What a shopper may read - a refusal's own sentence, never transport or internal detail. A failure that was the
// store's reads as the fallback, with the id to quote when there is one
export function shopperMessage(err: unknown, fallback: string): string {
  if (err instanceof GqlError && !err.fault) return err.message;
  // A call that failed at the backend was logged where it was made, with its request id
  if (!(err instanceof GqlError)) console.error(err);
  const ref = referenceOf(err);
  return ref ? `${fallback} (ref: ${ref})` : fallback;
}

type Args<TVars> = TVars extends Record<string, never> ? [variables?: TVars, options?: FetchOptions] : [variables: TVars, options?: FetchOptions];

// The same rule as gqlFetch's own tuple - TypeScript can't relate the two inside a generic
const typedFetch = gqlFetch as <D, V>(doc: TypedDocumentNode<D, V>, ...args: Args<V>) => Promise<{ data: D }>;

export const PUBLIC: FetchOptions = { public: true };

export async function gql<TData, TVars>(doc: TypedDocumentNode<TData, TVars>, ...args: Args<TVars>): Promise<TData> {
  try {
    return (await typedFetch(doc, ...args)).data;
  } catch (err) {
    if (err instanceof BackendUnavailableError) throw new GqlError(err.detail, "UNAVAILABLE", {}, { requestId: err.requestId, fault: true });
    const failure = readBackendError(err);
    if (!failure) throw err;
    // The class says whose failure it is: a fault can carry a code of its own (SEARCH_UNAVAILABLE), and its message
    // is "internal error"
    throw new GqlError(failure.message, failure.code ?? failure.class ?? "INTERNAL", backendErrorExtensions(err), {
      requestId: failure.requestId,
      fault: failure.fault,
    });
  }
}

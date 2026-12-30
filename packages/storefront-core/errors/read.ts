import { BackendUnavailableError, GraphQLRequestError, isFaultClass } from "../graphql";

// What the backend said when a call to it failed, read once here: the actions word it, branch on it and log it from
// this, and nothing else reaches into an error's extensions
export type BackendError = {
  // The code the refusal was given - undefined when nothing answered, or what answered named none
  code: string | undefined;
  class: string | undefined;
  // The backend's own sentence. For a fault it is the scrubbed "internal error": never one to show a shopper
  message: string;
  // What the backend logged the request under, and what a shopper quotes
  requestId: string | undefined;
  // The shop's problem and not the shopper's: the class is INTERNAL or UNAVAILABLE, or the store was not reached
  fault: boolean;
  // Nothing answered, or what answered was not the backend's GraphQL
  unreachable: boolean;
};

// One mutation is one error. Where several fields failed, the first with a code is the one the page acts on
const acted = (err: GraphQLRequestError) => err.errors.find((e) => typeof e.extensions?.code === "string") ?? err.errors[0];

// undefined for an error that did not come from the backend - a bug in the action, a cookie that would not parse
export function readBackendError(err: unknown): BackendError | undefined {
  if (err instanceof BackendUnavailableError) {
    return { code: undefined, class: undefined, message: "", requestId: err.requestId, fault: true, unreachable: true };
  }
  if (!(err instanceof GraphQLRequestError)) return undefined;
  const first = acted(err);
  const code = first?.extensions?.code;
  const cls = first?.extensions?.class;
  const id = first?.extensions?.request_id;
  const errorClass = typeof cls === "string" && cls !== "" ? cls : undefined;
  return {
    code: typeof code === "string" && code !== "" ? code : undefined,
    class: errorClass,
    message: first?.message ?? "",
    requestId: typeof id === "string" && id !== "" ? id : err.requestId,
    fault: isFaultClass(errorClass),
    unreachable: false,
  };
}

// The code alone, for an action that does something else on one refusal - sends the shopper to verify their email,
// drops a cart that is gone
export function backendErrorCode(err: unknown): string | undefined {
  return readBackendError(err)?.code;
}

// One more field a refusal carries beside its code - the new total on CHECKOUT_TOTAL_CHANGED, say
export function backendErrorExtension(err: unknown, key: string): unknown {
  return backendErrorExtensions(err)[key];
}

// Everything the refusal carries, for a caller that hands it on whole
export function backendErrorExtensions(err: unknown): Record<string, unknown> {
  return (err instanceof GraphQLRequestError ? acted(err)?.extensions : undefined) ?? {};
}

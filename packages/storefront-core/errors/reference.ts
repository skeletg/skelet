// How a failure's reference - the request id the backend logged it under - rides in a list of form or field errors:
// a second entry, "ref:<id>", beside the sentence it belongs to. Nothing here needs the server, so the component that
// shows the errors reads it with the same code that wrote it

export const REFERENCE_PREFIX = "ref:";

// The two sentences for a failure that is the shop's and not the shopper's, as the keys an action answers with. The
// backend's own text for these is "internal error", or nothing at all
export const SERVER_FAULT_KEY = "serverFault";
export const STORE_UNREACHABLE_KEY = "storeUnreachable";

// The sentence, then its reference when it has one
export function withReference(text: string, ref: string | undefined): string[] {
  return ref ? [text, `${REFERENCE_PREFIX}${ref}`] : [text];
}

// A list of errors as the messages to show and the reference to quote
export function splitReference(errors: readonly string[] | null | undefined): { messages: string[]; ref: string | undefined } {
  const messages: string[] = [];
  let ref: string | undefined;
  for (const e of errors ?? []) {
    if (e.startsWith(REFERENCE_PREFIX)) ref ??= e.slice(REFERENCE_PREFIX.length) || undefined;
    else messages.push(e);
  }
  return { messages, ref };
}

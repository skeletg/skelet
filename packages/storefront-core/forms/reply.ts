import type { Submission } from "@conform-to/zod/v4";

import { codeKey, type CodeKeys } from "../errors/codes";
import { readBackendError } from "../errors/read";
import { logUnlessBackend } from "../graphql";
import type { FormResult } from "./schema";

// The two sentences for a failure that is the shop's and not the shopper's. The backend's own text for these is
// "internal error", or nothing at all
export const SERVER_FAULT_KEY = "serverFault";
export const STORE_UNREACHABLE_KEY = "storeUnreachable";

// How the reference rides in a list of errors, beside the sentence it belongs to: a second entry, "ref:<request id>",
// which a template shows as the reference to quote and never as a message of its own
export const REFERENCE_PREFIX = "ref:";

// What a failed action tells the shopper: a message key the template translates, or the backend's own sentence when
// the storefront has no words for the code. ref is the request id, there when the failure was the shop's
export type ErrorWords = { text: string; ref?: string };

// In order: the key the code is said by, in the page's own table (own) or the storefront's; for a fault, or a store
// that could not be reached, the general sentence with the reference; else the backend's sentence, which a refusal
// writes for whoever caused it. fallbackKey is for what is none of these - a refusal that says nothing, a bug here
export function errorWords(err: unknown, fallbackKey: string, own?: CodeKeys): ErrorWords {
  const failure = readBackendError(err);
  if (!failure) {
    // Nothing else logs this one: the backend never saw it
    logUnlessBackend(`${fallbackKey}: failed outside the backend`, err);
    return { text: fallbackKey };
  }
  const key = codeKey(failure.code, own);
  if (key) return { text: key };
  if (failure.unreachable) return { text: STORE_UNREACHABLE_KEY, ref: failure.requestId };
  if (failure.fault) return { text: SERVER_FAULT_KEY, ref: failure.requestId };
  if (!failure.message) return { text: fallbackKey };
  // The shopper reads the backend's language here whatever the page's is - worth knowing which code it was
  console.warn(
    `no message key for code ${failure.code ?? "-"}: the shopper was shown the backend's own sentence request_id=${failure.requestId ?? "-"}`,
  );
  return { text: failure.message };
}

// The same as one string, for a caller with nowhere to put a reference
export function errorMessage(err: unknown, fallbackKey: string, own?: CodeKeys): string {
  return errorWords(err, fallbackKey, own).text;
}

// The same as a list of errors for a form or one of its fields: the sentence, then its reference when it has one
export function errorList(err: unknown, fallbackKey: string, own?: CodeKeys): string[] {
  const { text, ref } = errorWords(err, fallbackKey, own);
  return ref ? [text, `${REFERENCE_PREFIX}${ref}`] : [text];
}

// A backend failure as a form-level error. The backend's errors name no input field, so there is nothing to attach
// to a field - hideFields keeps secrets (passwords) from being echoed back into the re-rendered form
export function replyError(
  submission: Submission<unknown, string[], unknown>,
  err: unknown,
  fallbackKey: string,
  hideFields?: string[],
  own?: CodeKeys,
): FormResult {
  return submission.reply({
    formErrors: errorList(err, fallbackKey, own),
    hideFields,
  });
}

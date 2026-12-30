// Backend codes for a file a shopper uploads - a photo on a review, artwork for a product option - whose message the
// storefront says itself, in the shopper's language. Each names the key a template keeps its wording under
// (forms.errors in the bundled one). The backend's own text for these names content types and stores, which a shopper
// can do nothing with

// A file the server would not take, or could not use once it had read it
export const FILE_CODE_KEYS: Readonly<Record<string, string>> = {
  // Its bytes are not the type it was uploaded as - a picture saved under the wrong extension, most often
  MEDIA_TYPE_MISMATCH: "fileTypeMismatch",
  // Not an upload made for this review or this option, or one already used
  MEDIA_UPLOAD_INVALID: "fileInvalid",
  // An upload was asked for and the file never arrived
  MEDIA_UPLOAD_NOT_RECEIVED: "uploadNotReceived",
  MEDIA_INVALID_MIME_TYPE: "fileTypeNotAllowed",
  FILE_TYPE_NOT_ALLOWED: "fileTypeNotAllowed",
};

// Asking for an upload has a budget of its own per visitor. Only there: the same code from any other request is not
// about uploads
export const UPLOAD_REQUEST_CODE_KEYS: Readonly<Record<string, string>> = {
  ...FILE_CODE_KEYS,
  RATE_LIMITED: "tooManyUploads",
};

// Every key a template needs wording for, each once
export const UPLOAD_CODE_MESSAGE_KEYS: readonly string[] = [...new Set(Object.values(UPLOAD_REQUEST_CODE_KEYS))];

// The message key for a refusal of a request to upload, undefined for a code the storefront leaves to the backend's text
export function uploadRequestCodeKey(code: unknown): string | undefined {
  return typeof code === "string" ? UPLOAD_REQUEST_CODE_KEYS[code] : undefined;
}

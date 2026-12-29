import { describe, expect, it } from "vitest";

import { FILE_CODE_KEYS, UPLOAD_CODE_MESSAGE_KEYS, uploadRequestCodeKey } from "./codes";

describe("uploadRequestCodeKey", () => {
  // What the backend refuses an upload request with (graph/front's presign mutations and the media library's
  // register.go). Its own text names content types and extensions in English on every locale
  it.each([
    ["MEDIA_INVALID_MIME_TYPE", "fileTypeNotAllowed"],
    ["FILE_TYPE_NOT_ALLOWED", "fileTypeNotAllowed"],
    ["MEDIA_TYPE_MISMATCH", "fileTypeMismatch"],
    ["MEDIA_UPLOAD_INVALID", "fileInvalid"],
    ["MEDIA_UPLOAD_NOT_RECEIVED", "uploadNotReceived"],
    ["RATE_LIMITED", "tooManyUploads"],
  ])("says %s as %s", (code, key) => {
    expect(uploadRequestCodeKey(code)).toBe(key);
  });

  it("leaves a code it doesn't know, and no code at all, to the backend's own text", () => {
    expect(uploadRequestCodeKey("ACME_UPLOAD_BLOCKED")).toBeUndefined();
    expect(uploadRequestCodeKey(undefined)).toBeUndefined();
    expect(uploadRequestCodeKey(42)).toBeUndefined();
  });

  // The file codes are shared with the submission and the add to cart, where a rate limit is not about uploads
  it("keeps the upload budget's code out of the codes a file is refused with", () => {
    expect(FILE_CODE_KEYS.RATE_LIMITED).toBeUndefined();
    expect(UPLOAD_CODE_MESSAGE_KEYS).toContain("tooManyUploads");
    expect(new Set(UPLOAD_CODE_MESSAGE_KEYS).size).toBe(UPLOAD_CODE_MESSAGE_KEYS.length);
  });
});

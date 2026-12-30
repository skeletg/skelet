import { parseWithZod } from "@conform-to/zod/v4";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { z } from "zod";

import { CHECKOUT_CODE_KEYS } from "../checkout/codes";
import { BackendUnavailableError, GraphQLRequestError } from "../graphql";
import { errorList, errorMessage, errorWords, replyError } from "./reply";

const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
const error = vi.spyOn(console, "error").mockImplementation(() => {});
beforeEach(() => {
  warn.mockClear();
  error.mockClear();
});

const answered = (code: string, cls: string, message: string, requestId?: string) =>
  new GraphQLRequestError(message, [{ message, extensions: { code, class: cls, ...(requestId ? { request_id: requestId } : {}) } }]);

describe("errorWords", () => {
  // Requirement 9.1: a code the storefront has words for is said by its key, in the page's language
  it("says a refusal by the key its code maps to", () => {
    expect(errorWords(answered("PROMOTION_CODE_EXPIRED", "VALIDATION", "promotion: code has expired", "req-1"), "couponFailed")).toEqual({
      text: "couponExpired",
      // For a template with no message file, which shows the backend's sentence as it is
      backendText: "promotion: code has expired",
    });
    expect(warn).not.toHaveBeenCalled();
  });

  it("looks in the page's own table first", () => {
    const err = answered("PRODUCT_NOT_PUBLISHED", "CONFLICT", "product is not published");
    expect(errorWords(err, "placeOrderFailed", CHECKOUT_CODE_KEYS).text).toBe("productUnavailable");
    expect(errorWords(err, "addFailed").text).toBe("productNotSold");
  });

  // The front API scrubs an unavailable-class message, so the code is all that says what happened
  it("says a fault by its key too, when its code has one", () => {
    expect(errorWords(answered("ADDRESS_VALIDATION_UNAVAILABLE", "UNAVAILABLE", "internal error", "req-2"), "checkoutSaveFailed")).toEqual({
      text: "addressValidationUnavailable",
    });
  });

  // Requirement 9.3: never the text "internal error"
  it("says a fault as the shop's, with the request id as the reference", () => {
    expect(errorWords(answered("INTERNAL", "INTERNAL", "internal error", "req-3"), "profileSaveFailed")).toEqual({ text: "serverFault", ref: "req-3" });
    expect(errorWords(answered("SEARCH_UNAVAILABLE", "UNAVAILABLE", "internal error", "req-4"), "profileSaveFailed")).toEqual({ text: "serverFault", ref: "req-4" });
    expect(warn).not.toHaveBeenCalled();
  });

  it("says a store that could not be reached, with the id the call was sent with", () => {
    expect(errorWords(new BackendUnavailableError("fetch failed", "req-5"), "profileSaveFailed")).toEqual({ text: "storeUnreachable", ref: "req-5" });
    expect(errorWords(new BackendUnavailableError("fetch failed"), "profileSaveFailed")).toEqual({ text: "storeUnreachable", ref: undefined });
  });

  // Requirements 9.2 and 9.8: a plugin's refusal, say - its sentence is all there is, and the log says which code
  it("shows the backend's own sentence for a code with no key, and warns naming the code", () => {
    expect(errorWords(answered("ACME_AGE_CHECK_REQUIRED", "VALIDATION", "you must be 18 to order this", "req-6"), "placeOrderFailed")).toEqual({
      text: "you must be 18 to order this",
      backendText: "you must be 18 to order this",
    });
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0][0]).toContain("ACME_AGE_CHECK_REQUIRED");
    expect(warn.mock.calls[0][0]).toContain("request_id=req-6");
  });

  it("falls back to the caller's key for a refusal that says nothing", () => {
    expect(errorWords(answered("ACME_SILENT", "VALIDATION", ""), "returnFailed")).toEqual({ text: "returnFailed" });
  });

  // A TypeError's message used to reach the shopper
  it("says the caller's key for an error that is not the backend's, and logs it", () => {
    const bug = new TypeError("Cannot read properties of undefined (reading 'id')");
    expect(errorWords(bug, "addressSaveFailed")).toEqual({ text: "addressSaveFailed" });
    expect(error).toHaveBeenCalledTimes(1);
    expect(error.mock.calls[0][1]).toBe(bug);
  });

  // "internal error" is nobody's to read, with or without a message file
  it("never hands on a fault's sentence", () => {
    expect(errorWords(answered("INTERNAL", "INTERNAL", "internal error", "req-3"), "profileSaveFailed").backendText).toBeUndefined();
    expect(errorWords(answered("ADDRESS_VALIDATION_UNAVAILABLE", "UNAVAILABLE", "internal error"), "checkoutSaveFailed").backendText).toBeUndefined();
    expect(errorWords(new BackendUnavailableError("fetch failed"), "profileSaveFailed").backendText).toBeUndefined();
  });

  it("does not log a backend failure again", () => {
    errorWords(answered("INTERNAL", "INTERNAL", "internal error", "req-7"), "profileSaveFailed");
    errorWords(new BackendUnavailableError("down"), "profileSaveFailed");
    expect(error).not.toHaveBeenCalled();
  });
});

describe("errorMessage and errorList", () => {
  it("give the sentence alone, and the sentence with its reference", () => {
    const fault = answered("INTERNAL", "INTERNAL", "internal error", "req-8");
    expect(errorMessage(fault, "profileSaveFailed")).toBe("serverFault");
    expect(errorList(fault, "profileSaveFailed")).toEqual(["serverFault", "ref:req-8"]);
    expect(errorList(answered("PROMOTION_CODE_EXPIRED", "VALIDATION", "x"), "couponFailed")).toEqual(["couponExpired"]);
    expect(errorList(new BackendUnavailableError("down"), "couponFailed")).toEqual(["storeUnreachable"]);
  });
});

describe("replyError", () => {
  const submit = (fields: Record<string, string>) => {
    const data = new FormData();
    for (const [k, v] of Object.entries(fields)) data.set(k, v);
    return parseWithZod(data, { schema: z.object({ email: z.string(), password: z.string() }) });
  };

  it("puts the sentence and its reference on the form, and keeps the password out of the reply", () => {
    const reply = replyError(submit({ email: "a@example.com", password: "hunter2" }), answered("INTERNAL", "INTERNAL", "internal error", "req-9"), "signInFailed", [
      "password",
    ]);
    expect(reply.error?.[""]).toEqual(["serverFault", "ref:req-9"]);
    expect(JSON.stringify(reply)).not.toContain("hunter2");
    expect(JSON.stringify(reply)).not.toContain("internal error");
  });

  it("says a refusal by its key, from the page's table when it is given one", () => {
    const refused = answered("PRODUCT_NOT_PUBLISHED", "CONFLICT", "product is not published");
    expect(replyError(submit({ email: "a@example.com", password: "x" }), refused, "placeOrderFailed", undefined, CHECKOUT_CODE_KEYS).error?.[""]).toEqual([
      "productUnavailable",
    ]);
  });
});

import { describe, expect, it } from "vitest";

import { BackendUnavailableError, GraphQLRequestError } from "../graphql";
import { backendErrorCode, backendErrorExtension, readBackendError } from "./read";

const answered = (extensions: Record<string, unknown> | undefined, message = "promotion: code has expired", requestId?: string) =>
  new GraphQLRequestError(message, [{ message, extensions }], requestId);

describe("readBackendError", () => {
  it("reads a refusal's code, class, sentence and request id", () => {
    expect(readBackendError(answered({ code: "PROMOTION_CODE_EXPIRED", class: "VALIDATION", request_id: "req-1" }))).toEqual({
      code: "PROMOTION_CODE_EXPIRED",
      class: "VALIDATION",
      message: "promotion: code has expired",
      requestId: "req-1",
      fault: false,
      unreachable: false,
    });
  });

  it.each(["INTERNAL", "UNAVAILABLE"])("calls class %s the shop's fault", (cls) => {
    expect(readBackendError(answered({ code: cls, class: cls }, "internal error"))).toMatchObject({ fault: true, unreachable: false, message: "internal error" });
  });

  it.each(["VALIDATION", "NOT_FOUND", "CONFLICT", "FORBIDDEN", "UNAUTHENTICATED", "TOO_MANY_REQUESTS"])("calls class %s a refusal", (cls) => {
    expect(readBackendError(answered({ code: "ANY", class: cls }))?.fault).toBe(false);
  });

  // Every error the backend presents carries a class. One without is a proxy's or an older backend's, and nothing in
  // it was written for a shopper
  it("calls an answer with no class a fault", () => {
    expect(readBackendError(answered({ code: "SOMETHING" }))).toMatchObject({ code: "SOMETHING", class: undefined, fault: true });
    expect(readBackendError(answered(undefined))).toMatchObject({ code: undefined, class: undefined, fault: true });
  });

  it("takes the request id the error was thrown with when the answer names none", () => {
    expect(readBackendError(answered({ code: "CART_EMPTY", class: "VALIDATION" }, "cart is empty", "req-from-header"))?.requestId).toBe("req-from-header");
  });

  it("reads the first error that carries a code", () => {
    const err = new GraphQLRequestError("a; b", [
      { message: "a" },
      { message: "b", extensions: { code: "CART_EMPTY", class: "VALIDATION" } },
    ]);
    expect(readBackendError(err)).toMatchObject({ code: "CART_EMPTY", message: "b", fault: false });
  });

  it("reads a store that could not be reached as a fault with no code", () => {
    expect(readBackendError(new BackendUnavailableError("HTTP 503 from http://app:8080", "req-9"))).toEqual({
      code: undefined,
      class: undefined,
      message: "",
      requestId: "req-9",
      fault: true,
      unreachable: true,
    });
  });

  it("has nothing to say of an error that is not the backend's", () => {
    expect(readBackendError(new TypeError("x is undefined"))).toBeUndefined();
    expect(readBackendError("nope")).toBeUndefined();
    expect(readBackendError(undefined)).toBeUndefined();
  });
});

describe("backendErrorCode and backendErrorExtension", () => {
  it("give the code, and a field beside it", () => {
    const err = answered({ code: "CHECKOUT_TOTAL_CHANGED", class: "CONFLICT", totalCents: 4600 });
    expect(backendErrorCode(err)).toBe("CHECKOUT_TOTAL_CHANGED");
    expect(backendErrorExtension(err, "totalCents")).toBe(4600);
    expect(backendErrorExtension(err, "missing")).toBeUndefined();
  });

  it("give nothing for an error that is not a refusal", () => {
    expect(backendErrorCode(new BackendUnavailableError("down"))).toBeUndefined();
    expect(backendErrorCode(new Error("boom"))).toBeUndefined();
    expect(backendErrorExtension(new Error("boom"), "totalCents")).toBeUndefined();
  });
});

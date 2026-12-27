import { describe, expect, it } from "vitest";

import { checkoutCodeKey } from "./codes";

describe("checkoutCodeKey", () => {
  // The codes a checkout requirement carries (the backend's delivery/requirements.go) - the page says each one's message
  // in the shopper's language, so one without a key would show the backend's English on every locale
  it.each([
    "CHECKOUT_DELIVERY_UNAVAILABLE",
    "CHECKOUT_SHIPPING_METHOD_REQUIRED",
    "CHECKOUT_DELIVERY_POINT_REQUIRED",
    "CHECKOUT_SHIPPING_ADDRESS_REQUIRED",
    "CHECKOUT_BILLING_ADDRESS_REQUIRED",
    "CHECKOUT_EMAIL_REQUIRED",
    "CHECKOUT_PHONE_REQUIRED",
    "CHECKOUT_PICKUP_CONTACT_REQUIRED",
    "CHECKOUT_PAYMENT_REQUIRED",
  ])("has a message key for %s", (code) => {
    expect(checkoutCodeKey(code)).toMatch(/^[a-zA-Z]+$/);
  });

  it("leaves a code it doesn't know, and no code at all, to the backend's own text", () => {
    expect(checkoutCodeKey("ACME_AGE_CHECK_REQUIRED")).toBeUndefined();
    expect(checkoutCodeKey("")).toBeUndefined();
    expect(checkoutCodeKey(null)).toBeUndefined();
  });
});

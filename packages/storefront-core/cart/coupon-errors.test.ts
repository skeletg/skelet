import { describe, expect, it } from "vitest";

import { formatCouponError } from "./coupon-errors";
import { GraphQLRequestError } from "../graphql";

const refused = (code: string, message = "promotion: refused") =>
  new GraphQLRequestError(message, [{ message, extensions: { code } }]);

describe("formatCouponError", () => {
  // A code reserved for one recipient had no case here, so the shopper read "promotion: code_email_restricted"
  it("words a code reserved for another email", () => {
    expect(formatCouponError(refused("PROMOTION_CODE_EMAIL_RESTRICTED", "promotion: code_email_restricted"))).toBe("couponEmailRestricted");
  });

  it("keeps the keys it already had", () => {
    expect(formatCouponError(refused("PROMOTION_CODE_NOT_FOUND"))).toBe("couponNotFound");
    expect(formatCouponError(refused("PROMOTION_RULE_EXPIRED"))).toBe("couponExpired");
    expect(formatCouponError(refused("PROMOTION_PER_CUSTOMER_LIMIT_CODE"))).toBe("couponAlreadyUsed");
  });

  it("leaves an error it has no key for as its own message", () => {
    expect(formatCouponError(refused("SOMETHING_ELSE", "the cart is locked"))).toBe("the cart is locked");
    expect(formatCouponError(new Error("offline"))).toBe("offline");
    expect(formatCouponError("nope")).toBe("couponFailed");
  });
});

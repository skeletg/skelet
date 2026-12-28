import { describe, expect, it } from "vitest";

import { describeAppliedCode, giftSummary, invalidatedMessageKey } from "./applied-code";
import type { AppliedPromotionCode } from "../cart/types";

function code(over: Partial<AppliedPromotionCode> = {}): AppliedPromotionCode {
  return {
    code: "SAVE10",
    ruleName: "Save 10",
    publicLabel: "10% off",
    subtotalDiscount: 1000,
    freeShipping: false,
    invalidatedCode: "",
    invalidatedReason: "",
    requiresCode: true,
    freeGifts: [],
    ...over,
  };
}

describe("describeAppliedCode", () => {
  it("reports a plain subtotal discount", () => {
    const b = describeAppliedCode(code());
    expect(b.discountCents).toBe(1000);
    expect(b.hasVisibleBenefit).toBe(true);
    expect(b.label).toBe("SAVE10");
    expect(b.description).toBe("10% off");
  });

  // The bug: a free-shipping code has no subtotal discount, and the checkout
  // summary printed it as "-$0.00"
  it("a free-shipping code carries no money line", () => {
    const b = describeAppliedCode(
      code({ subtotalDiscount: 0, freeShipping: true }),
    );
    expect(b.discountCents).toBe(0);
    expect(b.freeShipping).toBe(true);
    expect(b.hasVisibleBenefit).toBe(true);
  });

  it("a gift-only code carries no money line but is still a benefit", () => {
    const b = describeAppliedCode(
      code({
        subtotalDiscount: 0,
        freeGifts: [
          { productId: "p1", sku: "MUG", name: "Mug", quantity: 1, inCart: true, href: "/p/mug" },
        ],
      }),
    );
    expect(b.discountCents).toBe(0);
    expect(b.giftsInCart).toHaveLength(1);
    expect(b.hasVisibleBenefit).toBe(true);
  });

  it("a gift still on offer is not yet a benefit", () => {
    const b = describeAppliedCode(
      code({
        subtotalDiscount: 0,
        freeGifts: [
          { productId: "p1", sku: "MUG", name: "Mug", quantity: 1, inCart: false, href: "/p/mug" },
        ],
      }),
    );
    expect(b.giftsInCart).toHaveLength(0);
    expect(b.hasVisibleBenefit).toBe(false);
  });

  // An invalidated code keeps none of its effects, whatever the server last computed
  it("an invalidated code zeroes every benefit", () => {
    const b = describeAppliedCode(
      code({
        invalidatedCode: "USAGE_LIMIT_REACHED",
        invalidatedReason: "usage limit reached",
        subtotalDiscount: 1000,
        freeShipping: true,
        freeGifts: [
          { productId: "p1", sku: "MUG", name: "Mug", quantity: 1, inCart: true, href: "/p/mug" },
        ],
      }),
    );
    expect(b.discountCents).toBe(0);
    expect(b.freeShipping).toBe(false);
    expect(b.giftsInCart).toHaveLength(0);
    expect(b.hasVisibleBenefit).toBe(false);
    expect(b.invalidatedKey).toBe("usageLimitReached");
  });

  // The reason was an English sentence from the backend, printed inside a translated one. It is a code now, and the
  // code - not the sentence - says whether the promotion still stands
  it("goes by the code, not the sentence that came with it", () => {
    expect(describeAppliedCode(code({ invalidatedCode: "EXPIRED" })).invalidatedKey).toBe("expired");
    const valid = describeAppliedCode(code({ invalidatedCode: "", invalidatedReason: "left over" }));
    expect(valid.invalidatedKey).toBe("");
    expect(valid.discountCents).toBe(1000);
  });

  it("an auto-apply rule labels by its public label, with no duplicate description", () => {
    const b = describeAppliedCode(code({ code: "", publicLabel: "Spring sale" }));
    expect(b.label).toBe("Spring sale");
    expect(b.description).toBe("");
  });

  it("falls back to the rule name when there is no public label", () => {
    const b = describeAppliedCode(code({ code: "", publicLabel: "" }));
    expect(b.label).toBe("Save 10");
  });
});

describe("invalidatedMessageKey", () => {
  it("names each reason the backend gives", () => {
    expect(invalidatedMessageKey("UNAVAILABLE")).toBe("unavailable");
    expect(invalidatedMessageKey("EXPIRED")).toBe("expired");
    expect(invalidatedMessageKey("USAGE_LIMIT_REACHED")).toBe("usageLimitReached");
    expect(invalidatedMessageKey("EMAIL_RESTRICTED")).toBe("emailRestricted");
    expect(invalidatedMessageKey("NOT_QUALIFYING")).toBe("notQualifying");
  });

  it("is empty while the code stands, and a general line for a reason it does not know", () => {
    expect(invalidatedMessageKey("")).toBe("");
    expect(invalidatedMessageKey("SOMETHING_NEWER")).toBe("other");
  });
});

// A gift read as its SKU - "2× TOTE-BAG-BLK-01" - where the cart line beside it carried the product's name
describe("giftSummary", () => {
  it("names each gift, with a quantity only above one", () => {
    expect(
      giftSummary([
        { productId: null, sku: "MUG", name: "Tasse", quantity: 1, inCart: true, href: "" },
        { productId: null, sku: "TOTE", name: "Tragetasche", quantity: 2, inCart: true, href: "" },
      ]),
    ).toBe("Tasse, 2× Tragetasche");
  });

  it("falls back to the SKU for a gift with no name", () => {
    expect(giftSummary([{ productId: null, sku: "MUG", name: "", quantity: 1, inCart: true, href: "" }])).toBe("MUG");
  });
});

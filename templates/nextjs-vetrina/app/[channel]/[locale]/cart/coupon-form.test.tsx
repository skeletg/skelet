import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import type { AppliedPromotionCode } from "@skelet/storefront-core/cart/types";
import { renderInGerman, renderWithIntl } from "@/app/test/render";

vi.mock("@skelet/storefront-next/cart/actions", () => ({ applyCoupon: async () => ({}), removeCouponAction: async () => null }));
vi.mock("@skelet/storefront-next/cart/store", () => ({ useCartStore: () => ({ applyServerCart: vi.fn() }) }));
vi.mock("@/app/components/LocaleLink", () => ({ Link: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }));

const { CouponForm } = await import("@/app/[channel]/[locale]/cart/coupon-form");

function applied(over: Partial<AppliedPromotionCode> = {}): AppliedPromotionCode {
  return {
    code: "SOMMER10",
    ruleName: "Summer",
    publicLabel: "Sommeraktion",
    subtotalDiscount: 1000,
    freeShipping: false,
    invalidatedCode: "",
    invalidatedReason: "",
    requiresCode: true,
    freeGifts: [],
    ...over,
  };
}

const show = (codes: AppliedPromotionCode[], german = true) =>
  (german ? renderInGerman : renderWithIntl)(<CouponForm appliedCodes={codes} totalDiscount={0} currency="EUR" />);

// What these pin: the reason a code stopped working was the backend's English sentence inside a translated one, and a
// gift read as its SKU. The reason is worded here from its code, in the page's language, and the gift is named
describe("CouponForm", () => {
  it("is in German on a German page", () => {
    show([]);
    expect(screen.getByPlaceholderText("Gutscheincode")).toBeDefined();
    expect(screen.getByRole("button", { name: "Einlösen" })).toBeDefined();
  });

  it.each([
    ["UNAVAILABLE", "Dieser Code ist nicht mehr verfügbar."],
    ["EXPIRED", "Dieser Code ist abgelaufen."],
    ["USAGE_LIMIT_REACHED", "Dieser Code hat sein Nutzungslimit erreicht."],
    ["EMAIL_RESTRICTED", "Dieser Code ist für eine andere E-Mail-Adresse reserviert."],
    ["NOT_QUALIFYING", "Ihr Warenkorb erfüllt die Bedingungen für diesen Code nicht mehr."],
    ["A_REASON_ADDED_LATER", "Dieser Code ist nicht mehr gültig."],
  ])("words %s in German, and not with the backend's sentence", (invalidatedCode, sentence) => {
    show([applied({ invalidatedCode, invalidatedReason: "usage limit reached" })]);
    expect(screen.getByText(sentence)).toBeDefined();
    expect(screen.queryByText(/usage limit reached|No longer valid/)).toBeNull();
  });

  it("says the same in English", () => {
    show([applied({ invalidatedCode: "EXPIRED" })], false);
    expect(screen.getByText("This code has expired.")).toBeDefined();
  });

  it("names a gift in the cart, and one still on offer", () => {
    show([
      applied({
        subtotalDiscount: 0,
        freeGifts: [
          { productId: "p1", sku: "TOTE-BLK-01", name: "Tragetasche", quantity: 2, inCart: true, href: "/tragetasche" },
          { productId: "p2", sku: "MUG-WHT-02", name: "Tasse", quantity: 1, inCart: false, href: "/tasse" },
        ],
      }),
    ]);
    expect(screen.getByText("Gratisgeschenk hinzugefügt: 2× Tragetasche")).toBeDefined();
    expect(screen.getByText("Tasse")).toBeDefined();
    expect(screen.getByText(/gibt es gratis dazu/)).toBeDefined();
    expect(screen.queryByText(/TOTE-BLK-01|MUG-WHT-02/)).toBeNull();
  });

  it("falls back to the SKU for a gift whose product has no name", () => {
    show([applied({ code: "", requiresCode: false, subtotalDiscount: 0, freeGifts: [{ productId: null, sku: "MUG-WHT-02", name: "", quantity: 1, inCart: false, href: null }] })]);
    expect(screen.getByText("MUG-WHT-02")).toBeDefined();
  });
});

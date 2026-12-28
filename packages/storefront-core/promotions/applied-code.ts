import type { AppliedPromotionCode, PromotionFreeGift } from "../cart/types";

// What an applied promotion actually DOES for this cart. A code's benefit isn't
// always a subtotal discount - free shipping and free gifts both leave
// subtotalDiscount at 0 - so anything rendering a money amount has to ask first.
// The checkout summary printed subtotalDiscount unconditionally and showed
// "-$0.00" for those, which reads as a broken discount.
export type AppliedCodeBenefit = {
  // Code for a typed coupon, else the rule's public label (auto-apply rules have no code)
  label: string;
  // Secondary line, empty when it would just repeat the label
  description: string;
  // Non-empty when the code was valid at apply time but isn't now: which sentence to show, as a key the
  // storefront's messages hold - "other" for a reason this version does not know
  invalidatedKey: InvalidatedKey | "";
  /** @deprecated The reason as the backend's English sentence, for a storefront forked before it was a code - use invalidatedKey */
  invalidatedReason: string;
  // 0 means "don't render a money line" - not "the discount is zero"
  discountCents: number;
  freeShipping: boolean;
  // Gifts actually in the cart, not the ones still on offer
  giftsInCart: PromotionFreeGift[];
  // False when the code currently does nothing visible - an invalidated code, or
  // one whose only offer is a gift the shopper hasn't added yet
  hasVisibleBenefit: boolean;
};

export type InvalidatedKey = "unavailable" | "expired" | "usageLimitReached" | "emailRestricted" | "notQualifying" | "other";

const INVALIDATED_KEYS: Record<string, InvalidatedKey> = {
  UNAVAILABLE: "unavailable",
  EXPIRED: "expired",
  USAGE_LIMIT_REACHED: "usageLimitReached",
  EMAIL_RESTRICTED: "emailRestricted",
  NOT_QUALIFYING: "notQualifying",
};

// Every key a storefront's messages have to hold - a test over the message files keeps a language from missing one
export const INVALIDATED_MESSAGE_KEYS: InvalidatedKey[] = [...Object.values(INVALIDATED_KEYS), "other"];

// The backend says why a code stopped working as a code, and the page says it in its own language. Empty while the
// code stands; a reason added to the backend after this was written gets the general line
export function invalidatedMessageKey(invalidatedCode: string): InvalidatedKey | "" {
  if (!invalidatedCode) return "";
  return INVALIDATED_KEYS[invalidatedCode] ?? "other";
}

export function describeAppliedCode(c: AppliedPromotionCode): AppliedCodeBenefit {
  const invalidatedKey = invalidatedMessageKey(c.invalidatedCode ?? "");
  const invalidated = invalidatedKey !== "";
  const giftsInCart = invalidated ? [] : c.freeGifts.filter((g) => g.inCart);
  const discountCents = invalidated ? 0 : c.subtotalDiscount;
  const freeShipping = !invalidated && c.freeShipping;
  const fallback = c.publicLabel || c.ruleName;
  return {
    label: c.code || fallback,
    description: c.code ? fallback : "",
    invalidatedKey,
    invalidatedReason: invalidated ? c.invalidatedReason || c.invalidatedCode : "",
    discountCents,
    freeShipping,
    giftsInCart,
    hasVisibleBenefit:
      discountCents > 0 || freeShipping || giftsInCart.length > 0,
  };
}

// "2× Tote bag, Mug" - the gifts a code actually put in the cart, by the name the cart line beside them carries
export function giftSummary(gifts: PromotionFreeGift[]): string {
  return gifts
    .map((g) => `${g.quantity > 1 ? `${g.quantity}× ` : ""}${g.name || g.sku}`)
    .join(", ");
}

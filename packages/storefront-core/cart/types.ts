// Pure cart types + value helpers

export type CartLineComponent = {
  id: string;
  optionId: string;
  selectionId: string;
  sku: string;
  name: string;
  unitPrice: number;
  quantity: number;
  sortOrder: number;
};

export type CartLineOption = {
  id: string;
  productOptionId: string;
  optionValueId?: string | null;
  inputType: string;
  optionTitle: string;
  valueLabel: string;
  textValue: string;
  priceDelta: number;
  quantity: number;
  // Public URL of an uploaded file for FILE-type options (empty otherwise); textValue
  // carries the original filename
  fileUrl: string;
};

export type CartLine = {
  id: string;
  name: string;
  sku: string;
  imageUrl?: string | null;
  unitPrice: number;
  quantity: number;
  totalPrice: number;
  availableQuantity?: number | null;
  currentUnitPrice?: number | null;
  // The store set this line's price for the shopper: the regular price it stands in for, and how many it is for
  listUnitPrice?: number | null;
  priceMaxQuantity?: number | null;
  // False when coupons and promotions don't lower this line
  promotionsApply?: boolean;
  // Set on an add-on - a protection plan, an installation - sold as its own line under the line it was picked on.
  // It comes right after that line, its quantity follows it, and it has no quantity control of its own
  parentLineId?: string | null;
  components: CartLineComponent[];
  options: CartLineOption[];
  // A charge the store added to an offer by hand - no product page, nothing to deliver
  isCustom?: boolean;
};

export type AppliedPromotionCode = {
  code: string;
  ruleName: string;
  publicLabel: string;
  subtotalDiscount: number;
  freeShipping: boolean;
  // Why a code applied earlier no longer discounts this cart, empty while it does: UNAVAILABLE, EXPIRED,
  // USAGE_LIMIT_REACHED, EMAIL_RESTRICTED or NOT_QUALIFYING. A code, so the page words it in its own
  // language - invalidatedMessageKey (promotions/applied-code) turns it into a message key
  invalidatedCode: string;
  /** @deprecated The same reason as an English sentence, from before it was a code - a storefront forked earlier still prints it. Use invalidatedCode */
  invalidatedReason: string;
  requiresCode: boolean;
  freeGifts: PromotionFreeGift[];
};

export type PromotionFreeGift = {
  // Null when the SKU doesn't resolve to a product on the current store
  productId: string | null;
  sku: string;
  // The product's name in the page's locale - the SKU only when it has none
  name: string;
  quantity: number;
  inCart: boolean;
  href: string | null;
};

export type SavedItem = {
  id: string;
  sku: string;
  name: string;
  imageUrl?: string | null;
  quantity: number;
};

export type Cart = {
  id: string;
  note: string;
  subtotal: number;
  totalDiscount: number;
  appliedCodes: AppliedPromotionCode[];
  lines: CartLine[];
  savedItems: SavedItem[];
  // Set on an offer the store built and sent - null on the shopper's own cart
  offer?: CartOffer | null;
};

export type CartOfferLock = "LINES" | "BILLING" | "SHIPPING" | "DELIVERY" | "COUPONS";
export type CartOfferState = "DRAFT" | "SENT" | "OPENED" | "COMPLETED" | "EXPIRED" | "REVOKED";

export type CartOffer = {
  expiresAt: string;
  message: string;
  state: CartOfferState;
  locks: CartOfferLock[];
  paymentMethods: string[];
  isGuest: boolean;
};

export function offerLocks(cart: Pick<Cart, "offer"> | null | undefined, lock: CartOfferLock): boolean {
  return !!cart?.offer?.locks.includes(lock);
}

export function cartLineCount(cart: Cart | null): number {
  if (!cart) return 0;
  return cart.lines.reduce((n, l) => n + l.quantity, 0);
}

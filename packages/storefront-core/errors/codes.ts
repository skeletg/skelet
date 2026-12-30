import { CHECKOUT_CODE_KEYS } from "../checkout/codes";
import { REVIEW_CODE_KEYS } from "../reviews/codes";
import { FILE_CODE_KEYS } from "../uploads/codes";

// A backend code to the key a template keeps its wording under (forms.errors in the bundled one)
export type CodeKeys = Readonly<Record<string, string>>;

// A code the shopper typed, refused. The rule and the code each have their own code for the same reason
const COUPON_CODE_KEYS: CodeKeys = {
  PROMOTION_CODE_NOT_FOUND: "couponNotFound",
  PROMOTION_RULE_INACTIVE: "couponInactive",
  PROMOTION_CODE_INACTIVE: "couponInactive",
  PROMOTION_RULE_MAX_USES: "couponMaxUses",
  PROMOTION_CODE_MAX_USES: "couponMaxUses",
  PROMOTION_RULE_NOT_YET_VALID: "couponNotYetValid",
  PROMOTION_CODE_NOT_YET_VALID: "couponNotYetValid",
  PROMOTION_RULE_EXPIRED: "couponExpired",
  PROMOTION_CODE_EXPIRED: "couponExpired",
  PROMOTION_CODE_ON_AUTO_APPLY_RULE: "couponAutoApply",
  PROMOTION_PER_CUSTOMER_LIMIT_RULE: "couponAlreadyUsed",
  PROMOTION_PER_CUSTOMER_LIMIT_CODE: "couponAlreadyUsed",
  // A code made out to one recipient, entered by someone else
  PROMOTION_CODE_EMAIL_RESTRICTED: "couponEmailRestricted",
};

// A bundle's choices, refused when it is added - the backend's text for these carries option and selection ids
const BUNDLE_CODE_KEYS: CodeKeys = {
  BUNDLE_SELECTION_MISSING: "bundleSelectionMissing",
  BUNDLE_VARIANT_MISSING: "bundleVariantMissing",
  BUNDLE_SELECTION_CARDINALITY: "bundleSelectionCount",
  BUNDLE_SELECTION_INVALID: "bundleOutdated",
  BUNDLE_OPTION_UNKNOWN: "bundleOutdated",
};

// The one table: whatever action a refusal comes back to, its code is said by the same key. The checkout, the review
// form and the uploads keep the codes they own beside their own code, and this consults them, so a phone number the
// address book refuses reads as it does in the checkout.
// A page that says a code its own way - an unpublished product is "an item in your cart" at the checkout and "this
// item" on its own page - hands codeKey its table, which is looked in first
const CODE_KEYS: CodeKeys = {
  ...CHECKOUT_CODE_KEYS,
  ...REVIEW_CODE_KEYS,
  ...FILE_CODE_KEYS,
  ...COUPON_CODE_KEYS,
  ...BUNDLE_CODE_KEYS,
  EMAIL_NOT_VERIFIED: "emailNotVerified",
  PRODUCT_OPTIONS_REQUIRED: "needsOptions",
  // Said for the product alone here. The checkout's table says them of an item in the cart
  PRODUCT_NOT_PUBLISHED: "productNotSold",
  PRODUCT_NOT_PURCHASABLE: "productNotSold",
};

// Every code the table has a key for, and every key it names - what a template needs wording for, each once
export const WORDED_CODES: readonly string[] = Object.keys(CODE_KEYS).sort();
export const CODE_MESSAGE_KEYS: readonly string[] = [...new Set(Object.values(CODE_KEYS))].sort();

// The message key for a backend code: the page's own table first, then the one above. undefined for a code the
// storefront has no words for - a plugin's refusal, say - which is left to the backend's own sentence
export function codeKey(code: string | null | undefined, own?: CodeKeys): string | undefined {
  if (!code) return undefined;
  return (own && Object.hasOwn(own, code) ? own[code] : undefined) ?? (Object.hasOwn(CODE_KEYS, code) ? CODE_KEYS[code] : undefined);
}

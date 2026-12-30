import { ASSISTANT_PROBLEMS } from "../assistant/problems";
import { CHECKOUT_CODE_KEYS } from "../checkout/codes";
import { companyReviewCodeKey, isCompanyReviewCode } from "../company-reviews/codes";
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

// Signing in, an account and its address book
const ACCOUNT_CODE_KEYS: CodeKeys = {
  UNAUTHENTICATED: "signInRequired",
  INVALID_CREDENTIALS: "invalidCredentials",
  ACCOUNT_DISABLED: "accountDisabled",
  ACCOUNT_LOCKED: "accountLocked",
  CUSTOMER_NOT_FOUND: "accountNotFound",
  EMAIL_NOT_VERIFIED: "emailNotVerified",
  EMAIL_ALREADY_VERIFIED: "emailAlreadyVerified",
  EMAIL_TAKEN: "emailTaken",
  EMAIL_REQUIRED: "checkoutEmailRequired",
  INVALID_EMAIL: "email",
  WEAK_PASSWORD: "passwordMin",
  PASSWORD_TOO_LONG: "passwordTooLong",
  INCORRECT_CURRENT_PASSWORD: "currentPasswordIncorrect",
  RESET_LINK_INVALID: "resetLinkInvalid",
  VERIFICATION_LINK_INVALID: "verificationLinkInvalid",
  VERIFICATION_EMAIL_MISMATCH: "verificationEmailMismatch",
  SSO_OFF: "ssoOff",
  SSO_EXPIRED: "ssoExpired",
  SSO_REFUSED: "ssoRefused",
  SSO_EMAIL_UNVERIFIED: "ssoEmailUnverified",
  ADDRESS_NOT_FOUND: "addressNotFound",
  TOO_MANY_ADDRESSES: "tooManyAddresses",
  COUNTRY_NOT_ALLOWED: "countryNotAllowed",
  REGION_REQUIRED: "regionRequired",
  INVALID_REGION: "regionInvalid",
  FIELD_TOO_LONG: "tooLong",
  CONSENT_REQUIRED: "consentRequired",
  // Too many tries at anything. A request to upload says it of uploads, from its own table
  RATE_LIMITED: "tooManyRequests",
};

// The cart, its lines and the options a product is added with
const CART_CODE_KEYS: CodeKeys = {
  CART_EMPTY: "cartEmpty",
  CART_NOT_ACTIVE: "checkoutCartMissing",
  CART_ALREADY_CONVERTED: "cartAlreadyOrdered",
  // Another customer's cart and one that is gone answer alike, and read alike
  CART_FORBIDDEN: "cartUnavailable",
  // The backend's sentence says how many are left. The key cannot: a form error takes no values
  CART_INSUFFICIENT_STOCK: "notEnoughStock",
  CART_LINE_NOT_FOUND: "cartLineNotFound",
  CART_LINE_CONFIGURED: "cartLineConfigured",
  CART_LINE_FOLLOWS_PARENT: "cartLineFollowsParent",
  CART_ADD_ON_REQUIRED: "cartAddOnRequired",
  CART_LINE_NOT_SAVEABLE: "cartLineNotSaveable",
  CART_NOTE_TOO_LONG: "tooLong",
  CART_HANDOFF_EXPIRED: "handoffExpired",
  CART_HANDOFF_INVALID: "handoffInvalid",
  CART_OFFER_LINK_INVALID: "offerLinkInvalid",
  CART_OFFER_OTHER_ACCOUNT: "offerOtherAccount",
  SAVED_ITEM_NOT_FOUND: "savedItemNotFound",
  QUANTITY_INVALID: "quantityInvalid",
  QUANTITY_OUT_OF_BOUNDS: "quantityOutOfBounds",
  PRODUCT_OPTIONS_REQUIRED: "needsOptions",
  PRODUCT_OPTION_MISSING: "optionRequired",
  PRODUCT_OPTION_INVALID: "invalidOption",
  PRODUCT_OPTION_CARDINALITY: "optionTooMany",
  PRODUCT_OPTION_HIDDEN: "optionUnavailable",
  // No surcharge in this currency, or not sold on this channel: either way the choice cannot be had here
  PRODUCT_OPTION_PRICE_UNAVAILABLE: "optionChoiceUnavailable",
  PRODUCT_OPTION_VALUE_UNAVAILABLE: "optionChoiceUnavailable",
  PRODUCT_OPTION_QTY_CONFLICT: "optionQuantityConflict",
  PRODUCT_OPTION_QTY_FORCED: "optionQuantityFixed",
  // The page was open while the merchant changed the product
  PRODUCT_OPTION_UNKNOWN: "optionsOutdated",
  WISHLIST_FULL: "wishlistFull",
  WISHLIST_PRODUCT_NOT_FOUND: "reviewProductUnavailable",
};

// Paying, and what an order is asked afterwards
const ORDER_CODE_KEYS: CodeKeys = {
  CHECKOUT_DELIVERY_OPTION_REQUIRED: "shippingMethodRequired",
  CHECKOUT_TOTAL_CHANGED: "checkoutTotalChanged",
  // A card that is not this store's and one that does not exist answer alike
  GIFT_CARD_NOT_FOUND: "giftCardInvalid",
  GIFT_CARD_EXPIRED: "giftCardExpired",
  GIFT_CARD_INACTIVE: "giftCardInactive",
  GIFT_CARD_CURRENCY_MISMATCH: "giftCardCurrencyMismatch",
  PAYMENT_PROVIDER_DISABLED: "paymentMethodOff",
  PAYMENT_PROVIDER_NOT_IN_COUNTRY: "paymentMethodUnavailable",
  PAYMENT_VAULT_UNSUPPORTED: "paymentMethodNotSaveable",
  PAYMENT_METHOD_LIMIT: "paymentMethodLimit",
  PAYMENT_METHOD_NOT_FOUND: "paymentMethodNotFound",
  PAYMENT_METHOD_SAVE_THROTTLED: "paymentMethodSaveThrottled",
  ORDER_NOT_FOUND: "orderUnknown",
  RETURN_EMPTY: "returnNothingSelected",
  RETURN_INVALID_QTY: "quantityInvalid",
  RETURN_EXCEEDS_SHIPPED: "returnTooMany",
  RETURN_ORDER_NOT_SHIPPED: "returnNotShipped",
  RETURN_BUNDLE_MIXED: "returnBundleMixed",
  RETURN_KIT_WHOLE_ONLY: "returnKitWhole",
  // The backend's sentence says which rule of the policy. The key says only that there is one
  RETURN_POLICY_DENIED: "returnNotAllowed",
  // Someone else's subscription and one that is gone answer alike
  SUBSCRIPTION_NOT_FOUND: "subscriptionNotFound",
  SUBSCRIPTION_NOT_OWNED: "subscriptionNotFound",
  LOYALTY_DISABLED: "loyaltyDisabled",
  LOYALTY_INSUFFICIENT: "loyaltyInsufficient",
  LOYALTY_INVALID_POINTS: "loyaltyInvalidPoints",
  REFERRAL_SELF: "referralSelf",
  REFERRAL_UNKNOWN_CODE: "referralUnknown",
};

// A product's reviews and questions, and the files that go with either
const CONTENT_CODE_KEYS: CodeKeys = {
  ALREADY_REVIEWED: "alreadyReviewed",
  QNA_INVALID_QUESTION: "questionLength",
  QNA_NAME_REQUIRED: "questionNameRequired",
  QNA_PRODUCT_NOT_FOUND: "reviewProductUnavailable",
  FILE_TOO_LARGE: "fileTooLarge",
  MEDIA_FILE_TOO_LARGE: "fileTooLarge",
  MEDIA_INVALID_FILENAME: "fileNameInvalid",
  MEDIA_INVALID_SIZE: "fileEmpty",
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
  ...ACCOUNT_CODE_KEYS,
  ...CART_CODE_KEYS,
  ...ORDER_CODE_KEYS,
  ...CONTENT_CODE_KEYS,
  // Said for the product alone here. The checkout's table says them of an item in the cart
  PRODUCT_NOT_PUBLISHED: "productNotSold",
  PRODUCT_NOT_PURCHASABLE: "productNotSold",
};

// Every code the table has a key for, and every key it names - what a template needs wording for, each once
export const WORDED_CODES: readonly string[] = Object.keys(CODE_KEYS).sort();
export const CODE_MESSAGE_KEYS: readonly string[] = [...new Set(Object.values(CODE_KEYS))].sort();

// Where a code gets its words. Most are a form error. A company review's refusal and the assistant's are worded by
// their own forms, from tables of their own, under names of their own (companyReviews.errors and assistant.problems in
// the bundled template)
export type CodeWording = { said: "form" | "companyReview" | "assistant"; key: string };

// undefined for a code the storefront has no words for at all. Every code the backend lists as a shopper's has them
export function wordingOf(code: string): CodeWording | undefined {
  const key = codeKey(code);
  if (key) return { said: "form", key };
  if (isCompanyReviewCode(code)) return { said: "companyReview", key: companyReviewCodeKey(code) };
  if (Object.hasOwn(ASSISTANT_PROBLEMS, code)) return { said: "assistant", key: ASSISTANT_PROBLEMS[code] };
  return undefined;
}

// The message key for a backend code: the page's own table first, then the one above. undefined for a code the
// storefront has no words for - a plugin's refusal, say - which is left to the backend's own sentence
export function codeKey(code: string | null | undefined, own?: CodeKeys): string | undefined {
  if (!code) return undefined;
  return (own && Object.hasOwn(own, code) ? own[code] : undefined) ?? (Object.hasOwn(CODE_KEYS, code) ? CODE_KEYS[code] : undefined);
}

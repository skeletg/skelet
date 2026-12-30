// Backend codes whose message is better said by the storefront, in the shopper's language: each names the message key a
// template keeps its wording under. On its own, apart from the actions, so the page can say a requirement's message the
// way a refused step says the same code - a client component can't import the server's actions for it
export const CHECKOUT_CODE_KEYS: Readonly<Record<string, string>> = {
  CHECKOUT_DESTINATION_REQUIRED: "checkoutDestinationRequired",
  CHECKOUT_POSTAL_CODE_REQUIRED: "postalCodeRequired",
  CHECKOUT_EMAIL_REQUIRED: "checkoutEmailRequired",
  CHECKOUT_PHONE_REQUIRED: "phoneRequired",
  CHECKOUT_COMPANY_REQUIRED: "companyRequired",
  CHECKOUT_BUSINESS_ID_REQUIRED: "checkoutBusinessIdRequired",
  CHECKOUT_BUSINESS_ID_INVALID: "businessIdInvalid",
  CHECKOUT_FIELD_REQUIRED: "checkoutFieldRequired",
  CHECKOUT_FIELD_INVALID: "checkoutFieldInvalid",
  CHECKOUT_PICKUP_CONTACT_REQUIRED: "checkoutPickupContactRequired",
  CHECKOUT_SHIPPING_ADDRESS_REQUIRED: "checkoutAddressRequired",
  CHECKOUT_BILLING_ADDRESS_REQUIRED: "checkoutBillingRequired",
  CHECKOUT_SHIPPING_METHOD_REQUIRED: "shippingMethodRequired",
  CHECKOUT_DELIVERY_POINT_REQUIRED: "deliveryPointRequired",
  CHECKOUT_DELIVERY_UNAVAILABLE: "deliveryUnavailable",
  CHECKOUT_DELIVERY_GROUP_UNKNOWN: "deliveryGroupChanged",
  DELIVERY_POINT_NOT_FOUND: "deliveryPointUnavailable",
  DELIVERY_SOURCE_UNAVAILABLE: "deliverySourceUnavailable",
  CART_EMAIL_INVALID: "email",
  SHIPPING_METHOD_UNAVAILABLE: "shippingMethodUnavailable",
  // Unavailable-class like the address validator's, so the code is all that survives here too
  SHIPPING_QUOTE_FAILED: "shippingQuoteFailed",
  CHECKOUT_CONFLICT: "checkoutConflict",
  CHECKOUT_FIELD_TOO_LONG: "checkoutFieldTooLong",
  TERMS_NOT_ACCEPTED: "tosRequired",
  PAYMENT_METHOD_UNAVAILABLE: "paymentMethodUnavailable",
  PAYMENT_REQUIRED: "paymentMethodRequired",
  CHECKOUT_PAYMENT_REQUIRED: "paymentMethodRequired",
  GIFT_CARD_INVALID: "giftCardInvalid",
  PHONE_INVALID: "phoneInvalid",
  PHONE_COUNTRY_NOT_ALLOWED: "phoneCountryNotAllowed",
  ADDRESS_INVALID: "addressInvalid",
  INSUFFICIENT_STOCK: "insufficientStock",
  BUNDLE_CHANGED: "bundleChanged",
  PRODUCT_NOT_PUBLISHED: "productUnavailable",
  PRODUCT_NOT_PURCHASABLE: "productUnavailable",
  ORDER_MINIMUM_NOT_MET: "orderMinimumNotMet",
  GUEST_CHECKOUT_DISABLED: "guestCheckoutDisabled",
  CART_OFFER_PAYMENT_NOT_ALLOWED: "offerPaymentNotAllowed",
  CART_OFFER_LOCKED: "offerLocked",
  CART_OFFER_EXPIRED: "offerExpired",
  CART_OFFER_REVOKED: "offerRevoked",
  // The front API scrubs an unavailable-class message, so the code is all that survives
  ADDRESS_VALIDATION_UNAVAILABLE: "addressValidationUnavailable",
};

// The message key for a backend code, undefined for one the storefront leaves to the backend's own text
export function checkoutCodeKey(code: string | null | undefined): string | undefined {
  return code ? CHECKOUT_CODE_KEYS[code] : undefined;
}

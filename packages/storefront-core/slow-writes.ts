// The backend's storefront mutations that are given 60 seconds where every other one gets 20: the checkout's steps, each
// of which quotes a carrier and may ask a remote validator, and the calls that reach the payment gateway. A mutation that
// selects one is waited for longer than that (graphql.ts), so the answer the shopper gets is the backend's own.
//
// The backend's half is frontFieldDeadlines in apps/backend/core/internal/wiring/deadlines.go, and `skelet check
// contracts` fails when the two lists differ: a field missing here is a shopper told the store is out of reach while
// their order is being placed
export const SLOW_WRITES = new Set([
  "placeOrder",
  "finalizeOrderPayment",
  "savePaymentMethod",
  "deleteMyPaymentMethod",
  "setCartDestination",
  "setCartShippingMethod",
  "setCartSplitDelivery",
  "setCartDelivery",
  "setCartDeliveryPoint",
  "setCartDetails",
  "setCartPaymentMethod",
  "applyGiftCard",
  "removeGiftCard",
  "setCartStoreCredit",
]);

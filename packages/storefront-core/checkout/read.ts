// Checkout reads - the cart's saved checkout, and what its delivery groups are offered. All server-side: the page
// re-renders from these after every step instead of the browser fetching options itself


import { perRequest } from "../request";
import {
  CheckoutStateDocument,
  DeliveryPointsDocument,
  PaymentMethodsDocument,
  type CheckoutStateQuery,
  type DeliveryPointsQuery,
} from "./operations.gql";
import { gqlFetch } from "../graphql";

import type { Requirement } from "./asks";

export type CheckoutState = Omit<NonNullable<CheckoutStateQuery["cart"]>["checkout"], "requirements"> & {
  requirements: Requirement[];
};
export type CheckoutAddress = NonNullable<CheckoutState["shippingAddress"]>;
export type CheckoutDestination = NonNullable<CheckoutState["destination"]>;
export type DeliveryGroup = CheckoutState["deliveryGroups"][number];
export type DeliveryChoice = DeliveryGroup["choices"][number];
export type DeliveryPoint = DeliveryPointsQuery["deliveryPoints"][number];
export type PaymentMethodOption = {
  providerSlug: string;
  displayName: string;
  sortOrder: number;
  instructions: string;
  isOffline: boolean;
};

// Throws on a backend failure - the page can't render a checkout it can't read, and the error boundary says so
export const getCheckoutState = perRequest(async (cartId: string): Promise<CheckoutState | null> => {
  const res = await gqlFetch(CheckoutStateDocument, { id: cartId });
  return (res.data.cart?.checkout as CheckoutState | undefined) ?? null;
});

// Every method the channel takes for this cart, a gateway's included. Which of them a storefront can see a shopper
// through is the storefront's to say - it knows what payment UI it has installed, and this package doesn't. A storefront
// that lists a gateway it has no UI for places orders nobody can pay
export async function getPaymentMethods(countryCode: string, cartId: string): Promise<PaymentMethodOption[]> {
  try {
    const res = await gqlFetch(PaymentMethodsDocument, { countryCode, cartId });
    return [...res.data.paymentMethods].sort((a, b) => a.sortOrder - b.sortOrder);
  } catch {
    return [];
  }
}

// What this checkout can pay with: eligible in the destination's country (or the billing address's, for a cart with
// nothing to ship), narrowed to an offer's own list. The page lists the ones it can take payment for, and
// placeOrderAction rechecks the shopper's pick against all of them
export async function checkoutPaymentMethods(
  checkout: CheckoutState,
  cartId: string,
  offerMethods: string[] = [],
): Promise<PaymentMethodOption[]> {
  const country = checkout.destination?.countryCode ?? checkout.billingAddress?.countryCode;
  if (!country) return [];
  const methods = await getPaymentMethods(country, cartId);
  return offerMethods.length ? methods.filter((m) => offerMethods.includes(m.providerSlug)) : methods;
}

// The stores or PO boxes a group's chosen delivery can go to, near the cart's destination - an unreachable
// source is reported separately from an empty result so the shopper can retry
export type DeliveryPointsResult = { points: DeliveryPoint[]; unavailable: boolean };

export async function getDeliveryPoints(cartId: string, groupKey: string, search?: string): Promise<DeliveryPointsResult> {
  try {
    const res = await gqlFetch(DeliveryPointsDocument, { cartId, groupKey, search: search || null });
    return { points: res.data.deliveryPoints, unavailable: false };
  } catch {
    return { points: [], unavailable: true };
  }
}

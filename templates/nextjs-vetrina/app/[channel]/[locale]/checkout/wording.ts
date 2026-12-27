import { useTranslations } from "next-intl";

import type { Requirement } from "@skelet/storefront-core/checkout/asks";
import { checkoutCodeKey } from "@skelet/storefront-core/checkout/codes";

// The checkout's backend-written wording, said in the page's language. A requirement's label and message and the
// built-in pickup method's name arrive in English whatever the locale, but each carries a stable code - its type, its
// error code, the delivery kind, the carrier - so the theme looks its own words up by that and keeps the backend's text
// for anything it has none for. What the merchant typed (option, method and payment names) is not looked up here: the
// backend returns it in the page's language already

// A message by a key only known at runtime, null when the messages have none - useCheckoutWording and the checkout
// page each build one over their own translator, the page's with the locale off its segment
export type Lookup = (key: string, values?: Record<string, string>) => string | null;

const PICKUP_CARRIER = "pickup";
const DELIVERY_UNAVAILABLE = "CHECKOUT_DELIVERY_UNAVAILABLE";

export type CheckoutWording = ReturnType<typeof checkoutWording>;

export function checkoutWording(say: Lookup) {
  // A line nothing can deliver is an order-wide delivery_option requirement labelled with the line's name
  const undeliverableLine = (r: Requirement) => r.scope === "order" && r.type === "delivery_option";

  return {
    // kind is the delivery kind the group chose - a point is a "Store" for a pickup and a "Pickup point" for a locker
    label(r: Requirement, kind?: string | null): string {
      if (r.type === "point") return (kind ? say(`checkout.requirements.point.${kind}`) : null) ?? r.label;
      // Named by the merchant or by the cart: the chosen option's name, or the line that can't be delivered
      if (r.type === "delivery_option" && (r.status === "SATISFIED" || undeliverableLine(r))) return r.label;
      return say(`checkout.requirements.label.${r.type}`) ?? r.label;
    },

    message(r: Requirement): string {
      if (r.code === DELIVERY_UNAVAILABLE && undeliverableLine(r)) {
        return say("checkout.requirements.undeliverable", { item: r.label }) ?? r.message;
      }
      const key = checkoutCodeKey(r.code);
      return (key ? say(`forms.errors.${key}`) : null) ?? r.message;
    },

    // The two carriers core ships are named by core, in English; a plugin's carrier is a brand and keeps its name
    carrierName(c: { carrierSlug: string; carrierName: string }): string {
      return say(`checkout.requirements.carrier.${c.carrierSlug}`) ?? c.carrierName;
    },

    // Every other method is named by the merchant or by its carrier
    methodName(c: { carrierSlug: string; methodName: string }): string {
      return (c.carrierSlug === PICKUP_CARRIER ? say("checkout.requirements.pickupMethod") : null) ?? c.methodName;
    },
  };
}

// For a client or a non-async server component
export function useCheckoutWording(): CheckoutWording {
  const t = useTranslations();
  // The one untyped lookup, as in useErrorText: these keys are built from what the backend sent, and t.has vets them
  return checkoutWording((key, values) => {
    const k = key as Parameters<typeof t>[0];
    return t.has(k) ? t(k, values) : null;
  });
}

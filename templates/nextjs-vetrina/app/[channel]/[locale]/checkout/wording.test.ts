import { describe, expect, it } from "vitest";

import type { Requirement } from "@skelet/storefront-core/checkout/asks";
import de from "@/messages/de.json";
import en from "@/messages/en.json";

import { checkoutWording, type Lookup } from "./wording";

type Messages = { [key: string]: string | Messages };

// The lookup the page builds over next-intl, over the message files themselves: a dotted key, {placeholders} filled in
function lookup(messages: Messages): Lookup {
  return (key, values = {}) => {
    let at: string | Messages | undefined = messages;
    for (const part of key.split(".")) at = typeof at === "object" ? at[part] : undefined;
    return typeof at === "string" ? at.replace(/\{(\w+)\}/g, (_, name: string) => values[name] ?? "") : null;
  };
}

const req = (more: Partial<Requirement>): Requirement => ({
  scope: "group-0", type: "point", label: "Store", mode: "REQUIRED", status: "MISSING", code: "", message: "", ...more,
});

const german = checkoutWording(lookup(de));
const english = checkoutWording(lookup(en));

// The backend writes these in English on every locale - the theme says each by its code, and keeps the backend's text
// wherever it has no words of its own
describe("checkoutWording", () => {
  it("calls a point what the chosen delivery kind calls one", () => {
    expect(german.label(req({}), "store_pickup")).toBe("Filiale");
    expect(german.label(req({ label: "Pickup point" }), "parcel_locker")).toBe("Abholstation");
    expect(english.label(req({ label: "Pickup point" }), "parcel_locker")).toBe("Pickup point");
  });

  it("keeps a plugin kind's own name for its points", () => {
    expect(german.label(req({ label: "Locker" }), "acme_locker")).toBe("Locker");
    expect(german.label(req({ label: "Locker" }))).toBe("Locker");
  });

  it("labels a block by its type", () => {
    expect(german.label(req({ scope: "order", type: "billing_address", label: "Billing address" }))).toBe("Rechnungsadresse");
    expect(german.label(req({ type: "delivery_option", label: "Delivery" }))).toBe("Lieferung");
    expect(german.label(req({ scope: "order", type: "loyalty_number", label: "Loyalty number" }))).toBe("Loyalty number");
  });

  it("leaves a name the merchant or the cart gave alone", () => {
    expect(german.label(req({ type: "delivery_option", status: "SATISFIED", label: "Express bis 12 Uhr" }))).toBe("Express bis 12 Uhr");
    expect(german.label(req({ scope: "order", type: "delivery_option", status: "INVALID", label: "Piano" }))).toBe("Piano");
  });

  it("says a requirement's message by its code", () => {
    expect(german.message(req({ code: "CHECKOUT_DELIVERY_POINT_REQUIRED", message: "Choose a store" }))).toBe(de.forms.errors.deliveryPointRequired);
    expect(german.message(req({ scope: "order", type: "payment", code: "CHECKOUT_PAYMENT_REQUIRED", message: "Choose how to pay" }))).toBe(de.forms.errors.paymentMethodRequired);
    expect(german.message(req({ type: "delivery_option", code: "CHECKOUT_DELIVERY_UNAVAILABLE", message: "These items can't be delivered here" }))).toBe(de.forms.errors.deliveryUnavailable);
  });

  it("names the line nothing can deliver", () => {
    const r = req({ scope: "order", type: "delivery_option", status: "INVALID", label: "Piano", code: "CHECKOUT_DELIVERY_UNAVAILABLE", message: "Piano can't be delivered with the options this store offers" });
    expect(german.message(r)).toBe("Piano kann mit den Lieferoptionen dieses Shops nicht geliefert werden.");
    expect(english.message(r)).toBe("Piano can't be delivered with the options this store offers.");
  });

  it("keeps the backend's message for a code it has no words for", () => {
    expect(german.message(req({ code: "ACME_AGE_CHECK_REQUIRED", message: "Confirm your age" }))).toBe("Confirm your age");
    expect(german.message(req({ code: "", message: "" }))).toBe("");
  });

  it("names the built-in pickup method, and no other", () => {
    expect(german.methodName({ carrierSlug: "pickup", methodName: "Collect in store" })).toBe("Abholung in der Filiale");
    expect(german.methodName({ carrierSlug: "builtin", methodName: "Standardversand" })).toBe("Standardversand");
    expect(german.methodName({ carrierSlug: "dhl", methodName: "DHL Paket" })).toBe("DHL Paket");
  });
});

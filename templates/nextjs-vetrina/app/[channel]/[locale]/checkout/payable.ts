import type { PaymentMethodOption } from "@skelet/storefront-next/checkout/read";
import { getPaymentUI } from "@/app/plugins/registry";

// The gateways that send the shopper to their own hosted page, so need no fields here: PAYMENT_HOSTED_GATEWAYS, provider
// slugs separated by spaces or commas. Read on the server and handed to the payment step
export function hostedGateways(): string[] {
  return (process.env.PAYMENT_HOSTED_GATEWAYS ?? "").split(/[\s,]+/).filter(Boolean);
}

// The methods this storefront can see a shopper through, out of the ones the channel takes. One with nobody else
// behind it always; a gateway only with its payment UI installed (registerPaymentUI) or named as hosted. Offering any
// other places an order with a payment step no page here can run, and the shopper is left with an unpaid order
export function payableMethods(methods: PaymentMethodOption[], hosted: string[]): PaymentMethodOption[] {
  return methods.filter((m) => m.isOffline || getPaymentUI(m.providerSlug) !== undefined || hosted.includes(m.providerSlug));
}

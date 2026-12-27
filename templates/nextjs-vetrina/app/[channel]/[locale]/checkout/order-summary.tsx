import { getTranslations } from "next-intl/server";

import { ApproxPrice } from "@/app/components/ApproxPrice";
import { CartLineOptionsList } from "@/app/components/CartLineOptionsList";
import { ChargeCurrencyNote } from "@/app/components/ChargeCurrencyNote";
import { Slots } from "@/app/plugins/Slots";
import { OwnCartLink } from "@/app/components/offer/LeaveOfferCheckout";
import { formatPrice } from "@skelet/storefront-next/cart/read";
import { getChannel } from "@skelet/storefront-next/channel/read";
import type { Cart } from "@skelet/storefront-core/cart/types";
import type { CheckoutState } from "@skelet/storefront-next/checkout/read";
import { displayName } from "@skelet/storefront-core/display";
import { mediaThumb } from "@skelet/storefront-core/media-thumb";
import { describeAppliedCode, giftSummary } from "@skelet/storefront-core/promotions/applied-code";

import { CheckoutCoupon } from "./coupon";

type Currency = string | { code: string; symbol?: string; symbolPosition?: string };

// The cart as checkout will charge it - lines with their picks, applied codes, a discount code field and the totals the
// placement path prices. Shipping and tax show once there's a destination to price them for
export async function OrderSummary({
  cart,
  checkout,
  currency,
  locale,
}: {
  cart: Cart;
  checkout: CheckoutState;
  currency: Currency;
  locale: string;
}) {
  // An offer's price is the store's - the code box would apply to the shopper's own cart anyway
  const coupons = !cart.offer;
  const t = await getTranslations({ locale, namespace: "checkout" });
  const to = await getTranslations({ locale, namespace: "order" });
  const priced = checkout.destination !== null;
  const taxIncluded = (await getChannel())?.taxInclusivePricing === true;
  return (
    <>
      <ul className="space-y-3">
        {cart.lines.map((line) => (
          <li key={line.id} className="flex items-start gap-3">
            <span className="relative shrink-0">
              {line.imageUrl ? (
                // eslint-disable-next-line @next/next/no-img-element
                <img
                  src={mediaThumb(line.imageUrl, 96)}
                  alt=""
                  width={48}
                  height={48}
                  className="size-12 rounded-md border border-border object-cover"
                  loading="lazy"
                  decoding="async"
                />
              ) : (
                <span className="block size-12 rounded-md border border-border bg-muted" aria-hidden />
              )}
              <span className="absolute -right-1.5 -top-1.5 grid min-w-5 place-items-center rounded-full bg-foreground px-1 text-[11px] font-semibold text-background">
                {line.quantity}
              </span>
            </span>
            <div className="min-w-0 flex-1">
              <p className="truncate">{displayName(line.name, line.sku)}</p>
              {/* Same pick summary the cart line shows - the last look before payment shouldn't hide what was configured */}
              <CartLineOptionsList options={line.options} className="mt-0.5 space-y-0.5 text-xs text-muted-foreground" />
            </div>
            <span className="shrink-0 tabular-nums">{formatPrice(line.totalPrice, currency, locale)}</span>
          </li>
        ))}
      </ul>

      {cart.appliedCodes.length > 0 ? (
        <ul className="mt-4 space-y-1 border-t border-border pt-3 text-xs">
          {cart.appliedCodes.map((c) => {
            const b = describeAppliedCode(c);
            return (
              <li
                key={c.code || b.label}
                className={`flex justify-between gap-2 ${b.invalidatedReason ? "text-amber-700" : "text-emerald-700"}`}
              >
                <span className="min-w-0 truncate">
                  <span className={c.code ? "font-mono" : ""}>{b.label}</span>
                  {b.invalidatedReason ? (
                    <span className="text-muted-foreground">{t("noLongerValid", { reason: b.invalidatedReason })}</span>
                  ) : null}
                  {b.giftsInCart.length > 0 ? (
                    <span>{t("freeGifts", { gifts: giftSummary(b.giftsInCart) })}</span>
                  ) : null}
                </span>
                {/* Only a real subtotal discount gets a money line - a free-shipping or gift code has none, and printing
                    -$0.00 reads as broken */}
                {b.discountCents > 0 ? (
                  <span className="shrink-0 tabular-nums">−{formatPrice(b.discountCents, currency, locale)}</span>
                ) : b.freeShipping ? (
                  <span className="shrink-0 uppercase tracking-wider">{t("freeShip")}</span>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}

      {coupons ? <CheckoutCoupon /> : null}

      <Totals
        totals={checkout.totals}
        priced={priced}
        taxIncluded={taxIncluded}
        currency={currency}
        locale={locale}
        labels={{
          subtotal: to("subtotal"),
          discount: to("discount"),
          shipping: to("shipping"),
          tax: to("tax"),
          taxIncluded: to("taxIncluded"),
          total: to("total"),
          afterPostcode: t("afterPostcode"),
          giftCards: t("giftCardsApplied"),
          storeCredit: t("storeCreditApplied"),
          amountDue: t("amountDue"),
        }}
      />
      {/* Under the total, a plugin's financing offer or delivery promise */}
      <Slots zone="checkout:summary" ctx={{ cartId: cart.id, totalCents: checkout.totals.totalCents, currency }} />

      <OwnCartLink href={cart.offer ? `/cart/offer?cartId=${encodeURIComponent(cart.id)}` : "/cart"} className="mt-6 inline-block text-xs text-muted-foreground underline">
        {t("editCart")}
      </OwnCartLink>
    </>
  );
}

// The cart's own totals, priced the way placement charges - shipping and tax only once there's a destination
function Totals({
  totals,
  priced,
  taxIncluded,
  currency,
  locale,
  labels,
}: {
  totals: CheckoutState["totals"];
  priced: boolean;
  taxIncluded: boolean;
  currency: Currency;
  locale: string;
  labels: Record<
    | "subtotal"
    | "discount"
    | "shipping"
    | "tax"
    | "taxIncluded"
    | "total"
    | "afterPostcode"
    | "giftCards"
    | "storeCredit"
    | "amountDue",
    string
  >;
}) {
  const tenders = totals.giftCardCents + totals.storeCreditCents;
  return (
    <>
      <dl className="mt-4 space-y-1 border-t border-border pt-3 text-sm" aria-live="polite">
        <Row label={labels.subtotal}>
          {formatPrice(totals.subtotalCents, currency, locale)}
          <ApproxPrice cents={totals.subtotalCents} />
        </Row>
        {totals.discountCents > 0 ? (
          <Row label={labels.discount} className="text-emerald-700">
            −{formatPrice(totals.discountCents, currency, locale)}
          </Row>
        ) : null}
        <Row label={labels.shipping}>
          {priced ? (
            formatPrice(totals.shippingCents, currency, locale)
          ) : (
            <span className="text-muted-foreground">{labels.afterPostcode}</span>
          )}
        </Row>
        {/* A plugin's charge on top - cash-on-delivery handling, an eco fee - under its own label */}
        {(totals.fees ?? []).map((fee) => (
          <Row key={fee.key} label={fee.label}>
            {formatPrice(fee.amount, currency, locale)}
          </Row>
        ))}
        {/* Tax already inside the prices isn't one more amount to add, so it's said under the total instead */}
        {taxIncluded ? null : (
          <Row label={labels.tax}>
            {priced ? (
              formatPrice(totals.taxCents, currency, locale)
            ) : (
              <span className="text-muted-foreground">{labels.afterPostcode}</span>
            )}
          </Row>
        )}
        {totals.giftCardCents > 0 ? (
          <Row label={labels.giftCards}>−{formatPrice(totals.giftCardCents, currency, locale)}</Row>
        ) : null}
        {totals.storeCreditCents > 0 ? (
          <Row label={labels.storeCredit}>−{formatPrice(totals.storeCreditCents, currency, locale)}</Row>
        ) : null}
      </dl>
      <ChargeCurrencyNote />
      <p className="mt-4 flex justify-between border-t border-border pt-3 text-base font-semibold">
        <span>{tenders > 0 ? labels.amountDue : labels.total}</span>
        <span className="tabular-nums">
          {formatPrice(tenders > 0 ? totals.amountDueCents : totals.totalCents, currency, locale)}
        </span>
      </p>
      {/* The figures above stop short of the order's real total - a plugin's fee turned this checkout down, or pricing failed */}
      {totals.problem ? (
        <p role="alert" className="mt-3 rounded-lg border border-destructive/40 p-3 text-sm text-destructive">
          {totals.problem}
        </p>
      ) : null}
      {taxIncluded && priced && totals.taxCents > 0 ? (
        <p className="mt-1 flex justify-between text-xs text-muted-foreground">
          <span>{labels.taxIncluded}</span>
          <span className="tabular-nums">{formatPrice(totals.taxCents, currency, locale)}</span>
        </p>
      ) : null}
    </>
  );
}

function Row({ label, children, className }: { label: string; children: React.ReactNode; className?: string }) {
  return (
    <div className={`flex justify-between gap-2 ${className ?? ""}`.trim()}>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="tabular-nums">{children}</dd>
    </div>
  );
}

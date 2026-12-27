import { NextIntlClientProvider } from "next-intl";
import { getMessages, getTranslations } from "next-intl/server";

import { getCompanyReviewForm } from "@skelet/storefront-next/company-reviews/read";

import { CompanyReviewForm } from "./CompanyReviewForm";

// The review form on an order's page, for the signed-in customer and for a guest holding the order's email. What it
// is about is the channel's choice: this order, or the company as a whole. It renders nothing when a review can't be
// written here - reviews are off, the order isn't fulfilled yet, or the backend couldn't say
//
// Everything here follows the locale it is given, which is the URL's: what the backend is asked, the heading, and the
// form's own wording, which the panel hands down itself so that a refusal reads in the language of the page whatever
// the provider further up resolved
export async function OrderReviewPanel({
  locale,
  orderId,
  orderNumber,
  guestEmail,
}: {
  locale: string;
  orderId: string;
  orderNumber: string;
  // The guest order page's credential. Absent on the account's order page, where the customer is signed in
  guestEmail?: string;
}) {
  const order = { orderId, ...(guestEmail ? { guestEmail } : {}) };
  const form = await getCompanyReviewForm(locale, order);
  if (!form?.canWrite) return null;
  const [t, messages] = await Promise.all([getTranslations({ locale, namespace: "companyReviews.panel" }), getMessages({ locale })]);
  const aboutOrder = form.subject === "ORDER";
  return (
    <section id="company-review" className="glass mt-6 rounded-xl p-5">
      <h2 className="text-xs font-medium uppercase tracking-wider text-muted-foreground">{aboutOrder ? t("orderTitle") : t("companyTitle")}</h2>
      <p className="mt-1 text-xs text-muted-foreground">{aboutOrder ? t("orderIntro", { number: orderNumber }) : t("companyIntro")}</p>
      <div className="mt-4">
        <NextIntlClientProvider locale={locale} messages={{ companyReviews: messages.companyReviews }}>
          <CompanyReviewForm locale={locale} aspects={form.aspects} existing={form.existing ?? null} order={order} />
        </NextIntlClientProvider>
      </div>
    </section>
  );
}

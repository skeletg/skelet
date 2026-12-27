// Review submission page

import { redirect } from "next/navigation";
import { getLocale, getTranslations } from "next-intl/server";
import { withLocalePrefix } from "@skelet/storefront-next/locale/path";

import { getProduct } from "@skelet/storefront-next/catalog/read";
import { getCustomerOrNull } from "@skelet/storefront-next/customer/read";
import { productHref } from "@skelet/storefront-core/entity-href";
import { loadMyReviewState } from "@skelet/storefront-next/reviews/actions-client";
import { getMyReview, getProductWithReviews } from "@skelet/storefront-next/reviews/read";
import { ReviewForm } from "./ReviewForm";
import { OwnReviewNote } from "./OwnReviewNote";

type Params = { id: string };

export default async function ReviewSubmissionPage({
  params,
}: {
  params: Promise<Params>;
}) {
  const { id } = await params;
  const customer = await getCustomerOrNull();

  const { product } = await getProductWithReviews(id);
  if (!product) redirect(await productPage(id));
  // ProductWithReviews is a public op - sent without the session so the PDP can cache it - so its customerCanReview
  // always reads NOT_AUTHENTICATED, which bounced every signed-in customer between here and the login page
  const eligibility =
    (await loadMyReviewState(id)).eligibility ?? product!.customerCanReview;
  if (!eligibility.canReview) {
    if (eligibility.reason === "NOT_AUTHENTICATED") {
      const returnTo = encodeURIComponent(`/products/${id}/review`);
      redirect(await withLocalePrefix(`/account/login?returnTo=${returnTo}`, await getLocale()));
    }
    if (eligibility.reason !== "ALREADY_REVIEWED") redirect(await productPage(id));
  }

  // Editing starts from what the customer wrote - the form replaces the whole review, so a blank one
  // would drop every answer and file they didn't type in again
  const mine = customer ? await getMyReview(id) : null;

  const t = await getTranslations("product.reviewForm");
  return (
    <main className="mx-auto w-full max-w-2xl px-6 pt-6 pb-10">
      <h1 className="text-2xl font-extrabold tracking-tight">{mine ? t("editTitle") : t("title")}</h1>
      <p className="mt-1 text-sm text-muted-foreground">
        {t.rich("reviewing", {
          name: () => (
            <span className="font-medium text-foreground">
              {product!.name ?? product!.sku}
            </span>
          ),
        })}
      </p>
      <OwnReviewNote status={mine?.status} />
      <ReviewForm
        productId={id}
        questions={product!.reviewQuestions}
        isGuest={!customer}
        initial={mine}
      />
    </main>
  );
}

// The PDP lives only at its pretty URL - /products/<id> is a 404 since the catch-all took over
async function productPage(id: string): Promise<string> {
  const { product } = await getProduct(id);
  return withLocalePrefix(product ? productHref(product) : "/", await getLocale());
}

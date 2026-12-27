"use client";

import { useState, useTransition } from "react";
import { useTranslations } from "next-intl";

import { formatDate } from "@skelet/storefront-core/format";
import { loadCompanyReviewsPage } from "@skelet/storefront-next/company-reviews/actions";
import type { CompanyReviewItem, CompanyReviewsPage } from "@skelet/storefront-next/company-reviews/read";

import { CompanyReviewStars } from "./CompanyReviewStars";

// The approved reviews under the company's rating, newest first. The first page arrives with the cached page; the
// rest come a page at a time when asked for. A review keeps the language it was written in

// "German", "Deutsch" - the review's language named in the page's. A code Intl doesn't know is shown as it is
function languageName(code: string, pageLocale: string): string {
  try {
    return new Intl.DisplayNames([pageLocale], { type: "language" }).of(code.replace("_", "-")) ?? code;
  } catch {
    return code;
  }
}

export function CompanyReviewList({ locale, initial, pageSize }: { locale: string; initial: CompanyReviewsPage; pageSize: number }) {
  const t = useTranslations("companyReviews.block");
  const [items, setItems] = useState(initial.items);
  const [total, setTotal] = useState(initial.total);
  const [pending, startTransition] = useTransition();

  const showMore = () => {
    if (pending) return;
    startTransition(async () => {
      const page = await loadCompanyReviewsPage(locale, items.length, pageSize);
      // Soft-fail: what is on screen stays
      if (!page) return;
      // A review approved since the last page moves the window by one - never list the same review twice
      const have = new Set(items.map((r) => r.id));
      setItems([...items, ...page.items.filter((r) => !have.has(r.id))]);
      setTotal(page.total);
    });
  };

  return (
    <div className="mt-8">
      <ul className="grid gap-4">
        {items.map((review) => (
          <li key={review.id}>
            <ReviewCard review={review} locale={locale} />
          </li>
        ))}
      </ul>
      {items.length < total ? (
        <div className="mt-6 flex justify-center">
          <button
            type="button"
            onClick={showMore}
            disabled={pending}
            className="inline-flex h-10 items-center justify-center rounded-md border border-foreground/25 px-5 text-sm font-semibold transition hover:border-foreground disabled:cursor-not-allowed disabled:opacity-60"
          >
            {pending ? t("loading") : t("showMore")}
          </button>
        </div>
      ) : null}
    </div>
  );
}

function ReviewCard({ review, locale }: { review: CompanyReviewItem; locale: string }) {
  const t = useTranslations("companyReviews.block");
  // Marked when it isn't the page's language: a screen reader pronounces it right and a browser offers to translate it
  const foreign = review.locale !== "" && review.locale.toLowerCase() !== locale.toLowerCase();
  const lang = foreign ? review.locale : undefined;
  return (
    <article className="rounded-xl border border-border bg-card p-5">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <p className="flex flex-wrap items-center gap-2">
            <span className="text-sm font-medium">{review.authorName || t("customer")}</span>
            {review.verifiedBuyer ? (
              <span className="rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-400">
                {t("verified")}
              </span>
            ) : null}
          </p>
          <time dateTime={review.submittedAt} className="text-xs text-muted-foreground">
            {formatDate(review.submittedAt, locale)}
          </time>
        </div>
        <CompanyReviewStars value={review.rating} label={t("starsLabel", { rating: review.rating })} />
      </header>

      {review.aspectRatings.length > 0 ? (
        <ul className="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground">
          {review.aspectRatings.map((a) => (
            <li key={a.aspect.id} data-testid="aspect-rating">
              {a.aspect.label} <span className="font-medium tabular-nums text-foreground">{a.rating} / 5</span>
            </li>
          ))}
        </ul>
      ) : null}

      {review.comment ? (
        <p lang={lang} className="mt-3 whitespace-pre-wrap text-sm leading-relaxed text-foreground">
          {review.comment}
        </p>
      ) : null}
      {foreign ? (
        <p className="mt-2 text-xs text-muted-foreground" data-testid="written-in">
          {t("writtenIn", { language: languageName(review.locale, locale) })}
        </p>
      ) : null}

      {review.reply ? (
        <div className="mt-4 rounded-md border-l-2 border-border pl-3 text-sm">
          <p className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
            {t("reply")}
            {review.repliedAt ? <span className="ml-2 font-normal normal-case tracking-normal">{formatDate(review.repliedAt, locale)}</span> : null}
          </p>
          <p className="mt-1 whitespace-pre-wrap">{review.reply}</p>
        </div>
      ) : null}
    </article>
  );
}

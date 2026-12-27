import { getLocale, getTranslations } from "next-intl/server";

import { companyReviewPageSize, getCompanyReviewSummary, getCompanyReviews, type CompanyReviewSummary } from "@skelet/storefront-next/company-reviews/read";
import { CompanyReviewList } from "@/app/components/company-reviews/CompanyReviewList";
import { CompanyReviewStars } from "@/app/components/company-reviews/CompanyReviewStars";
import { WriteCompanyReview } from "@/app/components/company-reviews/WriteCompanyReview";

import type { Block } from "./blocks";
import { readNumber, readString } from "./blocks";
import { CmsSection } from "./Section";

// What buyers say about the company, on whichever page the merchant puts it: the average, how many reviews it is
// made of, how they spread over one to five stars, and each aspect's average - then, when the block lists them, the
// approved reviews themselves. All of it is the request's channel's, in every language it was written in
//
// Nothing renders while the channel collects no company reviews, and a channel with no approved review shows no
// rating at all - a zero would read as a verdict. Where the company is the subject, "Write a review" is offered
// either way
export async function CompanyReviewsBlock({ block }: { block: Block }) {
  const heading = readString(block.props, "heading");
  const listed = readString(block.props, "show") !== "summary";
  const pageSize = companyReviewPageSize(readNumber(block.props, "pageSize"));
  const locale = await getLocale();
  const summary = await getCompanyReviewSummary(locale);
  if (!summary?.enabled) return null;
  const [page, t] = await Promise.all([
    listed ? getCompanyReviews(locale, { limit: pageSize }) : null,
    getTranslations({ locale, namespace: "companyReviews.block" }),
  ]);
  const rated = summary.count > 0 && summary.average != null;

  return (
    <CmsSection heading={heading}>
      <div id="company-reviews" className="scroll-mt-28">
        {rated ? <Summary summary={summary} locale={locale} t={t} /> : <p className="text-sm text-muted-foreground">{t("none")}</p>}
        {page && page.items.length > 0 ? <CompanyReviewList locale={locale} initial={page} pageSize={pageSize} /> : null}
        {summary.subject === "COMPANY" ? <WriteCompanyReview locale={locale} /> : null}
      </div>
    </CmsSection>
  );
}

function Summary({
  summary,
  locale,
  t,
}: {
  summary: CompanyReviewSummary;
  locale: string;
  t: Awaited<ReturnType<typeof getTranslations<"companyReviews.block">>>;
}) {
  // One decimal, written the way the page's language writes it - 4,5 in German, 4.5 in English
  const number = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  const average = summary.average ?? 0;
  const rated = summary.distribution.reduce((sum, n) => sum + n, 0);
  // An aspect nobody has rated yet has no average to show
  const aspects = summary.aspects.filter((a) => a.average != null && a.count > 0);
  return (
    <div className="grid gap-6 rounded-2xl border border-border bg-muted p-6 lg:grid-cols-[auto_1fr_1fr] lg:items-center lg:gap-10">
      <div className="flex items-center gap-5 lg:flex-col lg:items-start lg:gap-2">
        <div>
          <p className="text-5xl font-semibold leading-none tabular-nums tracking-tight" data-testid="company-rating">
            {number.format(average)}
            <span className="ml-1 text-lg font-normal text-muted-foreground">/ 5</span>
          </p>
          <p className="mt-2 text-xs uppercase tracking-wider text-muted-foreground">{t("count", { count: summary.count })}</p>
        </div>
        <CompanyReviewStars value={average} size="lg" label={t("starsLabel", { rating: number.format(average) })} />
      </div>

      <ul className="grid gap-1.5">
        {[5, 4, 3, 2, 1].map((star) => {
          const count = summary.distribution[star - 1] ?? 0;
          const pct = rated > 0 ? (count / rated) * 100 : 0;
          return (
            <li key={star} className="flex items-center gap-3 text-xs" aria-label={t("starCount", { stars: star, count })} data-testid="star-count">
              <span className="w-6 text-muted-foreground tabular-nums" aria-hidden="true">
                {star}★
              </span>
              <span className="h-2 flex-1 overflow-hidden rounded-full bg-border" aria-hidden="true">
                <span className="block h-full rounded-full bg-amber-500" style={{ width: `${pct.toFixed(1)}%` }} />
              </span>
              <span className="w-8 text-right text-muted-foreground tabular-nums" aria-hidden="true">
                {count}
              </span>
            </li>
          );
        })}
      </ul>

      {aspects.length > 0 ? (
        <div className="grid gap-3">
          <p className="text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">{t("byAspect")}</p>
          <ul className="grid gap-2.5 text-sm">
            {aspects.map((a) => (
              <li key={a.aspect.id} className="grid gap-1" data-testid="aspect-average">
                <div className="flex items-baseline justify-between gap-2 text-xs">
                  <span className="truncate text-muted-foreground">{a.aspect.label}</span>
                  <span className="shrink-0 font-medium tabular-nums">{number.format(a.average ?? 0)}</span>
                </div>
                <div className="h-1.5 overflow-hidden rounded-full bg-border" aria-hidden="true">
                  <div className="h-full rounded-full bg-foreground" style={{ width: `${(((a.average ?? 0) / 5) * 100).toFixed(1)}%` }} />
                </div>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}

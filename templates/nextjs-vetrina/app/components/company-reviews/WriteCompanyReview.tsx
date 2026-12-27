"use client";

import { useCallback, useEffect, useRef, useState, useTransition } from "react";
import { useTranslations } from "next-intl";

import { Link } from "@/app/components/LocaleLink";
import { loadCompanyReviewForm } from "@skelet/storefront-next/company-reviews/actions";
import type { CompanyReviewFormView } from "@skelet/storefront-next/company-reviews/read";

import { CompanyReviewForm } from "./CompanyReviewForm";
import { useRefusalText } from "./refusal";

// "Write a review" under the company's rating, where the company is what the channel collects reviews about. The page
// it sits on is cached and the same for everyone, so who is asking is only known once they press: the form is asked
// for then, and the answer is the form (with their own review in it, if they have one), a way to sign in, or why not
//
// The sign-in link comes back to this page with the flag below, and the form opens by itself

export const WRITE_REVIEW_FLAG = "writeReview";
const SIGN_IN_REQUIRED = "COMPANY_REVIEW_SIGN_IN_REQUIRED";

// refusal is the backend's code for why not, or null when the form couldn't be fetched at all
type Answer = { form: CompanyReviewFormView } | { refusal: string | null; returnTo: string };

export function WriteCompanyReview({ locale }: { locale: string }) {
  const t = useTranslations("companyReviews.block");
  const refusalText = useRefusalText();
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [pending, startTransition] = useTransition();
  const anchor = useRef<HTMLDivElement>(null);

  const ask = useCallback(() => {
    startTransition(async () => {
      const form = await loadCompanyReviewForm(locale);
      if (form?.canWrite) {
        setAnswer({ form });
        return;
      }
      setAnswer({
        refusal: form ? (form.refusal ?? "") : null,
        returnTo: `${window.location.pathname}?${WRITE_REVIEW_FLAG}=1`,
      });
    });
  }, [locale]);

  // Back from signing in. The page is cached, so the query string is only knowable here, in the browser
  useEffect(() => {
    if (new URLSearchParams(window.location.search).get(WRITE_REVIEW_FLAG) !== "1") return;
    anchor.current?.scrollIntoView?.({ block: "center" });
    ask();
  }, [ask]);

  return (
    <div ref={anchor} className="mt-8 scroll-mt-28">
      {answer && "form" in answer ? (
        <div className="rounded-xl border border-border bg-card p-5">
          <CompanyReviewForm locale={locale} aspects={answer.form.aspects} existing={answer.form.existing ?? null} />
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-4">
          <button
            type="button"
            onClick={ask}
            disabled={pending}
            className="inline-flex h-11 items-center justify-center rounded-md bg-primary px-6 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {pending ? t("loading") : t("write")}
          </button>
          {answer && answer.refusal === SIGN_IN_REQUIRED ? (
            <Link href={`/account/login?returnTo=${encodeURIComponent(answer.returnTo)}`} className="text-sm font-medium underline underline-offset-4">
              {t("signIn")}
            </Link>
          ) : answer ? (
            <p role="status" className="text-sm text-muted-foreground">
              {answer.refusal === null ? t("unavailable") : refusalText(answer.refusal)}
            </p>
          ) : null}
        </div>
      )}
    </div>
  );
}

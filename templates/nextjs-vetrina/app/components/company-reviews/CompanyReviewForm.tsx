"use client";

import { useId, useState, useTransition, type FormEvent } from "react";
import { useTranslations } from "next-intl";
import { StarIcon } from "lucide-react";

import { characterCount, COMPANY_REVIEW_LIMITS, companyReviewIssue } from "@skelet/storefront-core/company-reviews/schemas";
import { submitCompanyReview } from "@skelet/storefront-next/company-reviews/actions";
import type { CompanyReviewAspect, CompanyReviewOrder, MyCompanyReview } from "@skelet/storefront-next/company-reviews/read";

import { ErrorReference } from "@/app/components/account/AccountUI";
import { CompanyReviewStars } from "./CompanyReviewStars";
import { useRefusalText } from "./refusal";

// The form a buyer rates the company on: the overall rating, one rating for each aspect the channel asks about, and
// a comment. It starts from the buyer's own review when they have one here, and says where that review stands.
// A refusal comes back as a code and is worded here, in the browser, so it reads in the page's language whichever
// locale the save happened to run in - and what the form can check itself it checks before sending, with the same codes

// What the buyer already said about the aspects the form still asks - a rating for a retired aspect stays on the
// review and is not asked again
function startingAspectRatings(review: MyCompanyReview | null, aspects: readonly CompanyReviewAspect[]): Record<string, number> {
  const asked = new Set(aspects.map((a) => a.id));
  const out: Record<string, number> = {};
  for (const r of review?.aspectRatings ?? []) {
    if (asked.has(r.aspect.id)) out[r.aspect.id] = r.rating;
  }
  return out;
}

export function CompanyReviewForm({
  locale,
  aspects,
  existing,
  order,
}: {
  // The locale of the page the form is on: it is stored as the review's language
  locale: string;
  aspects: readonly CompanyReviewAspect[];
  // The buyer's own review, when they have one. One that is not editable was written before the channel changed
  // what it collects reviews about: it is shown, and the form starts empty
  existing: MyCompanyReview | null;
  // The order under review, or the order a guest proves themselves with
  order?: CompanyReviewOrder;
}) {
  const t = useTranslations("companyReviews.form");
  const refusalText = useRefusalText();
  const commentId = useId();
  const editing = existing?.editable ? existing : null;
  const earlier = existing && !existing.editable ? existing : null;

  const [stored, setStored] = useState<MyCompanyReview | null>(editing);
  const [rating, setRating] = useState<number | undefined>(editing?.rating);
  const [aspectRatings, setAspectRatings] = useState<Record<string, number>>(() => startingAspectRatings(editing, aspects));
  const [comment, setComment] = useState(editing?.comment ?? "");
  const [code, setCode] = useState<string | null>(null);
  // The request id to quote, when the review could not be saved and the shopper did nothing wrong
  const [reference, setReference] = useState<string | undefined>(undefined);
  const [saved, setSaved] = useState(false);
  const [pending, startTransition] = useTransition();

  const characters = characterCount(comment.trim());
  const tooLong = characters > COMPANY_REVIEW_LIMITS.comment;

  function onSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const values = {
      ...(order?.orderId ? { orderId: order.orderId } : {}),
      ...(order?.guestEmail ? { guestEmail: order.guestEmail } : {}),
      rating,
      comment,
      aspectRatings: aspects.flatMap((a) => (aspectRatings[a.id] ? [{ aspectId: a.id, rating: aspectRatings[a.id]! }] : [])),
      locale,
    };
    setSaved(false);
    setReference(undefined);
    const issue = companyReviewIssue(values, aspects);
    if (issue) {
      setCode(issue);
      return;
    }
    setCode(null);
    startTransition(async () => {
      const res = await submitCompanyReview(values);
      if (res.ok) {
        setStored(res.review);
        setSaved(true);
      } else {
        setCode(res.code);
        setReference(res.ref);
      }
    });
  }

  const state = saved
    ? t("saved")
    : stored?.status === "PENDING"
      ? t("statePending")
      : stored?.status === "APPROVED"
        ? t("stateApproved")
        : stored?.status === "REJECTED"
          ? t("stateRejected")
          : null;

  return (
    <div className="grid gap-5">
      {earlier ? (
        <div className="rounded-lg border border-border p-4 text-sm" data-testid="earlier-review">
          <p className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t("earlierTitle")}</p>
          <p className="mt-2 flex flex-wrap items-center gap-2">
            <CompanyReviewStars value={earlier.rating} label={t("rated", { rating: earlier.rating })} />
            {earlier.orderNumber ? <span className="text-xs text-muted-foreground">{t("earlierOrder", { number: earlier.orderNumber })}</span> : null}
          </p>
          {earlier.comment ? (
            <p className="mt-2 whitespace-pre-wrap" lang={earlier.locale || undefined}>
              {earlier.comment}
            </p>
          ) : null}
          <p className="mt-2 text-xs text-muted-foreground">{t("earlierNote")}</p>
        </div>
      ) : null}

      {state ? (
        <p role="status" className="rounded-md border border-border bg-muted/40 px-3 py-2 text-sm">
          {state}
        </p>
      ) : null}
      {stored?.reply ? (
        <div className="rounded-md border-l-2 border-border pl-3 text-sm">
          <p className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t("reply")}</p>
          <p className="mt-1 whitespace-pre-wrap">{stored.reply}</p>
        </div>
      ) : null}

      <form onSubmit={onSubmit} noValidate className="grid gap-5">
        <StarsInput
          label={t("overall")}
          required
          requiredLabel={t("required")}
          value={rating}
          onChange={setRating}
          starLabel={(n) => t("stars", { count: n })}
        />

        {aspects.length > 0 ? (
          <fieldset className="grid gap-4 rounded-lg border border-border p-4">
            <legend className="px-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">{t("aspects")}</legend>
            {aspects.map((a) => (
              <StarsInput
                key={a.id}
                label={a.label}
                required={a.isRequired}
                requiredLabel={t("required")}
                value={aspectRatings[a.id]}
                onChange={(n) =>
                  setAspectRatings((prev) => {
                    const next = { ...prev };
                    if (n === undefined) delete next[a.id];
                    else next[a.id] = n;
                    return next;
                  })
                }
                starLabel={(n) => t("stars", { count: n })}
              />
            ))}
          </fieldset>
        ) : null}

        <div className="grid gap-2">
          <label htmlFor={commentId} className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            {t("comment")}
          </label>
          {/* No maxLength: a browser counts an emoji as two, the backend as one - the count below is the backend's */}
          <textarea
            id={commentId}
            value={comment}
            onChange={(e) => setComment(e.target.value)}
            rows={4}
            aria-invalid={tooLong ? true : undefined}
            aria-describedby={`${commentId}-count`}
            placeholder={t("commentPlaceholder")}
            className="rounded-md border border-border bg-transparent px-3 py-2 text-sm outline-none focus:border-ring"
          />
          <p id={`${commentId}-count`} className={`text-xs ${tooLong ? "text-red-600" : "text-muted-foreground"}`}>
            {t("characters", { count: characters, max: COMPANY_REVIEW_LIMITS.comment })}
          </p>
        </div>

        {code ? (
          <p role="alert" className="text-sm text-red-600">
            {refusalText(code)}
            <ErrorReference id={reference} />
          </p>
        ) : null}

        <div className="flex justify-end">
          <button
            type="submit"
            disabled={pending}
            className="inline-flex h-11 items-center justify-center rounded-md bg-primary px-6 text-sm font-medium text-primary-foreground transition-colors hover:bg-primary/90 disabled:cursor-not-allowed disabled:opacity-60"
          >
            {pending ? t("submitting") : stored ? t("update") : t("submit")}
          </button>
        </div>
      </form>
    </div>
  );
}

// Five stars to choose from, as a radio group: one is checked, the arrow keys are the browser's, and an optional
// rating is taken back by choosing it again
function StarsInput({
  label,
  required,
  requiredLabel,
  value,
  onChange,
  starLabel,
}: {
  label: string;
  required: boolean;
  requiredLabel: string;
  value: number | undefined;
  onChange: (next: number | undefined) => void;
  starLabel: (n: number) => string;
}) {
  return (
    <div role="radiogroup" aria-label={label} aria-required={required || undefined} className="grid gap-1">
      <span className="text-sm font-medium">
        {label}
        {required ? (
          <>
            {" "}
            <span className="text-red-500" aria-hidden="true">
              *
            </span>
            <span className="sr-only">({requiredLabel})</span>
          </>
        ) : null}
      </span>
      <span className="flex items-center gap-1">
        {[1, 2, 3, 4, 5].map((n) => (
          <button
            key={n}
            type="button"
            role="radio"
            aria-checked={value === n}
            aria-label={starLabel(n)}
            onClick={() => onChange(!required && value === n ? undefined : n)}
            className={`flex h-9 w-9 items-center justify-center rounded transition ${
              value != null && value >= n ? "text-amber-500" : "text-border hover:text-muted-foreground"
            }`}
          >
            <StarIcon className="h-6 w-6 fill-current" strokeWidth={0} aria-hidden="true" />
          </button>
        ))}
      </span>
    </div>
  );
}

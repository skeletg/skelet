import { z } from "zod";

// What the backend takes (internal/companyreview): a rating from 1 to 5 overall and for each aspect, and a comment
// of up to 5000 characters - characters, not bytes and not UTF-16 units, so an emoji or a Cyrillic letter counts once
// here as it does there. Each rule's message is the code the backend refuses with, so the form words a mistake
// caught in the browser exactly as it words the server's refusal
export const COMPANY_REVIEW_LIMITS = { comment: 5000, ratingMin: 1, ratingMax: 5 } as const;

export function characterCount(text: string): number {
  let n = 0;
  for (const _ of text) n++;
  return n;
}

const rating = z
  .number({ error: "COMPANY_REVIEW_RATING_REQUIRED" })
  .int("COMPANY_REVIEW_RATING_REQUIRED")
  .min(COMPANY_REVIEW_LIMITS.ratingMin, "COMPANY_REVIEW_RATING_REQUIRED")
  .max(COMPANY_REVIEW_LIMITS.ratingMax, "COMPANY_REVIEW_RATING_REQUIRED");

export type CompanyReviewAspectRule = { id: string; isRequired: boolean };

// `aspects` is what the form asks, when the caller knows it: the browser does, and checks the required ones before
// sending; the server action doesn't, and leaves them to the backend
export function companyReviewSchema(aspects?: readonly CompanyReviewAspectRule[]) {
  return z
    .object({
      // The order under review, or the order a guest proves - absent for a signed-in customer reviewing the company
      orderId: z.string().trim().min(1).optional(),
      guestEmail: z.string().trim().min(1).optional(),
      rating,
      comment: z
        .string()
        .trim()
        .refine((v) => characterCount(v) <= COMPANY_REVIEW_LIMITS.comment, "COMPANY_REVIEW_FIELD_TOO_LONG")
        .default(""),
      aspectRatings: z.array(z.object({ aspectId: z.string().min(1, "COMPANY_REVIEW_UNKNOWN_ASPECT"), rating })).default([]),
      // The locale of the page the form is on - it is stored as the review's language
      locale: z.string().trim().min(1, "COMPANY_REVIEW_FAILED"),
    })
    .superRefine((v, ctx) => {
      if (!aspects) return;
      const rated = new Set(v.aspectRatings.map((r) => r.aspectId));
      for (const id of rated) {
        if (!aspects.some((a) => a.id === id)) {
          ctx.addIssue({ code: "custom", path: ["aspectRatings", id], message: "COMPANY_REVIEW_UNKNOWN_ASPECT" });
        }
      }
      for (const a of aspects) {
        if (a.isRequired && !rated.has(a.id)) {
          ctx.addIssue({ code: "custom", path: ["aspectRatings", a.id], message: "COMPANY_REVIEW_ASPECT_REQUIRED" });
        }
      }
    });
}

export type CompanyReviewValues = z.input<ReturnType<typeof companyReviewSchema>>;

// The first thing wrong with what the form holds, as the code it would be refused with - null when it can be sent
export function companyReviewIssue(values: unknown, aspects?: readonly CompanyReviewAspectRule[]): string | null {
  const res = companyReviewSchema(aspects).safeParse(values);
  return res.success ? null : (res.error.issues[0]?.message ?? "COMPANY_REVIEW_FAILED");
}

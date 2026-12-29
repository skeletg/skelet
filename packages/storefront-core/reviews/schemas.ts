import { z } from "zod";

import { optionalText, requiredText } from "../forms/schema";

// The most characters the backend takes for each field (internal/review/domain.go), which counts characters, not
// bytes - so Cyrillic or CJK text gets the same room as Latin. A browser counts an emoji as two, so the form is at
// most a little stricter than the server, never looser
export const REVIEW_LIMITS = {
  title: 200,
  body: 5000,
  guestName: 120,
  guestEmail: 254,
  answerText: 2000,
  // Photos and videos on one review (the backend's REVIEW_TOO_MANY_FILES), each file counted once
  mediaFiles: 10,
} as const;

// The files a review names, as the form posts them: asset ids with commas between. The backend counts an id once
// however often it is named, and so does this
export function reviewMediaIds(posted: string | null | undefined): string[] {
  return [...new Set((posted ?? "").split(",").map((id) => id.trim()).filter(Boolean))];
}

// Per-question answers post as answer.<questionId>.{inputType,rating,bool,text}, which Conform reads as a nested
// object. They stay strings here - the action turns them into the canonical GraphQL leaf, and required questions are
// the backend's to enforce
const answer = z.object({
  inputType: z.string(),
  rating: z.string().optional(),
  bool: z.string().optional(),
  text: z.string().max(REVIEW_LIMITS.answerText, "tooLong").optional(),
});

// A guest has to give a display name; a signed-in customer is named by their account
export function reviewSchema({ guest }: { guest: boolean }) {
  return z.object({
    productId: requiredText(),
    title: optionalText(REVIEW_LIMITS.title),
    body: optionalText(REVIEW_LIMITS.body),
    guestName: guest
      ? requiredText().max(REVIEW_LIMITS.guestName, "tooLong")
      : optionalText(REVIEW_LIMITS.guestName),
    guestEmail: z.email({ error: "email" }).max(REVIEW_LIMITS.guestEmail, "tooLong").optional(),
    mediaAssetIds: optionalText().refine(
      (posted) => reviewMediaIds(posted).length <= REVIEW_LIMITS.mediaFiles,
      "reviewTooManyFiles",
    ),
    answer: z.record(z.string(), answer).optional(),
  });
}

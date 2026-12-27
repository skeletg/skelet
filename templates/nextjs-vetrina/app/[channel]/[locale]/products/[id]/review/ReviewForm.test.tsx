import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { parseForm, type FormResult } from "@skelet/storefront-core/forms/schema";
import { REVIEW_LIMITS, reviewSchema } from "@skelet/storefront-core/reviews/schemas";
import type { OwnReview, ReviewQuestionWire } from "@skelet/storefront-next/reviews/read";
import { renderInGerman, renderWithIntl } from "@/app/test/render";

// The real schema, answering as the backend does when a required question was skipped: by its code's key
const submitted: FormData[] = [];
const submitReviewAction = vi.fn(async (_prev: FormResult | undefined, formData: FormData): Promise<FormResult> => {
  submitted.push(formData);
  const submission = parseForm(formData, reviewSchema({ guest: false }));
  if (submission.status !== "success") return submission.reply();
  return submission.reply({ formErrors: ["reviewAnswerRequired"] });
});
vi.mock("@skelet/storefront-next/reviews/actions", () => ({
  submitReviewAction: (prev: FormResult | undefined, fd: FormData) => submitReviewAction(prev, fd),
  requestReviewMediaUploadAction: vi.fn(),
}));

const { ReviewForm } = await import("./ReviewForm");

const question = (over: Partial<ReviewQuestionWire>): ReviewQuestionWire => ({
  id: "q-rating",
  slug: "fit",
  inputType: "RATING_1_5",
  isRequired: true,
  allowComment: true,
  sortOrder: 0,
  label: "How does it fit?",
  helpText: "",
  ...over,
});
const questions = [question({}), question({ id: "q-bool", slug: "again", inputType: "YES_NO", isRequired: false, allowComment: false, label: "Buy again?" })];

const mine: OwnReview = {
  status: "APPROVED",
  mediaAssetIds: ["asset-1"],
  review: {
    id: "r1",
    authorName: "Ana P.",
    isGuest: false,
    locale: "en",
    isVerifiedPurchase: true,
    title: "Great tee",
    body: "Soft and fits well",
    submittedAt: "2026-01-01T00:00:00Z",
    overallRating: 4,
    helpfulCount: 0,
    notHelpfulCount: 0,
    myVote: 0,
    merchantReply: "",
    merchantReplyAt: null,
    answers: [
      { question: questions[0]!, rating: 4, boolValue: null, text: "True to size" },
      { question: questions[1]!, rating: null, boolValue: true, text: "" },
    ],
    media: [{ id: "m1", url: "/media/photo.jpg", mimeType: "image/jpeg", width: null, height: null }],
  },
};

beforeEach(() => {
  submitted.length = 0;
  submitReviewAction.mockClear();
});

describe("ReviewForm", () => {
  // Submitting replaces the whole review, so an edit that opened blank dropped every answer and photo not re-entered
  it("opens an edit with what the customer already wrote, answers and files included", async () => {
    const user = userEvent.setup();
    renderWithIntl(<ReviewForm productId="p1" questions={questions} isGuest={false} initial={mine} />);
    expect(screen.getByLabelText("Title (optional)")).toHaveValue("Great tee");
    expect(screen.getByLabelText("Your review")).toHaveValue("Soft and fits well");
    expect(screen.getByDisplayValue("True to size")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "Attached file" })).toHaveAttribute("src", "/media/photo.jpg");

    await user.click(screen.getByRole("button", { name: "Update review" }));
    expect(submitted).toHaveLength(1);
    const sent = submitted[0]!;
    expect(sent.get("productId")).toBe("p1");
    expect(sent.get("answer.q-rating.rating")).toBe("4");
    expect(sent.get("answer.q-rating.text")).toBe("True to size");
    expect(sent.get("answer.q-bool.bool")).toBe("true");
    // the photo that was there stays attached unless the customer removes it
    expect(sent.get("mediaAssetIds")).toBe("asset-1");
  });

  it("drops a file the customer removes from the edit", async () => {
    const user = userEvent.setup();
    renderWithIntl(<ReviewForm productId="p1" questions={questions} isGuest={false} initial={mine} />);
    await user.click(screen.getByRole("button", { name: "Remove this file" }));
    await user.click(screen.getByRole("button", { name: "Update review" }));
    expect(submitted[0]!.get("mediaAssetIds")).toBe("");
  });

  // The backend's refusal arrives as its code's key, and is said in the page's language - not as English text
  it("says the backend's refusal in German on a German page", async () => {
    const user = userEvent.setup();
    renderInGerman(<ReviewForm productId="p1" questions={[]} isGuest={false} />);
    await user.click(screen.getByRole("button", { name: "Bewertung senden" }));
    expect(await screen.findByText("Beantworten Sie alle Pflichtfragen.")).toBeInTheDocument();
  });

  // The boxes take what the backend takes - the old 140 and 80 cut a title and a name the backend would have accepted
  it("caps each field where the backend does", () => {
    renderWithIntl(<ReviewForm productId="p1" questions={[question({ inputType: "FREE_TEXT" })]} isGuest />);
    expect(screen.getByLabelText("Title (optional)")).toHaveAttribute("maxlength", String(REVIEW_LIMITS.title));
    expect(screen.getByLabelText("Your review")).toHaveAttribute("maxlength", String(REVIEW_LIMITS.body));
    expect(screen.getByLabelText(/Display name/)).toHaveAttribute("maxlength", String(REVIEW_LIMITS.guestName));
    expect(screen.getByPlaceholderText("Your answer")).toHaveAttribute("maxlength", String(REVIEW_LIMITS.answerText));
  });
});

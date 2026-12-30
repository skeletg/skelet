import { screen, waitFor } from "@testing-library/react";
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
// Every upload is allowed, and answers with an id made from the file's name
const requestReviewMediaUploadAction = vi.fn(async (input: { filename: string }) => ({
  ok: true as const,
  assetId: `asset-${input.filename}`,
  uploadUrl: `https://store.test/put/${input.filename}`,
  expiresAt: "2026-12-29T12:00:00Z",
}));
vi.mock("@skelet/storefront-next/reviews/actions", () => ({
  submitReviewAction: (prev: FormResult | undefined, fd: FormData) => submitReviewAction(prev, fd),
  requestReviewMediaUploadAction: (input: { filename: string }) => requestReviewMediaUploadAction(input),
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

const photos = (count: number, from = 1) =>
  Array.from({ length: count }, (_, i) => new File(["x"], `photo-${from + i}.jpg`, { type: "image/jpeg" }));

beforeEach(() => {
  submitted.length = 0;
  submitReviewAction.mockClear();
  requestReviewMediaUploadAction.mockClear();
  vi.stubGlobal("fetch", vi.fn(async () => new Response(null, { status: 200 })));
  URL.createObjectURL = vi.fn((file: Blob) => `blob:${(file as File).name}`);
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

  // The backend refuses a review that names an eleventh file. Nothing in the form said so, and every file picked was
  // uploaded before the submission failed
  it("takes ten files, uploads no eleventh, and names what it left out", async () => {
    const user = userEvent.setup();
    renderWithIntl(<ReviewForm productId="p1" questions={[]} isGuest={false} />);
    const picker = screen.getByLabelText("Photos & videos (optional)");
    expect(picker).toHaveAccessibleDescription(`Up to ${REVIEW_LIMITS.mediaFiles} photos or videos.`);

    await user.upload(picker, photos(REVIEW_LIMITS.mediaFiles + 2));
    await waitFor(() => expect(screen.getAllByRole("img")).toHaveLength(REVIEW_LIMITS.mediaFiles));
    expect(requestReviewMediaUploadAction).toHaveBeenCalledTimes(REVIEW_LIMITS.mediaFiles);
    expect(screen.getByRole("alert")).toHaveTextContent("A review takes up to 10 files. Not added: photo-11.jpg, photo-12.jpg");
    expect(picker).toBeDisabled();
    expect(picker).toHaveAccessibleDescription("A review takes 10 files, and this one has them. Remove one to add another.");

    // Removing one makes room for one, and the note about the last pick goes with it
    await user.click(screen.getByRole("button", { name: "Remove photo-1.jpg" }));
    expect(picker).toBeEnabled();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    await user.upload(picker, photos(2, 20));
    await waitFor(() => expect(screen.getAllByRole("img")).toHaveLength(REVIEW_LIMITS.mediaFiles));
    expect(screen.getByRole("alert")).toHaveTextContent("Not added: photo-21.jpg");

    await user.click(screen.getByRole("button", { name: "Submit review" }));
    expect(String(submitted[0]!.get("mediaAssetIds")).split(",")).toHaveLength(REVIEW_LIMITS.mediaFiles);
  });

  // The files an edit opens with count: a review that already has nine takes one more
  it("counts the files a review already has", async () => {
    const user = userEvent.setup();
    const nine = Array.from({ length: 9 }, (_, i) => ({ id: `m${i}`, url: `/media/${i}.jpg`, mimeType: "image/jpeg", width: null, height: null }));
    const edited: OwnReview = { ...mine, mediaAssetIds: nine.map((m) => `asset-${m.id}`), review: { ...mine.review, media: nine } };
    renderWithIntl(<ReviewForm productId="p1" questions={questions} isGuest={false} initial={edited} />);
    await user.upload(screen.getByLabelText("Photos & videos (optional)"), photos(2));
    await waitFor(() => expect(screen.getAllByRole("img")).toHaveLength(REVIEW_LIMITS.mediaFiles));
    expect(requestReviewMediaUploadAction).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("alert")).toHaveTextContent("Not added: photo-2.jpg");
  });

  // A file that failed to upload is not attached, so it takes no place
  it("gives a failed upload's place to the next file", async () => {
    const user = userEvent.setup();
    requestReviewMediaUploadAction.mockResolvedValueOnce({ ok: false, error: "fileTypeNotAllowed" } as never);
    renderWithIntl(<ReviewForm productId="p1" questions={[]} isGuest={false} />);
    const picker = screen.getByLabelText("Photos & videos (optional)");
    await user.upload(picker, photos(REVIEW_LIMITS.mediaFiles));
    expect(await screen.findByText("That type of file isn't accepted here.")).toBeInTheDocument();
    await waitFor(() => expect(screen.getAllByRole("img")).toHaveLength(REVIEW_LIMITS.mediaFiles - 1));
    expect(picker).toBeEnabled();
  });

  // The store's file endpoint says why it refused a signed upload; object storage answers in XML, which is no sentence to show
  it("says why the store refused an upload, and falls back to the status when it cannot tell", async () => {
    const user = userEvent.setup();
    const refused = { error: { code: "FORBIDDEN", class: "FORBIDDEN", message: "that upload link is invalid or has expired", request_id: "req-1" } };
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce(new Response(JSON.stringify(refused), { status: 403, headers: { "content-type": "application/json" } }))
        .mockResolvedValueOnce(new Response("<Error><Code>AccessDenied</Code></Error>", { status: 403, headers: { "content-type": "application/xml" } })),
    );
    renderWithIntl(<ReviewForm productId="p1" questions={[]} isGuest={false} />);
    await user.upload(screen.getByLabelText("Photos & videos (optional)"), photos(2));
    expect(await screen.findByText("that upload link is invalid or has expired")).toBeInTheDocument();
    expect(await screen.findByText("Upload failed (HTTP 403)")).toBeInTheDocument();
  });

  it("says the limit in German on a German page", async () => {
    const user = userEvent.setup();
    renderInGerman(<ReviewForm productId="p1" questions={[]} isGuest={false} />);
    const picker = screen.getByLabelText("Fotos & Videos (optional)");
    expect(picker).toHaveAccessibleDescription("Bis zu 10 Fotos oder Videos.");
    await user.upload(picker, photos(REVIEW_LIMITS.mediaFiles + 1));
    expect(await screen.findByRole("alert")).toHaveTextContent("Eine Bewertung nimmt bis zu 10 Dateien auf. Nicht hinzugefügt: photo-11.jpg");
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

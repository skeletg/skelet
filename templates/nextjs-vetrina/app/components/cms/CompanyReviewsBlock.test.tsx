import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider, createTranslator } from "next-intl";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import de from "@/messages/de.json";
import en from "@/messages/en.json";
import type { CompanyReviewFormView, CompanyReviewItem, CompanyReviewSummary, CompanyReviewsPage } from "@skelet/storefront-next/company-reviews/read";

// What these pin: the block shows the channel's rating the way the page's language writes it, nothing while company
// reviews are off and no rating while there is no approved review; lists reviews a page at a time and marks one written
// in another language; and offers "write a review" only where the company is the subject - the form, a way to sign in
// that comes back to it, or why not

const state = vi.hoisted(() => ({ locale: "en" }));
const read = vi.hoisted(() => ({ summary: vi.fn(), reviews: vi.fn() }));
const actions = vi.hoisted(() => ({ page: vi.fn(), form: vi.fn(), submit: vi.fn() }));

vi.mock("@skelet/storefront-next/company-reviews/read", async () => {
  const core = await vi.importActual<typeof import("@skelet/storefront-core/company-reviews/read")>("@skelet/storefront-core/company-reviews/read");
  return { companyReviewPageSize: core.companyReviewPageSize, getCompanyReviewSummary: read.summary, getCompanyReviews: read.reviews };
});
vi.mock("@skelet/storefront-next/company-reviews/actions", () => ({
  loadCompanyReviewsPage: actions.page,
  loadCompanyReviewForm: actions.form,
  submitCompanyReview: actions.submit,
}));
vi.mock("next-intl/server", () => ({
  getLocale: async () => state.locale,
  getTranslations: async ({ locale, namespace }: { locale: string; namespace: string }) =>
    createTranslator({ locale, messages: locale === "de" ? { ...en, ...de } : en, namespace: namespace as never }),
}));
vi.mock("@/app/components/LocaleLink", () => ({
  Link: ({ href, children, ...props }: React.ComponentProps<"a">) => <a href={href} {...props}>{children}</a>,
}));

const { CompanyReviewsBlock } = await import("./CompanyReviewsBlock");

const summary = (over: Partial<CompanyReviewSummary> = {}): CompanyReviewSummary => ({
  enabled: true,
  subject: "ORDER",
  count: 8,
  average: 3.5,
  distribution: [1, 1, 1, 3, 2],
  aspects: [
    { aspect: { id: "a1", label: "Delivery", isRequired: true }, average: 5, count: 3 },
    { aspect: { id: "a2", label: "Support", isRequired: false }, average: 3, count: 3 },
    // Active, and nobody has rated it yet
    { aspect: { id: "a3", label: "Packaging", isRequired: false }, average: null, count: 0 },
  ],
  ...over,
});

const review = (over: Partial<CompanyReviewItem> = {}): CompanyReviewItem => ({
  id: "r1",
  rating: 4,
  comment: "Arrived a day early",
  locale: "en",
  authorName: "Mila J.",
  verifiedBuyer: true,
  aspectRatings: [{ rating: 5, aspect: { id: "a1", label: "Delivery" } }],
  reply: null,
  repliedAt: null,
  submittedAt: "2026-03-04T10:00:00Z",
  ...over,
});

const pageOf = (items: CompanyReviewItem[], total = items.length): CompanyReviewsPage => ({ items, total });

const form = (over: Partial<CompanyReviewFormView> = {}): CompanyReviewFormView => ({
  canWrite: true,
  refusal: null,
  subject: "COMPANY",
  aspects: [{ id: "a1", label: "Delivery", isRequired: true }],
  existing: null,
  ...over,
});

// The block as a page would hold it: rendered on the server in the request's locale, hydrated under that locale's messages
async function show(props: Record<string, unknown> = {}) {
  const el = await CompanyReviewsBlock({ block: { id: "b1", type: "company_reviews", props } });
  const messages = state.locale === "de" ? ({ ...en, ...de } as typeof en) : en;
  return render(<>{el}</>, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <NextIntlClientProvider locale={state.locale} messages={messages}>
        {children}
      </NextIntlClientProvider>
    ),
  });
}

beforeEach(() => {
  state.locale = "en";
  for (const fn of [read.summary, read.reviews, actions.page, actions.form, actions.submit]) fn.mockReset();
  read.summary.mockResolvedValue(summary());
  read.reviews.mockResolvedValue(pageOf([review()]));
  window.history.replaceState({}, "", "/about-us");
});

describe("CompanyReviewsBlock", () => {
  it.each([
    ["the channel collects no company reviews", summary({ enabled: false })],
    ["the backend couldn't say", null],
  ])("renders nothing when %s", async (_why, answer) => {
    read.summary.mockResolvedValue(answer);
    const { container } = await show({ heading: "What our customers say" });
    expect(container.innerHTML).toBe("");
    expect(read.reviews).not.toHaveBeenCalled();
  });

  it("shows the average, the count, each star's count and each rated aspect's average", async () => {
    await show({ heading: "What our customers say" });
    expect(screen.getByRole("heading", { name: "What our customers say" })).toBeDefined();
    expect(screen.getByTestId("company-rating").textContent).toBe("3.5/ 5");
    expect(screen.getByText("8 reviews")).toBeDefined();
    expect(screen.getByRole("img", { name: "Rated 3.5 out of 5" })).toBeDefined();
    expect(screen.getAllByTestId("star-count").map((el) => el.getAttribute("aria-label"))).toEqual([
      "5 stars: 2",
      "4 stars: 3",
      "3 stars: 1",
      "2 stars: 1",
      "1 star: 1",
    ]);
    expect(screen.getAllByTestId("aspect-average").map((el) => el.textContent)).toEqual(["Delivery5.0", "Support3.0"]);
  });

  it("writes the numbers and the wording the way the page's language does", async () => {
    state.locale = "de";
    read.reviews.mockResolvedValue(pageOf([review({ id: "r1", locale: "en" }), review({ id: "r2", locale: "de", comment: "Schnell geliefert" })]));
    await show();
    expect(read.summary).toHaveBeenCalledWith("de");
    expect(screen.getByTestId("company-rating").textContent).toBe("3,5/ 5");
    expect(screen.getByText("8 Bewertungen")).toBeDefined();
    expect(screen.getAllByTestId("aspect-average")[0]!.textContent).toBe("Delivery5,0");

    // The English review on the German page keeps its words, says its language, and carries it for the browser
    const [english, german] = screen.getAllByRole("article");
    expect(within(english!).getByTestId("written-in").textContent).toBe("Verfasst auf Englisch");
    expect(within(english!).getByText("Arrived a day early").getAttribute("lang")).toBe("en");
    expect(within(german!).queryByTestId("written-in")).toBeNull();
    expect(within(german!).getByText("Schnell geliefert").getAttribute("lang")).toBeNull();
    expect(within(german!).getByText("Verifizierter Käufer")).toBeDefined();
  });

  it("shows no rating while there is no approved review, and still offers to write one where the company is the subject", async () => {
    read.summary.mockResolvedValue(summary({ subject: "COMPANY", count: 0, average: null, distribution: [0, 0, 0, 0, 0], aspects: [] }));
    read.reviews.mockResolvedValue(pageOf([]));
    await show();
    expect(screen.queryByTestId("company-rating")).toBeNull();
    expect(screen.queryByRole("img")).toBeNull();
    expect(screen.getByText("No reviews yet.")).toBeDefined();
    expect(screen.getByRole("button", { name: "Write a review" })).toBeDefined();
  });

  it("lists each review with its rating, aspect ratings, comment, author, date and reply", async () => {
    read.reviews.mockResolvedValue(pageOf([review({ reply: "Thank you, Mila!", repliedAt: "2026-03-05T09:00:00Z" }), review({ id: "r2", authorName: "", verifiedBuyer: false, comment: "", aspectRatings: [] })]));
    await show();
    const [first, second] = screen.getAllByRole("article");
    expect(within(first!).getByText("Mila J.")).toBeDefined();
    expect(within(first!).getByText("Verified buyer")).toBeDefined();
    expect(within(first!).getByRole("img", { name: "Rated 4 out of 5" })).toBeDefined();
    expect(within(first!).getByTestId("aspect-rating").textContent).toBe("Delivery 5 / 5");
    expect(within(first!).getByText("Arrived a day early")).toBeDefined();
    expect(within(first!).getByText("March 4, 2026")).toBeDefined();
    expect(within(first!).getByText("Reply from the store")).toBeDefined();
    expect(within(first!).getByText("Thank you, Mila!")).toBeDefined();
    expect(within(first!).getByText("March 5, 2026")).toBeDefined();
    // A review with no name on it, no order behind it and nothing said
    expect(within(second!).getByText("Customer")).toBeDefined();
    expect(within(second!).queryByText("Verified buyer")).toBeNull();
    expect(within(second!).queryByTestId("aspect-rating")).toBeNull();
    expect(within(second!).queryByTestId("written-in")).toBeNull();
  });

  it("asks for the page size the block was given, within its limits", async () => {
    await show({ pageSize: 3 });
    expect(read.reviews).toHaveBeenLastCalledWith("en", { limit: 3 });
    await show({ pageSize: 99 });
    expect(read.reviews).toHaveBeenLastCalledWith("en", { limit: 20 });
    await show({});
    expect(read.reviews).toHaveBeenLastCalledWith("en", { limit: 5 });
  });

  it("shows the rating alone when the block is set to", async () => {
    await show({ show: "summary" });
    expect(screen.getByTestId("company-rating")).toBeDefined();
    expect(read.reviews).not.toHaveBeenCalled();
    expect(screen.queryByRole("article")).toBeNull();
  });

  it("shows more a page at a time, never the same review twice, until all are shown", async () => {
    const user = userEvent.setup();
    read.reviews.mockResolvedValue(pageOf([review({ id: "r1" }), review({ id: "r2" })], 4));
    // One was approved in between, so the next page starts with a review already on screen
    actions.page.mockResolvedValueOnce(pageOf([review({ id: "r2" }), review({ id: "r3" })], 5));
    actions.page.mockResolvedValueOnce(pageOf([review({ id: "r4" }), review({ id: "r5" })], 5));
    await show({ pageSize: 2 });
    expect(screen.getAllByRole("article")).toHaveLength(2);

    await user.click(screen.getByRole("button", { name: "Show more reviews" }));
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(3));
    expect(actions.page).toHaveBeenLastCalledWith("en", 2, 2);

    await user.click(screen.getByRole("button", { name: "Show more reviews" }));
    await waitFor(() => expect(screen.getAllByRole("article")).toHaveLength(5));
    expect(actions.page).toHaveBeenLastCalledWith("en", 3, 2);
    expect(screen.queryByRole("button", { name: "Show more reviews" })).toBeNull();
  });

  it("keeps what is listed when the next page can't be loaded", async () => {
    const user = userEvent.setup();
    read.reviews.mockResolvedValue(pageOf([review()], 3));
    actions.page.mockResolvedValue(null);
    await show();
    await user.click(screen.getByRole("button", { name: "Show more reviews" }));
    await waitFor(() => expect(actions.page).toHaveBeenCalled());
    expect(screen.getAllByRole("article")).toHaveLength(1);
    expect(screen.getByRole("button", { name: "Show more reviews" })).toBeDefined();
  });

  it("offers no review to write where orders are the subject", async () => {
    await show();
    expect(screen.queryByRole("button", { name: "Write a review" })).toBeNull();
    expect(actions.form).not.toHaveBeenCalled();
  });

  describe("where the company is the subject", () => {
    beforeEach(() => read.summary.mockResolvedValue(summary({ subject: "COMPANY" })));

    it("asks for the form only when pressed, and shows it with the customer's own review in it", async () => {
      const user = userEvent.setup();
      const existing = { id: "m1", subject: "COMPANY" as const, status: "APPROVED" as const, editable: true, rating: 5, comment: "Always on time", locale: "en", aspectRatings: [], orderNumber: null, reply: null, submittedAt: "2026-01-01T00:00:00Z" };
      actions.form.mockResolvedValue(form({ existing }));
      await show();
      expect(actions.form).not.toHaveBeenCalled();

      await user.click(screen.getByRole("button", { name: "Write a review" }));
      expect(await screen.findByRole("radiogroup", { name: "Overall rating" })).toBeDefined();
      expect(actions.form).toHaveBeenCalledWith("en");
      expect((screen.getByLabelText("Your comment") as HTMLTextAreaElement).value).toBe("Always on time");
      expect(screen.getByRole("button", { name: "Update review" })).toBeDefined();
      expect(screen.queryByRole("button", { name: "Write a review" })).toBeNull();
    });

    it("offers a signed-out visitor sign-in that comes back to the form", async () => {
      const user = userEvent.setup();
      window.history.replaceState({}, "", "/de/ueber-uns");
      actions.form.mockResolvedValue(form({ canWrite: false, refusal: "COMPANY_REVIEW_SIGN_IN_REQUIRED", aspects: [] }));
      await show();
      await user.click(screen.getByRole("button", { name: "Write a review" }));
      const link = await screen.findByRole("link", { name: "Sign in to write a review" });
      expect(link.getAttribute("href")).toBe(`/account/login?returnTo=${encodeURIComponent("/de/ueber-uns?writeReview=1")}`);
      expect(screen.queryByRole("radiogroup")).toBeNull();
    });

    it("opens the form by itself for a visitor back from signing in", async () => {
      window.history.replaceState({}, "", "/about-us?writeReview=1");
      actions.form.mockResolvedValue(form());
      await show();
      expect(await screen.findByRole("radiogroup", { name: "Overall rating" })).toBeDefined();
      expect(actions.form).toHaveBeenCalledTimes(1);
    });

    it("tells a customer who has to buy first, in the page's language", async () => {
      const user = userEvent.setup();
      state.locale = "de";
      actions.form.mockResolvedValue(form({ canWrite: false, refusal: "COMPANY_REVIEW_PURCHASE_REQUIRED", aspects: [] }));
      await show();
      await user.click(screen.getByRole("button", { name: "Bewertung schreiben" }));
      expect((await screen.findByRole("status")).textContent).toBe("Sie können eine Bewertung schreiben, sobald eine Ihrer Bestellungen geliefert wurde.");
      expect(screen.queryByRole("link")).toBeNull();
    });

    it("says it couldn't when the form can't be fetched", async () => {
      const user = userEvent.setup();
      actions.form.mockResolvedValue(null);
      await show();
      await user.click(screen.getByRole("button", { name: "Write a review" }));
      expect((await screen.findByRole("status")).textContent).toBe("We couldn't open the form just now. Please try again.");
      // Still there to press again
      expect(screen.getByRole("button", { name: "Write a review" })).toBeDefined();
    });
  });
});

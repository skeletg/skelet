import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { ReviewListItem, ReviewsView } from "@skelet/storefront-next/reviews/read";
import { renderInGerman, renderWithIntl } from "@/app/test/render";

vi.mock("@/app/components/LocaleLink", () => ({
  Link: ({ href, children, ...props }: React.ComponentProps<"a">) => <a href={href} {...props}>{children}</a>,
}));
vi.mock("@skelet/storefront-next/customer/client", () => ({ useCustomerIdentity: () => ({ identity: null }) }));
vi.mock("@skelet/storefront-next/reviews/actions", () => ({ voteReviewAction: vi.fn() }));
const loadReviewsPage = vi.fn();
vi.mock("@skelet/storefront-next/reviews/actions-client", () => ({
  loadReviewsPage: (...args: unknown[]) => loadReviewsPage(...args),
  loadMyReviewState: vi.fn(async () => ({ eligibility: null, votes: {} })),
}));

const { ReviewsSection } = await import("./ReviewsSection");

const review = (over: Partial<ReviewListItem>): ReviewListItem => ({
  id: "r1",
  authorName: "Ana P.",
  isGuest: false,
  locale: "en",
  isVerifiedPurchase: false,
  title: "Great",
  body: "Fits well",
  submittedAt: "2026-01-01T00:00:00Z",
  overallRating: 4.5,
  helpfulCount: 0,
  notHelpfulCount: 0,
  myVote: 0,
  merchantReply: "",
  merchantReplyAt: null,
  answers: [],
  media: [],
  ...over,
});

const view = (items: ReviewListItem[], total = items.length, over: Partial<ReviewsView> = {}): ReviewsView => ({
  reviewQuestions: [],
  reviewSummary: null,
  reviewAggregates: {
    count: total,
    overallAverage: 4.5,
    distribution: [0, 0, 0, 1, 1],
    perQuestion: [],
    votingPolicy: { requireAuthentication: true },
  },
  customerCanReview: { canReview: true, reason: null, existingReviewId: null },
  reviewPage: { total, items },
  ...over,
});

beforeEach(() => {
  loadReviewsPage.mockReset();
});

describe("ReviewsSection", () => {
  // The count, the decimal comma, the stars' spoken label and the nameless author were English on every locale
  it("says everything it prints in the page's language", () => {
    renderInGerman(
      <ReviewsSection
        productId="p1"
        basePath="/tee"
        searchParams={{}}
        reviewsData={view([
          review({ id: "named" }),
          review({ id: "customer", authorName: null, title: "Ohne Namen" }),
          review({ id: "guest", authorName: null, isGuest: true, title: "Als Gast" }),
        ])}
      />,
    );
    expect(screen.getAllByText("3 Bewertungen").length).toBeGreaterThan(0);
    expect(screen.getAllByText("4,5").length).toBeGreaterThan(0);
    expect(screen.getAllByRole("img", { name: "4,5 von 5 Sternen" }).length).toBeGreaterThan(0);
    expect(within(screen.getByText("Ohne Namen").closest("article")!).getByText("Kunde")).toBeInTheDocument();
    expect(within(screen.getByText("Als Gast").closest("article")!).getByText("Gast")).toBeInTheDocument();
    expect(screen.queryByText("Customer")).toBeNull();
  });

  it("counts one review as one", () => {
    renderWithIntl(<ReviewsSection productId="p1" basePath="/tee" searchParams={{}} reviewsData={view([review({})])} />);
    expect(screen.getAllByText("1 review").length).toBeGreaterThan(0);
  });

  // A German review on an English page is still German - marked so a screen reader and a translator know
  it("marks a review written in another language than the page's", () => {
    renderWithIntl(
      <ReviewsSection
        productId="p1"
        basePath="/tee"
        searchParams={{}}
        reviewsData={view([review({ id: "de", locale: "de", title: "Sehr gut", body: "Passt" }), review({ id: "en", title: "Great" })])}
      />,
    );
    expect(screen.getByText("Sehr gut")).toHaveAttribute("lang", "de");
    expect(screen.getByText("Passt")).toHaveAttribute("lang", "de");
    expect(screen.getByText("Great")).not.toHaveAttribute("lang");
  });

  // The sort is the server's, over every review - sorting the loaded page only reordered the newest few
  it("asks the server for another order and for the pages after the first", async () => {
    const user = userEvent.setup();
    loadReviewsPage.mockResolvedValueOnce({ total: 3, items: [review({ id: "best", title: "Best one" })] });
    renderWithIntl(
      <ReviewsSection productId="p1" basePath="/tee" searchParams={{}} reviewsData={view([review({ id: "new", title: "Newest one" })], 3)} />,
    );
    await user.click(screen.getByRole("button", { name: "Highest" }));
    await waitFor(() => expect(loadReviewsPage).toHaveBeenCalledWith("p1", { sort: "HIGHEST", withMediaOnly: false }));
    expect(await screen.findByText("Best one")).toBeInTheDocument();
    expect(screen.queryByText("Newest one")).toBeNull();

    loadReviewsPage.mockResolvedValueOnce({
      total: 3,
      items: [review({ id: "best", title: "Best one" }), review({ id: "second", title: "Second best" })],
    });
    expect(screen.getByText("Showing 1 of 3")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Show more reviews" }));
    await waitFor(() => expect(loadReviewsPage).toHaveBeenLastCalledWith("p1", { sort: "HIGHEST", withMediaOnly: false, offset: 1 }));
    expect(await screen.findByText("Second best")).toBeInTheDocument();
    // the review both pages carried is listed once
    expect(screen.getAllByText("Best one")).toHaveLength(1);
  });

  it("filters to reviews with media on the server, and offers no more pages when all are shown", async () => {
    const user = userEvent.setup();
    loadReviewsPage.mockResolvedValueOnce({ total: 0, items: [] });
    renderWithIntl(<ReviewsSection productId="p1" basePath="/tee" searchParams={{}} reviewsData={view([review({})])} />);
    expect(screen.queryByRole("button", { name: "Show more reviews" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "With photos & videos" }));
    await waitFor(() => expect(loadReviewsPage).toHaveBeenCalledWith("p1", { sort: "NEWEST", withMediaOnly: true }));
    expect(await screen.findByText("No reviews with photos or videos yet.")).toBeInTheDocument();
  });
});

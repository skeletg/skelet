import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { SubmitCompanyReviewResult } from "@skelet/storefront-next/company-reviews/actions";
import type { CompanyReviewAspect, MyCompanyReview } from "@skelet/storefront-next/company-reviews/read";
import { renderInGerman, renderWithIntl } from "@/app/test/render";

// What these pin: the form starts from the buyer's own review and says where it stands, asks each aspect the channel
// has active, sends the page's locale with what was chosen, holds back what the backend would refuse, and words a
// refusal from its code in the page's language

const submit = vi.fn<(input: unknown) => Promise<SubmitCompanyReviewResult>>();
vi.mock("@skelet/storefront-next/company-reviews/actions", () => ({ submitCompanyReview: (input: unknown) => submit(input) }));

const { CompanyReviewForm } = await import("./CompanyReviewForm");

const delivery: CompanyReviewAspect = { id: "a-delivery", label: "Delivery", isRequired: true };
const support: CompanyReviewAspect = { id: "a-support", label: "Support", isRequired: false };
const aspects = [delivery, support];

const mine = (over: Partial<MyCompanyReview> = {}): MyCompanyReview => ({
  id: "r1",
  subject: "ORDER",
  status: "APPROVED",
  editable: true,
  rating: 4,
  comment: "Arrived a day early",
  locale: "en",
  aspectRatings: [
    { rating: 5, aspect: { id: "a-delivery", label: "Delivery" } },
    // Rated before the channel retired it: kept on the review, not asked again
    { rating: 2, aspect: { id: "a-packaging", label: "Packaging" } },
  ],
  orderNumber: "ORD-1077",
  reply: null,
  submittedAt: "2026-01-01T00:00:00Z",
  ...over,
});

const stars = (group: string) => within(screen.getByRole("radiogroup", { name: group }));
const chosen = (group: string) => stars(group).queryAllByRole("radio", { checked: true }).map((el) => el.getAttribute("aria-label"));

beforeEach(() => {
  submit.mockReset();
  submit.mockImplementation(async () => ({ ok: true, review: mine({ status: "PENDING" }) }));
});

describe("CompanyReviewForm", () => {
  it("asks for the overall rating, each active aspect and a comment", () => {
    renderWithIntl(<CompanyReviewForm locale="en" aspects={aspects} existing={null} order={{ orderId: "o1" }} />);
    expect(stars("Overall rating").getAllByRole("radio")).toHaveLength(5);
    expect(screen.getByRole("radiogroup", { name: "Delivery" }).getAttribute("aria-required")).toBe("true");
    expect(screen.getByRole("radiogroup", { name: "Support" }).getAttribute("aria-required")).toBeNull();
    expect(screen.getByLabelText("Your comment")).toBeDefined();
    expect(screen.getByRole("button", { name: "Submit review" })).toBeDefined();
    // Nothing written yet, so no state to report
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("sends what was chosen with the page's locale and the order, then says it waits for approval", async () => {
    const user = userEvent.setup();
    renderWithIntl(<CompanyReviewForm locale="de" aspects={aspects} existing={null} order={{ orderId: "o1", guestEmail: "greta@example.test" }} />);
    await user.click(stars("Overall rating").getByRole("radio", { name: "4 stars" }));
    await user.click(stars("Delivery").getByRole("radio", { name: "5 stars" }));
    await user.type(screen.getByLabelText("Your comment"), "Fast and friendly");
    await user.click(screen.getByRole("button", { name: "Submit review" }));

    expect(submit).toHaveBeenCalledTimes(1);
    expect(submit.mock.calls[0]![0]).toEqual({
      orderId: "o1",
      guestEmail: "greta@example.test",
      rating: 4,
      comment: "Fast and friendly",
      aspectRatings: [{ aspectId: "a-delivery", rating: 5 }],
      locale: "de",
    });
    expect((await screen.findByRole("status")).textContent).toBe("Thank you. Your review is waiting for approval.");
    // It is theirs to change from here on
    expect(screen.getByRole("button", { name: "Update review" })).toBeDefined();
  });

  it("starts from the buyer's own review, with the aspects still asked and where it stands", () => {
    renderWithIntl(<CompanyReviewForm locale="en" aspects={aspects} existing={mine({ reply: "Thank you, Mila!" })} order={{ orderId: "o1" }} />);
    expect(chosen("Overall rating")).toEqual(["4 stars"]);
    expect(chosen("Delivery")).toEqual(["5 stars"]);
    expect(chosen("Support")).toEqual([]);
    // The retired aspect it once rated is not asked again
    expect(screen.queryByRole("radiogroup", { name: "Packaging" })).toBeNull();
    expect((screen.getByLabelText("Your comment") as HTMLTextAreaElement).value).toBe("Arrived a day early");
    expect(screen.getByRole("status").textContent).toContain("Your review is published");
    expect(screen.getByText("Thank you, Mila!")).toBeDefined();
    expect(screen.getByRole("button", { name: "Update review" })).toBeDefined();
  });

  it.each([
    ["PENDING", "waiting for approval"],
    ["REJECTED", "wasn't published"],
  ] as const)("says a %s review's state", (status, words) => {
    renderWithIntl(<CompanyReviewForm locale="en" aspects={[]} existing={mine({ status })} />);
    expect(screen.getByRole("status").textContent).toContain(words);
  });

  it("shows a review written under the other subject beside an empty form", () => {
    renderWithIntl(<CompanyReviewForm locale="en" aspects={aspects} existing={mine({ editable: false })} />);
    const earlier = within(screen.getByTestId("earlier-review"));
    expect(earlier.getByText("Arrived a day early")).toBeDefined();
    expect(earlier.getByRole("img", { name: "4 out of 5" })).toBeDefined();
    expect(earlier.getByText("About order ORD-1077")).toBeDefined();
    expect(chosen("Overall rating")).toEqual([]);
    expect((screen.getByLabelText("Your comment") as HTMLTextAreaElement).value).toBe("");
    expect(screen.getByRole("button", { name: "Submit review" })).toBeDefined();
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("holds back a review with no rating, or with a required aspect unrated, and says why", async () => {
    const user = userEvent.setup();
    renderWithIntl(<CompanyReviewForm locale="en" aspects={aspects} existing={null} />);
    await user.click(screen.getByRole("button", { name: "Submit review" }));
    expect(screen.getByRole("alert").textContent).toBe("Choose a rating from 1 to 5 stars.");

    await user.click(stars("Overall rating").getByRole("radio", { name: "3 stars" }));
    await user.click(screen.getByRole("button", { name: "Submit review" }));
    expect(screen.getByRole("alert").textContent).toBe("Rate everything marked as required.");
    expect(submit).not.toHaveBeenCalled();
  });

  it("counts the comment in characters and holds back one that is too long", async () => {
    const user = userEvent.setup();
    renderWithIntl(<CompanyReviewForm locale="en" aspects={[]} existing={mine({ aspectRatings: [], comment: "🙂".repeat(5000) })} />);
    // 5000 emoji are 5000 characters, though a browser's maxlength would call them 10000
    expect(screen.getByText("5000 of 5000 characters")).toBeDefined();
    const box = screen.getByLabelText("Your comment");
    expect(box.getAttribute("maxlength")).toBeNull();
    expect(box.getAttribute("aria-invalid")).toBeNull();

    await user.type(box, "!");
    expect(screen.getByText("5001 of 5000 characters")).toBeDefined();
    expect(box.getAttribute("aria-invalid")).toBe("true");
    await user.click(screen.getByRole("button", { name: "Update review" }));
    expect(screen.getByRole("alert").textContent).toBe("Your comment is too long. Keep it to 5000 characters.");
    expect(submit).not.toHaveBeenCalled();
  });

  it("takes an optional rating back when it is chosen again, and keeps a required one", async () => {
    const user = userEvent.setup();
    renderWithIntl(<CompanyReviewForm locale="en" aspects={aspects} existing={null} />);
    await user.click(stars("Support").getByRole("radio", { name: "2 stars" }));
    expect(chosen("Support")).toEqual(["2 stars"]);
    await user.click(stars("Support").getByRole("radio", { name: "2 stars" }));
    expect(chosen("Support")).toEqual([]);

    await user.click(stars("Delivery").getByRole("radio", { name: "2 stars" }));
    await user.click(stars("Delivery").getByRole("radio", { name: "2 stars" }));
    expect(chosen("Delivery")).toEqual(["2 stars"]);
  });

  it("words a refusal from its code, in the page's language", async () => {
    const user = userEvent.setup();
    submit.mockImplementation(async () => ({ ok: false, code: "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" }));
    renderInGerman(<CompanyReviewForm locale="de" aspects={[]} existing={null} order={{ orderId: "o1" }} />);
    await user.click(stars("Gesamtbewertung").getByRole("radio", { name: "5 Sterne" }));
    await user.click(screen.getByRole("button", { name: "Bewertung absenden" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Diese Bestellung kann nicht bewertet werden.");
    expect(screen.queryByRole("status")).toBeNull();
    // Still theirs to send again
    expect(screen.getByRole("button", { name: "Bewertung absenden" })).toBeDefined();
  });

  it("words a code it has never heard of as the plain failure, never as the code", async () => {
    const user = userEvent.setup();
    submit.mockImplementation(async () => ({ ok: false, code: "ACME_REVIEW_BLOCKED" }));
    renderWithIntl(<CompanyReviewForm locale="en" aspects={[]} existing={null} />);
    await user.click(stars("Overall rating").getByRole("radio", { name: "1 star" }));
    await user.click(screen.getByRole("button", { name: "Submit review" }));
    expect((await screen.findByRole("alert")).textContent).toBe("We couldn't save your review. Please try again.");
  });
});

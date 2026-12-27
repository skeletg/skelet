import { render, screen } from "@testing-library/react";
import { createTranslator } from "next-intl";
import { beforeEach, describe, expect, it, vi } from "vitest";

import de from "@/messages/de.json";
import en from "@/messages/en.json";
import type { CompanyReviewFormView } from "@skelet/storefront-next/company-reviews/read";

// What these pin: an order's page offers the review the channel collects - of this order, or of the company - to
// whoever holds the order, asks for it in the page's language, hands the form its wording in that language, and shows
// nothing when a review can't be written

const getForm = vi.hoisted(() => vi.fn());
vi.mock("@skelet/storefront-next/company-reviews/read", () => ({ getCompanyReviewForm: getForm }));
vi.mock("next-intl/server", () => ({
  getTranslations: async ({ locale, namespace }: { locale: string; namespace: string }) =>
    createTranslator({ locale, messages: locale === "de" ? de : en, namespace: namespace as never }),
  // English under every language, as the request config merges them
  getMessages: async ({ locale }: { locale: string }) => (locale === "de" ? { ...en, ...de } : en),
}));
const formProps = vi.hoisted(() => vi.fn());
// Stands in for the form, and says one of its messages - from whichever provider is nearest
vi.mock("./CompanyReviewForm", async () => {
  const { useTranslations } = await import("next-intl");
  return {
    CompanyReviewForm: (props: Record<string, unknown>) => {
      formProps(props);
      const t = useTranslations("companyReviews.form");
      return <div data-testid="form">{t("submit")}</div>;
    },
  };
});

const { OrderReviewPanel } = await import("./OrderReviewPanel");

const form = (over: Partial<CompanyReviewFormView> = {}): CompanyReviewFormView => ({
  canWrite: true,
  refusal: null,
  subject: "ORDER",
  aspects: [{ id: "a1", label: "Delivery", isRequired: true }],
  existing: null,
  ...over,
});

async function panel(props: Parameters<typeof OrderReviewPanel>[0]) {
  const el = await OrderReviewPanel(props);
  return render(<>{el}</>);
}

beforeEach(() => {
  getForm.mockReset();
  formProps.mockReset();
});

describe("OrderReviewPanel", () => {
  it("offers a review of the order where orders are what the channel collects reviews about", async () => {
    getForm.mockResolvedValue(form());
    await panel({ locale: "en", orderId: "o1", orderNumber: "ORD-1077" });
    expect(screen.getByRole("heading", { name: "Review this order" })).toBeDefined();
    expect(screen.getByText("How did order ORD-1077 go? Your review helps other buyers.")).toBeDefined();
    expect(getForm).toHaveBeenCalledWith("en", { orderId: "o1" });
    expect(formProps).toHaveBeenCalledWith({
      locale: "en",
      aspects: [{ id: "a1", label: "Delivery", isRequired: true }],
      existing: null,
      order: { orderId: "o1" },
    });
  });

  it("offers a review of the company where that is the subject", async () => {
    getForm.mockResolvedValue(form({ subject: "COMPANY" }));
    await panel({ locale: "en", orderId: "o1", orderNumber: "ORD-1077" });
    expect(screen.getByRole("heading", { name: "Review us" })).toBeDefined();
    expect(screen.queryByText(/ORD-1077/)).toBeNull();
    expect(screen.getByTestId("form").textContent).toBe("Submit review");
  });

  it("asks as the guest holding the order, in the page's language", async () => {
    const existing = { id: "r1", subject: "ORDER" as const, status: "PENDING" as const, editable: true, rating: 3, comment: "", locale: "de", aspectRatings: [], orderNumber: "ORD-9", reply: null, submittedAt: "2026-01-01T00:00:00Z" };
    getForm.mockResolvedValue(form({ existing }));
    await panel({ locale: "de", orderId: "o9", orderNumber: "ORD-9", guestEmail: "greta@example.test" });
    expect(getForm).toHaveBeenCalledWith("de", { orderId: "o9", guestEmail: "greta@example.test" });
    expect(screen.getByRole("heading", { name: "Diese Bestellung bewerten" })).toBeDefined();
    // The form's own wording comes from the panel, in the language of the page - no provider above it here at all
    expect(screen.getByTestId("form").textContent).toBe("Bewertung absenden");
    expect(formProps.mock.calls[0]![0]).toMatchObject({ locale: "de", existing, order: { orderId: "o9", guestEmail: "greta@example.test" } });
  });

  it.each([
    ["the order isn't fulfilled yet", form({ canWrite: false, refusal: "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", aspects: [] })],
    ["the channel collects none", form({ canWrite: false, refusal: "COMPANY_REVIEWS_DISABLED", aspects: [] })],
    ["the backend couldn't say", null],
  ])("shows nothing when %s", async (_why, answer) => {
    getForm.mockResolvedValue(answer);
    const { container } = await panel({ locale: "en", orderId: "o1", orderNumber: "ORD-1077" });
    expect(container.innerHTML).toBe("");
    expect(formProps).not.toHaveBeenCalled();
  });
});

import { screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderInGerman, renderWithIntl } from "@/app/test/render";
import { OrderDetailView, type OrderDetailOrder } from "./OrderDetailView";

const address = { firstName: "Ana", lastName: "Doe", company: "", street1: "1 Main St", street2: "", city: "Springfield", state: "", postalCode: "12345", countryCode: "US", phone: "" };

// What this pins: a bundle line on the customer's order lists what's in the box, as the cart did before checkout
it("lists a bundle line's components under it", () => {
  const order = {
    id: "o1", number: "ORD-1", status: "PENDING", paymentStatus: "PAID", paymentProvider: "manual", paymentInstructions: null,
    subtotal: 3000, shippingAmount: 0, discountAmount: 0, taxAmount: 0, total: 3000, giftCardAmount: 0, storeCreditAmount: 0, amountDue: 0,
    currencyCode: "USD", customerNote: null, carrier: "", trackingNumber: "", trackingUrl: null, createdAt: "2026-10-30T10:00:00Z",
    billingAddress: address, shippingAddress: address,
    lines: [{
      id: "l1", name: "Gift box", sku: "BOX", unitPrice: 3000, quantity: 1, totalPrice: 3000, options: [],
      components: [{ id: "c1", sku: "MUG", name: "Mug", quantity: 2 }, { id: "c2", sku: "TEA", name: "Tea", quantity: 1 }],
    }],
  } as unknown as OrderDetailOrder;
  renderWithIntl(<OrderDetailView order={order} />);
  expect(screen.getByText("↳ Mug ×2")).toBeInTheDocument();
  expect(screen.getByText("↳ Tea ×1")).toBeInTheDocument();
});

// What this pins: tax that sits inside the prices is labelled as included, not as a charge on top
it("labels tax as included when the prices already held it", () => {
  const order = {
    id: "o2", number: "ORD-2", status: "PENDING", paymentStatus: "PAID", paymentProvider: "manual", paymentInstructions: null,
    subtotal: 1200, shippingAmount: 0, discountAmount: 0, taxAmount: 200, taxIncluded: true, total: 1200, giftCardAmount: 0, storeCreditAmount: 0, amountDue: 0,
    currencyCode: "EUR", customerNote: null, carrier: "", trackingNumber: "", trackingUrl: null, createdAt: "2026-11-08T10:00:00Z",
    billingAddress: address, shippingAddress: address, lines: [],
  } as unknown as OrderDetailOrder;
  renderWithIntl(<OrderDetailView order={order} />);
  expect(screen.getByText("Includes tax")).toBeInTheDocument();
  expect(screen.queryByText("Tax")).not.toBeInTheDocument();
});

// What this pins: an add-on bought with an item - a protection plan - reads under that item on the order, as a line of its own
it("shows an add-on under the line it was bought with", () => {
  const order = {
    id: "o1", number: "ORD-1", status: "PENDING", paymentStatus: "PAID", paymentProvider: "manual", paymentInstructions: null,
    subtotal: 11500, shippingAmount: 0, discountAmount: 0, taxAmount: 0, total: 11500, giftCardAmount: 0, storeCreditAmount: 0, amountDue: 0,
    currencyCode: "USD", customerNote: null, carrier: "", trackingNumber: "", trackingUrl: null, createdAt: "2026-10-30T10:00:00Z",
    billingAddress: address, shippingAddress: address,
    lines: [
      { id: "l1", name: "Rain jacket", sku: "JACKET", unitPrice: 10000, quantity: 1, totalPrice: 10000, options: [], components: [], parentLineId: null },
      { id: "l2", name: "Protection plan", sku: "PLAN", unitPrice: 1500, quantity: 1, totalPrice: 1500, options: [], components: [], parentLineId: "l1" },
    ],
  } as unknown as OrderDetailOrder;
  renderWithIntl(<OrderDetailView order={order} />);
  expect(screen.getByText("Rain jacket").closest("li")?.hasAttribute("data-addon")).toBe(false);
  expect(screen.getByText("Protection plan").closest("li")?.hasAttribute("data-addon")).toBe(true);
});

const placed = {
  id: "o3", number: "ORD-3", status: "CONFIRMED", paymentStatus: "PAID", paymentProvider: "manual", paymentInstructions: null,
  subtotal: 123456, shippingAmount: 0, discountAmount: 0, taxAmount: 0, total: 123456, giftCardAmount: 0, storeCreditAmount: 0, amountDue: 0,
  currencyCode: "EUR", customerNote: null, carrier: "", trackingNumber: "", trackingUrl: null, createdAt: "2026-10-30T10:00:00Z",
  billingAddress: address, shippingAddress: address, lines: [],
  events: [
    { id: "e1", type: "order_confirmed", message: "Order confirmed", createdAt: "2026-10-31T10:00:00Z" },
    { id: "e2", type: "engraving_started", message: "Engraving started", createdAt: "2026-11-02T10:00:00Z" },
  ],
} as unknown as OrderDetailOrder;

// What this pins: the receipt is written the way the page's language writes it - amounts, dates, the status chips and
// the timeline. It used to print English number and date formats and the backend's English words on every locale
it("writes amounts, dates, statuses and the timeline in the page's language", () => {
  renderInGerman(<OrderDetailView order={placed} />);
  expect(screen.getAllByText(/^1\.234,56\s€$/).length).toBeGreaterThan(0);
  expect(screen.queryByText(/1,234\.56/)).not.toBeInTheDocument();
  expect(screen.getByText(/30\.10\.2026/)).toBeInTheDocument();
  expect(screen.getByText("Bestätigt")).toBeInTheDocument();
  expect(screen.getByText("Bezahlt")).toBeInTheDocument();
  expect(screen.getByText("Bestellung bestätigt")).toBeInTheDocument();
  expect(screen.getByText("31.10.2026")).toBeInTheDocument();
});

// What this pins: the theme's own words are a layer over the backend's, never a filter - an event kind or a status it
// has no wording for still shows, as the backend sent it
it("keeps the backend's wording for an event or a status the theme has none for", () => {
  renderWithIntl(<OrderDetailView order={{ ...placed, status: "AWAITING_PICKUP" } as unknown as OrderDetailOrder} />);
  expect(screen.getByText("Order confirmed")).toBeInTheDocument();
  expect(screen.getByText("Engraving started")).toBeInTheDocument();
  expect(screen.getByText("awaiting pickup")).toBeInTheDocument();
  expect(screen.getByText("Paid")).toBeInTheDocument();
});

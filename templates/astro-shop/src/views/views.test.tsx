// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { CartView } from "./CartView";
import { CheckoutView, type CheckoutValues } from "./CheckoutView";
import { HomeView } from "./HomeView";
import { NotFoundView } from "./NotFoundView";
import { OrderPlacedView } from "./OrderPlacedView";
import { ProductView } from "./ProductView";

afterEach(cleanup);

const usd = { code: "USD", symbol: "", decimals: 2 };
const lines = [
  { id: "l1", name: "Casual T-Shirt", sku: "TSHIRT", imageUrl: "https://cdn.test/shirt.jpg", unitPrice: 1500, quantity: 2, totalPrice: 3000 },
  { id: "l2", name: "Mug", sku: "MUG", imageUrl: null, unitPrice: 900, quantity: 1, totalPrice: 900 },
];

describe("NotFoundView", () => {
  it("says so and links back to the shop", () => {
    render(<NotFoundView />);
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("We couldn't find that page");
    expect(screen.getByRole("link", { name: "Back to the shop" }).getAttribute("href")).toBe("/");
  });
});

describe("OrderPlacedView", () => {
  it("echoes the order number where the e2e suite reads it", () => {
    const { container } = render(<OrderPlacedView number="SO-1001" />);
    expect(container.querySelector("[data-order-number]")?.textContent).toBe("SO-1001");
  });

  it("leaves the number out when there is none", () => {
    const { container } = render(<OrderPlacedView />);
    expect(container.querySelector("[data-order-number]")).toBeNull();
    expect(screen.getByRole("heading", { level: 1 }).textContent).toBe("Thank you for your order");
  });
});

describe("CartView", () => {
  it("shows the empty state inside the swapped region", () => {
    const { container } = render(<CartView cart={null} currency={usd} />);
    expect(container.querySelector("[data-cart]")?.textContent).toContain("Your cart is empty");
    expect(screen.getByRole("link", { name: "Keep shopping" })).toBeTruthy();
  });

  it("lists each line with its update and remove forms, the flash and the totals", () => {
    const { container } = render(<CartView cart={{ id: "c1", subtotal: 3900, totalDiscount: 400, lines }} flash="Only 2 left" currency={usd} />);
    expect(screen.getByRole("alert").textContent).toBe("Only 2 left");
    expect(container.querySelectorAll("[data-line]")).toHaveLength(2);
    expect((screen.getByRole("spinbutton", { name: "Quantity for Mug" }) as HTMLInputElement).value).toBe("1");
    const forms = container.querySelectorAll<HTMLFormElement>("form[data-enhance='[data-cart]']");
    expect([...forms].map((f) => (f.elements.namedItem("intent") as HTMLInputElement).value)).toEqual(["update", "remove", "update", "remove"]);
    expect(container.textContent).toContain("−$4.00");
    expect(screen.getByRole("link", { name: "Checkout" }).getAttribute("href")).toBe("/checkout");
  });
  it("shows an add-on under its item, with the item's quantity and no control of its own", () => {
    const withPlan = [lines[0], { id: "plan", name: "Protection plan", sku: "PLAN", imageUrl: null, unitPrice: 300, quantity: lines[0].quantity, totalPrice: 300 * lines[0].quantity, parentLineId: lines[0].id }];
    const { container } = render(<CartView cart={{ id: "c1", subtotal: 3900, totalDiscount: 0, lines: withPlan }} currency={usd} />);
    const [item, addOn] = [...container.querySelectorAll("[data-line]")];
    expect(item.hasAttribute("data-addon")).toBe(false);
    expect(item.querySelector('input[name="intent"][value="update"]')).not.toBeNull();
    expect(addOn.hasAttribute("data-addon")).toBe(true);
    expect(addOn.querySelector('input[name="intent"][value="update"]')).toBeNull();
    expect(addOn.textContent).toContain(`×${lines[0].quantity}`);
    expect(addOn.querySelector('input[name="intent"][value="remove"]')).not.toBeNull();
  });

  it("says when the store set a line's price, with what it usually costs and how many it is for", () => {
    const set = [{ ...lines[0], unitPrice: 800, listUnitPrice: 1000, priceMaxQuantity: 2, promotionsApply: false }, { ...lines[1], promotionsApply: true }];
    const { container } = render(<CartView cart={{ id: "c1", subtotal: 3900, totalDiscount: 0, lines: set }} currency={usd} />);
    const [first, second] = [...container.querySelectorAll("[data-line]")];
    expect(first.textContent).toMatch(/A price set for you - usually \$10\.00\. It is for up to 2\./);
    expect(second.textContent).not.toContain("A price set for you");
    expect(first.textContent).toContain("Coupons and promotions don't apply to this item.");
    expect(second.textContent).not.toContain("Coupons and promotions");
  });
});

describe("ProductView", () => {
  const shirt = {
    id: "p1", url: "casual-t-shirt", sku: "TSHIRT", name: "Casual T-Shirt", kind: "SIMPLE" as const, inStock: true, price: 1500,
    compareAtPrice: null, onSale: false, minOrderQty: 2, quantityStep: 1, maxOrderQty: null, metaTitle: null, metaDescription: null,
    description: { root: { children: [{ children: [{ text: "Soft cotton tee." }] }] } }, mainImage: null, children: [],
  };
  const sku = (c: HTMLElement) => c.querySelector<HTMLFormElement>("form[action='/cart']")?.elements.namedItem("sku") as HTMLInputElement;

  it("adds a simple product as itself, from its minimum quantity", () => {
    const { container } = render(<ProductView product={shirt} currency={usd} />);
    expect(sku(container).value).toBe("TSHIRT");
    expect((screen.getByRole("spinbutton", { name: "Quantity" }) as HTMLInputElement).value).toBe("2");
    expect(screen.getByRole("button", { name: "Add to cart" })).toBeTruthy();
    expect(screen.getByText("Soft cotton tee.")).toBeTruthy();
  });

  it("offers a configurable product's variants, picking the first in stock", () => {
    const hoodie = { ...shirt, kind: "CONFIGURABLE" as const, name: "Hoodie", children: [
      { id: "v1", sku: "H-S", name: "Hoodie / Small", inStock: false, price: 4900 },
      { id: "v2", sku: "H-L", name: "Hoodie / Large", inStock: true, price: 4900 },
    ] };
    render(<ProductView product={hoodie} currency={usd} />);
    expect((screen.getByRole("radio", { name: /Small/ }) as HTMLInputElement).disabled).toBe(true);
    expect((screen.getByRole("radio", { name: /Large/ }) as HTMLInputElement).checked).toBe(true);
  });

  it("can't be bought sold out, and has no form when this shop can't sell it", () => {
    const { rerender, container } = render(<ProductView product={{ ...shirt, inStock: false }} currency={usd} />);
    expect((screen.getByRole("button", { name: "Sold out" }) as HTMLButtonElement).disabled).toBe(true);
    rerender(<ProductView product={{ ...shirt, kind: "BUNDLE" as const }} currency={usd} />);
    expect(container.querySelector("form")).toBeNull();
  });
});

describe("CheckoutView", () => {
  const channel = { name: "Test Shop", defaultLocale: "en", publicUrl: "", taxInclusivePricing: false, currency: { code: "USD", symbol: "", symbolPosition: "prefix", decimals: 2 } };
  const totals = { subtotalCents: 3900, discountCents: 0, shippingCents: 0, fees: [], taxCents: 0, totalCents: 3900, problem: null };
  const cart = {
    id: "c1", subtotal: 3900, totalDiscount: 0, lines,
    checkout: { email: "", paymentProviderSlug: null, fields: [], destination: null, shippingAddress: null, deliveryGroups: [], requirements: [], totals },
  };
  const countries = [{ code: "FR", name: "France" }, { code: "DE", name: "Germany" }];
  const values: CheckoutValues = {
    countryCode: "DE", postalCode: "", email: "ana@example.test", firstName: "Ana", lastName: "", street1: "", street2: "", city: "", state: "", phone: "", acceptTerms: false, fields: {},
  };
  const choice = { optionId: "o1", optionName: "Door", kind: "ship_to_address", carrierSlug: "post", methodCode: "m1", methodName: "Standard", priceCents: 0, estimatedArrival: null, value: "o1|post|m1" };
  const base = { cart, channel, countries, groups: [], picks: new Map(), payments: [], values };

  it("asks what the store's plugins ask beside the contact details", () => {
    const spec = { hint: "", options: [], required: false, maxLength: 200, value: "" };
    const asked = [
      { ...spec, key: "acme:gift_message", label: "Gift message", type: "TEXTAREA" as const, hint: "Printed on the card" },
      { ...spec, key: "terms", label: "Accept the gift terms", type: "CHECKBOX" as const, required: true },
    ];
    render(
      <CheckoutView
        {...base}
        cart={{ ...cart, checkout: { ...cart.checkout, fields: asked } }}
        dest={{ countryCode: "DE", postalCode: "10115" }}
        values={{ ...values, fields: { "acme:gift_message": "Happy birthday", terms: "true" } }}
      />,
    );
    const message = screen.getByRole("textbox", { name: /^Gift message\s*\(optional\)$/ }) as HTMLTextAreaElement;
    expect([message.value, message.name]).toEqual(["Happy birthday", "field:acme:gift_message"]);
    expect(document.getElementById(message.getAttribute("aria-describedby") ?? "")?.textContent).toBe("Printed on the card");
    expect((screen.getByRole("checkbox", { name: "Accept the gift terms" }) as HTMLInputElement).checked).toBe(true);
  });

  // The total on the page is the one the shopper agrees to - it posts with the order, and a placement refused for
  // coming to something else says what, and posts that figure with the next try
  it("posts the total it shows, and the one a refused placement came to", () => {
    const expected = (container: HTMLElement) => container.querySelector<HTMLInputElement>('input[name="expectedTotalCents"]')?.value;
    const first = render(<CheckoutView {...base} dest={{ countryCode: "DE", postalCode: "10115" }} />);
    expect(expected(first.container)).toBe("3900");
    expect(first.container.textContent).not.toContain("The order total is now");
    first.unmount();

    const again = render(<CheckoutView {...base} dest={{ countryCode: "DE", postalCode: "10115" }} totalNow={4100} />);
    expect(expected(again.container)).toBe("4100");
    expect(screen.getAllByRole("alert").map((a) => a.textContent).join(" | ")).toMatch(/The order total is now .*41\.00.*place your order again/);
  });

  it("asks where it's going first, and the summary has no shipping line yet", () => {
    const { container } = render(<CheckoutView {...base} dest={null} />);
    expect((screen.getByRole("combobox", { name: "Country" }) as HTMLSelectElement).value).toBe("DE");
    expect(screen.getByRole("button", { name: "Continue" })).toBeTruthy();
    expect(container.querySelector("[data-summary]")?.textContent).not.toContain("Shipping");
    expect(container.querySelector("#update-shipping")).toBeNull();
  });

  it("then takes delivery, details and payment in one form, keeping what was typed", () => {
    const payments = [{ providerSlug: "cod", displayName: "Cash on delivery", instructions: "Pay the courier.", isOffline: true }];
    const { container } = render(
      <CheckoutView {...base} dest={{ countryCode: "FR", postalCode: "75001" }} groups={[{ key: "g1", selection: null, choices: [choice] }]} picks={new Map([["g1", "o1|post|m1"]])} payments={payments} pickedPayment="cod" error="Enter a valid email" />,
    );
    expect(screen.getByRole("alert").textContent).toBe("Enter a valid email");
    expect(container.textContent).toContain("To France 75001");
    const delivery = screen.getByRole("radio", { name: /Standard/ }) as HTMLInputElement;
    expect([delivery.checked, delivery.value, delivery.dataset.autosubmit]).toEqual([true, "o1|post|m1", "update-shipping"]);
    expect((screen.getByRole("radio", { name: /Cash on delivery/ }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByRole("textbox", { name: "Email" }) as HTMLInputElement).value).toBe("ana@example.test");
    expect((screen.getByRole("button", { name: "Place order" }) as HTMLButtonElement).disabled).toBe(false);
    const update = container.querySelector<HTMLButtonElement>("#update-shipping");
    expect([update?.getAttribute("form"), update?.formNoValidate, update?.dataset.enhance]).toEqual(["checkout-details", true, "[data-summary]"]);
  });

  it("won't place an order nothing can deliver or pay for", () => {
    render(<CheckoutView {...base} dest={{ countryCode: "FR", postalCode: "75001" }} groups={[{ key: "g1", selection: null, choices: [] }]} />);
    expect(screen.getAllByRole("alert").map((a) => a.textContent)).toEqual(["These items can't be delivered there.", "No payment method is available for this country."]);
    expect((screen.getByRole("button", { name: "Place order" }) as HTMLButtonElement).disabled).toBe(true);
  });
});

describe("HomeView", () => {
  const channel = { name: "Test Shop", defaultLocale: "en", publicUrl: "", taxInclusivePricing: false, currency: { code: "USD", symbol: "", symbolPosition: "prefix", decimals: 2 } };
  const card = { id: "p1", url: "mug", name: "Mug", inStock: true, price: 900, compareAtPrice: null, onSale: false, mainImage: null };

  it("lists the collection, counting what's in stock, with the anchors the nav links to", () => {
    const { container } = render(<HomeView products={[card, { ...card, id: "p2", url: "jug", name: "Jug", inStock: false }]} channel={channel} />);
    expect(screen.getByRole("heading", { level: 1 })).toBeTruthy();
    expect(screen.getAllByRole("link").filter((a) => ["/mug", "/jug"].includes(a.getAttribute("href") ?? ""))).toHaveLength(2);
    expect(container.textContent).toContain("1 in stock");
    expect(container.textContent).toContain("2 pieces, each one");
    expect(["products", "story", "promise"].every((id) => container.querySelector(`#${id}`))).toBe(true);
    expect(container.querySelector("video")?.muted).toBe(true);
  });

  it("says when there's nothing for sale", () => {
    render(<HomeView products={[]} channel={channel} />);
    expect(screen.getByText("Nothing for sale yet - check back soon.")).toBeTruthy();
  });
});

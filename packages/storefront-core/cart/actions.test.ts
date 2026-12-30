import { beforeEach, describe, expect, it, vi } from "vitest";
import { useTestRequest } from "../testing";

const mocks = vi.hoisted(() => ({
  gqlFetch: vi.fn(),
  token: null as string | null,
  jar: new Map<string, string>(),
  opts: new Map<string, unknown>(),
}));
vi.mock("../graphql", async (original) => ({ ...(await original<typeof import("../graphql")>()), gqlFetch: mocks.gqlFetch }));
useTestRequest({ cookies: async () => ({
    get: (name: string) => (mocks.jar.has(name) ? { value: mocks.jar.get(name) } : undefined),
    set: (name: string, value: string, options?: unknown) => {
      mocks.jar.set(name, value);
      mocks.opts.set(name, options);
    },
    delete: (name: string) => void mocks.jar.delete(name),
  }) });
vi.mock("../auth/session", () => ({ getAccessToken: async () => mocks.token }));
vi.mock("../config/read", () => ({ surfaceCacheOpts: vi.fn(), NAV_SURFACE: "nav", NAV_TAG: "nav" }));
vi.mock("../catalog/read", () => ({ getCartRecommendations: vi.fn() }));

const { addSimpleToCart, addBundleToCart, addConfiguredToCart, applyCoupon, requestProductOptionFileUploadAction, setCartLineQuantity, removeCartLine } = await import("./actions");
const { GraphQLRequestError } = await import("../graphql");
const { CartByIdDocument, MyCartDocument } = await import("./queries.gql");
const { AddToCartDocument, CartProbeDocument, CreateGuestCartDocument, UpdateCartLineDocument } = await import("./mutations.gql");

const sent = (doc: unknown) => mocks.gqlFetch.mock.calls.filter(([d]) => d === doc).map(([, vars]) => vars);
const add = (sku = "SKU-1") => {
  const form = new FormData();
  form.set("productSku", sku);
  return addSimpleToCart(null, form);
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.token = null;
  mocks.jar.clear();
  mocks.gqlFetch.mockImplementation(async (doc: unknown) => {
    if (doc === MyCartDocument) return { data: { myCart: { id: "customer-cart" } } };
    if (doc === CartProbeDocument) return { data: { cart: { id: "guest-cart" } } };
    if (doc === CreateGuestCartDocument) return { data: { createGuestCart: { id: "new-guest" } } };
    if (doc === CartByIdDocument) return { data: { cart: { id: "reread" } } };
    return { data: { updateCartLine: { id: "edited" }, removeFromCart: { id: "edited" }, addToCart: { id: "added" } } };
  });
});

describe("signed in without a cart cookie", () => {
  beforeEach(() => {
    mocks.token = "jwt";
  });

  it("edits the session's cart", async () => {
    const res = await setCartLineQuantity("line-1", 3);
    expect(res.cart).toEqual({ id: "edited" });
    expect(sent(UpdateCartLineDocument)).toEqual([{ cartId: "customer-cart", lineId: "line-1", quantity: 3 }]);
    expect(sent(CreateGuestCartDocument)).toEqual([]);
  });

  it("adds to the session's cart without writing a cart cookie", async () => {
    await expect(add()).resolves.toMatchObject({ ok: true });
    expect(sent(AddToCartDocument)).toEqual([{ cartId: "customer-cart", sku: "SKU-1", quantity: 1 }]);
    expect(mocks.jar.size).toBe(0);
  });
});

describe("a signed-in cart that can't be read", () => {
  beforeEach(() => {
    mocks.token = "jwt";
    mocks.jar.set("storefront_cart", "stale-guest");
    const ok = mocks.gqlFetch.getMockImplementation()!;
    mocks.gqlFetch.mockImplementation(async (doc: unknown, vars: unknown) => {
      if (doc === MyCartDocument) throw new Error("backend down");
      return ok(doc, vars);
    });
  });

  it("fails the add instead of using the guest cookie's cart", async () => {
    await expect(add()).resolves.toMatchObject({ ok: false });
    expect(sent(AddToCartDocument)).toEqual([]);
    expect(sent(CreateGuestCartDocument)).toEqual([]);
  });

  it("edits nothing", async () => {
    await expect(removeCartLine("line-1")).resolves.toBeNull();
    expect(mocks.gqlFetch.mock.calls.map(([d]) => d)).toEqual([MyCartDocument]);
  });
});

describe("a guest", () => {
  it("only creates a cart for an addition", async () => {
    await expect(setCartLineQuantity("line-1", 2)).resolves.toEqual({ cart: null });
    const form = new FormData();
    form.set("code", "SAVE10");
    await applyCoupon(undefined, form);
    expect(sent(CreateGuestCartDocument)).toEqual([]);

    await expect(add()).resolves.toMatchObject({ ok: true });
    expect(sent(AddToCartDocument)).toEqual([{ cartId: "new-guest", sku: "SKU-1", quantity: 1 }]);
    expect(mocks.jar.get("storefront_cart")).toBe("new-guest");
    expect(mocks.opts.get("storefront_cart")).toMatchObject({ httpOnly: true, sameSite: "lax", path: "/" });
  });

  it("doesn't replace a cart the backend failed to probe", async () => {
    mocks.jar.set("storefront_cart", "guest-cart");
    mocks.gqlFetch.mockRejectedValueOnce(new Error("backend down"));
    await expect(add()).resolves.toMatchObject({ ok: false });
    expect(sent(CreateGuestCartDocument)).toEqual([]);
    expect(mocks.jar.get("storefront_cart")).toBe("guest-cart");
  });

  it("tells the shopper the add failed, not what this server's socket said", async () => {
    mocks.jar.set("storefront_cart", "guest-cart");
    mocks.gqlFetch.mockRejectedValueOnce(new TypeError("fetch failed: connect ECONNREFUSED 172.18.0.4:8080"));
    await expect(add()).resolves.toMatchObject({ ok: false, error: "addFailed" });
  });
});

describe("a bundle add the backend refuses", () => {
  const addBundle = () => {
    const form = new FormData();
    form.set("productSku", "SET-1");
    form.set("selections", "[]");
    return addBundleToCart(null, form);
  };
  const refuse = (code: string | undefined, message: string) =>
    mocks.gqlFetch.mockImplementation(async (doc: unknown) => {
      if (doc === CreateGuestCartDocument) return { data: { createGuestCart: { id: "new-guest" } } };
      throw new GraphQLRequestError(message, [{ message, extensions: { ...(code ? { code } : {}), class: "VALIDATION" } }]);
    });

  it.each([
    ["BUNDLE_SELECTION_INVALID", "bundleOutdated"],
    ["BUNDLE_SELECTION_CARDINALITY", "bundleSelectionCount"],
    ["BUNDLE_VARIANT_MISSING", "bundleVariantMissing"],
    ["PRODUCT_NOT_PUBLISHED", "productNotSold"],
  ])("says %s in the shopper's words, never the ids", async (code, key) => {
    refuse(code, "add to cart: bundle selection not on this option: 01a18981-5a5b-7d4a-9ed7-08fe87d64256");
    const res = await addBundle();
    expect(res).toMatchObject({ ok: false, error: key, code });
  });

  it("keeps an uncoded message", async () => {
    refuse(undefined, "add to cart rejected: sold out in your region");
    await expect(addBundle()).resolves.toMatchObject({ ok: false, error: "sold out in your region" });
  });

  // The backend's sentence for a fault is "internal error": the shopper reads the storefront's, and gets the id to quote
  it("says a fault as the shop's, with the request id to quote", async () => {
    mocks.gqlFetch.mockImplementation(async (doc: unknown) => {
      if (doc === CreateGuestCartDocument) return { data: { createGuestCart: { id: "new-guest" } } };
      throw new GraphQLRequestError("internal error", [{ message: "internal error", extensions: { code: "INTERNAL", class: "INTERNAL", request_id: "req-7" } }]);
    });
    await expect(addBundle()).resolves.toMatchObject({ ok: false, error: "serverFault", ref: "req-7", code: "INTERNAL" });
  });
});

// An option's file is read when the item is added, and asked for before that: either can be refused, and the backend's
// text for it names content types and asset ids
describe("a product option's file the backend refuses", () => {
  const refuse = (code: string | undefined, message: string) =>
    mocks.gqlFetch.mockImplementation(async (doc: unknown) => {
      if (doc === CreateGuestCartDocument) return { data: { createGuestCart: { id: "new-guest" } } };
      throw new GraphQLRequestError(message, [{ message, extensions: { ...(code ? { code } : {}), class: "VALIDATION" } }]);
    });
  const ask = () =>
    requestProductOptionFileUploadAction({ productSku: "MUG-1", optionId: "o1", filename: "logo.jpg", mimeType: "image/jpeg", sizeBytes: 10 });

  it.each([
    ["FILE_TYPE_NOT_ALLOWED", "fileTypeNotAllowed"],
    ["MEDIA_INVALID_MIME_TYPE", "fileTypeNotAllowed"],
    ["RATE_LIMITED", "tooManyUploads"],
  ])("says %s in the shopper's words when the upload is asked for", async (code, key) => {
    refuse(code, 'a file named ".jpg" can\'t be uploaded as image/png');
    await expect(ask()).resolves.toEqual({ ok: false, error: key });
  });

  it("keeps the backend's text for a refusal it has no words for", async () => {
    refuse("PRODUCT_OPTION_NOT_FOUND", "this option takes no file");
    await expect(ask()).resolves.toEqual({ ok: false, error: "this option takes no file" });
  });

  it.each([
    ["MEDIA_TYPE_MISMATCH", "fileTypeMismatch"],
    ["MEDIA_UPLOAD_INVALID", "fileInvalid"],
    ["MEDIA_UPLOAD_NOT_RECEIVED", "uploadNotReceived"],
  ])("says %s in the shopper's words when the item is added", async (code, key) => {
    refuse(code, "add to cart: media asset 01a18981-5a5b-7d4a-9ed7-08fe87d64256: the file is not the type it was uploaded as");
    const form = new FormData();
    form.set("productSku", "MUG-1");
    form.set("options", JSON.stringify([{ optionId: "o1", fileAssetId: "01a18981-5a5b-7d4a-9ed7-08fe87d64256" }]));
    await expect(addConfiguredToCart(null, form)).resolves.toMatchObject({ ok: false, error: key });
  });

  // An add is not an upload: over the general limit it says so, and not that there were too many uploads
  it("does not call a rate-limited add too many uploads", async () => {
    refuse("RATE_LIMITED", "too many requests");
    await expect(add()).resolves.toMatchObject({ ok: false, error: "tooManyRequests" });
  });
});

// What this pins: the size picked for a configurable bundle selection, and a customer-set amount, reach the cart with the picks
describe("a bundle add with a configurable selection", () => {
  it("sends the picked variant along", async () => {
    const { AddBundleToCartDocument } = await import("./mutations.gql");
    mocks.gqlFetch.mockImplementation(async (doc: unknown) => {
      if (doc === CreateGuestCartDocument) return { data: { createGuestCart: { id: "new-guest" } } };
      return { data: { addBundleToCart: { id: "added" } } };
    });
    const form = new FormData();
    form.set("productSku", "SET-1");
    form.set("selections", JSON.stringify([{ optionId: "o1", selectionIds: ["s1"] }]));
    form.set("variants", JSON.stringify([{ selectionId: "s1", variantId: "hoodie-m" }]));
    form.set("quantities", JSON.stringify([{ selectionId: "s2", quantity: 3 }]));
    await addBundleToCart(null, form);
    expect(sent(AddBundleToCartDocument)[0]).toMatchObject({
      input: {
        sku: "SET-1",
        selections: [{ optionId: "o1", selectionIds: ["s1"] }],
        variants: [{ selectionId: "s1", variantId: "hoodie-m" }],
        quantities: [{ selectionId: "s2", quantity: 3 }],
      },
    });
  });
});

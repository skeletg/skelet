import { expect, test, type Page } from "@playwright/test";

import { adminSession, type Admin } from "./admin";
import { main, open, PASSWORD, registerCustomer, uniqueEmail } from "./helpers";

// Company reviews on the storefront a shopper uses: a buyer reviews a fulfilled order from its page, nobody else sees
// it until an admin approves it, and the page that carries the "Company reviews" block shows it then - without
// waiting for a cache to run out. Where the company is the subject, the block itself offers the form, and a
// signed-out visitor is brought back to it after signing in
//
// The spec turns company reviews on for the dev channel and puts a page with the block on it, and puts both back
// when it is done. The reviews it writes stay, like the customers every spec leaves behind

const ADDRESS = { firstName: "Ana", lastName: "E2E", street1: "1 Test Way", city: "Testville", state: "NY", postalCode: "12345", countryCode: "US" };
const SETTINGS = ["reviews/company/enabled", "reviews/company/subject", "reviews/company/require_purchase"] as const;
type Setting = (typeof SETTINGS)[number];

test.describe.configure({ mode: "serial" });

test.describe("company reviews", () => {
  let admin: Admin;
  let scope: { kind: "CHANNEL"; channelId: string };
  // What the channel held before the run: its own value, or nothing of its own
  const before = new Map<Setting, string | null>();
  // A simple product the channel sells and has in stock - whichever the dev catalogue holds
  let sku = "";
  let pageId = "";
  let createdPageTypeId = "";
  const slug = `e2e-company-reviews-${Date.now().toString(36)}`;

  const set = (path: Setting, value: string) =>
    admin.gql("mutation ($p: String!, $v: String!, $s: ConfigScopeInput) { setConfigValue(path: $p, value: $v, scope: $s) { path } }", { p: path, v: value, s: scope });

  test.beforeAll(async () => {
    admin = await adminSession();
    scope = { kind: "CHANNEL", channelId: admin.channelId };
    for (const path of SETTINGS) {
      const res = await admin.gql<{ configValue: { value: string; scope: { kind: string } } }>(
        "query ($p: String!, $s: ConfigScopeInput) { configValue(path: $p, scope: $s) { value scope { kind } } }",
        { p: path, s: scope },
      );
      before.set(path, res.configValue.scope.kind === "CHANNEL" ? res.configValue.value : null);
    }
    await set("reviews/company/enabled", "true");
    await set("reviews/company/subject", "order");

    type Listing = { channelId: string; isPublished: boolean; effectivePrice: number | null; inStock: boolean };
    const { products } = await admin.gql<{ products: { sku: string; kind: string; listings: Listing[] }[] }>(
      "query ($ch: ID!) { products(channelId: $ch) { sku kind listings { channelId isPublished effectivePrice inStock } } }",
      { ch: admin.channelId },
    );
    const sellable = products.find((p) => p.kind === "SIMPLE" && p.listings.some((l) => l.channelId === admin.channelId && l.isPublished && l.inStock && l.effectivePrice != null));
    expect(sellable, "the dev catalogue needs a listed, in-stock simple product").toBeTruthy();
    sku = sellable!.sku;

    const types = await admin.gql<{ cmsPageTypes: { id: string }[] }>("{ cmsPageTypes { id } }");
    let pageTypeId = types.cmsPageTypes[0]?.id;
    if (!pageTypeId) {
      const made = await admin.gql<{ createCMSPageType: { id: string } }>(
        "mutation ($i: CreateCMSPageTypeInput!) { createCMSPageType(input: $i) { id } }",
        { i: { slug: `${slug}-type`, locale: "en", name: "E2E page" } },
      );
      pageTypeId = createdPageTypeId = made.createCMSPageType.id;
    }
    const made = await admin.gql<{ createCMSPage: { id: string } }>("mutation ($i: CreateCMSPageInput!) { createCMSPage(input: $i) { id } }", {
      i: {
        pageTypeId,
        slug,
        locale: "en",
        title: "What our customers say",
        body: { version: 1, blocks: [{ id: "reviews", type: "company_reviews", props: { heading: "What our customers say", show: "reviews", pageSize: 20 } }] },
      },
    });
    pageId = made.createCMSPage.id;
    await admin.gql("mutation ($id: ID!) { publishCMSPage(id: $id) { id } }", { id: pageId });
    await admin.gql("mutation ($i: SetCMSPageChannelListingInput!) { setCMSPageChannelListing(input: $i) { id } }", {
      i: { pageId, channelId: admin.channelId, isPublished: true },
    });
  });

  test.afterAll(async () => {
    if (!admin) return;
    if (pageId) await admin.gql("mutation ($id: ID!) { deleteCMSPage(id: $id) }", { id: pageId }).catch(() => {});
    if (createdPageTypeId) await admin.gql("mutation ($id: ID!) { deleteCMSPageType(id: $id) }", { id: createdPageTypeId }).catch(() => {});
    for (const [path, value] of before) {
      if (value === null) {
        await admin.gql("mutation ($p: String!, $s: ConfigScopeInput) { resetConfigValue(path: $p, scope: $s) { path } }", { p: path, s: scope }).catch(() => {});
      } else {
        await set(path, value).catch(() => {});
      }
    }
    await admin.dispose();
  });

  // An order of the customer's that has shipped - what makes it reviewable
  async function fulfilledOrder(email: string): Promise<{ id: string; number: string }> {
    const found = await admin.gql<{ customersPaged: { items: { id: string }[] } }>("query ($s: String) { customersPaged(search: $s, limit: 1) { items { id } } }", { s: email });
    const made = await admin.gql<{ createDraftOrder: { id: string } }>("mutation ($i: CreateDraftOrderInput!) { createDraftOrder(input: $i) { id } }", {
      i: { channelId: admin.channelId, customerId: found.customersPaged.items[0]!.id, email, billingAddress: ADDRESS, shippingAddress: ADDRESS, lines: [{ sku, quantity: 1 }] },
    });
    const id = made.createDraftOrder.id;
    let number = "";
    for (const step of ["placeDraftOrder", "confirmOrder", "markProcessing", "fulfillOrder"]) {
      const res = await admin.gql<Record<string, { number: string }>>(`mutation ($id: ID!) { ${step}(id: $id) { number } }`, { id });
      number = res[step]!.number;
    }
    return { id, number };
  }

  // The form asks whatever aspects the channel has: rate every one it shows
  async function rateEverything(form: ReturnType<Page["locator"]>, stars: number) {
    const groups = form.getByRole("radiogroup");
    await expect(groups.first()).toBeVisible();
    for (let i = 0; i < (await groups.count()); i++) await groups.nth(i).getByRole("radio").nth(stars - 1).click();
  }

  test("a buyer reviews an order, and the page shows it once an admin approves it", async ({ page }) => {
    const { email } = await registerCustomer(page, { email: uniqueEmail("company-review") });
    const order = await fulfilledOrder(email);
    const comment = `Arrived a day early - ${order.number}`;

    await open(page, `/account/orders/${order.id}`);
    const panel = page.locator("#company-review");
    await expect(panel.getByRole("heading", { name: "Review this order" })).toBeVisible();
    // Nothing chosen yet: said in words, and nothing sent
    await panel.getByRole("button", { name: "Submit review" }).click();
    await expect(panel.getByRole("alert")).toHaveText("Choose a rating from 1 to 5 stars.");
    await rateEverything(panel, 4);
    await panel.getByLabel("Your comment").fill(comment);
    await panel.getByRole("button", { name: "Submit review" }).click();
    await expect(panel.getByRole("status")).toHaveText("Thank you. Your review is waiting for approval.");

    // Theirs to change, and where it stands is said
    await page.reload();
    await page.waitForLoadState("networkidle");
    await expect(panel.getByLabel("Your comment")).toHaveValue(comment);
    await expect(panel.getByRole("status")).toContainText("waiting for approval");
    await expect(panel.getByRole("button", { name: "Update review" })).toBeVisible();

    // Pending: the page with the block doesn't show it
    await open(page, `/${slug}`);
    const block = page.locator("#company-reviews");
    await expect(main(page).getByRole("heading", { name: "What our customers say" })).toBeVisible();
    await expect(block.getByText(comment)).toHaveCount(0);
    // Orders are the subject here, so the block offers no form of its own
    await expect(block.getByRole("button", { name: "Write a review" })).toHaveCount(0);

    const queue = await admin.gql<{ companyReviews: { items: { id: string; comment: string }[] } }>(
      "query ($f: CompanyReviewFilter) { companyReviews(filter: $f, limit: 100) { items { id comment } } }",
      { f: { channelId: admin.channelId, status: "PENDING" } },
    );
    const pending = queue.companyReviews.items.find((r) => r.comment === comment);
    expect(pending, "the review waits in the moderation queue").toBeTruthy();
    await admin.gql("mutation ($id: ID!) { approveCompanyReview(id: $id) { id } }", { id: pending!.id });

    // Approved: there on the next look, not when a cache runs out
    await expect(async () => {
      await page.reload();
      await expect(block.getByText(comment)).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 15_000 });
    const card = block.getByRole("article").filter({ hasText: comment });
    await expect(card.getByText("Ana E.")).toBeVisible();
    await expect(card.getByText("Verified buyer")).toBeVisible();
    await expect(card.getByRole("img", { name: "Rated 4 out of 5" })).toBeVisible();
    await expect(block.getByTestId("company-rating")).toBeVisible();
  });

  test("where the company is the subject, a signed-out visitor signs in and lands on the form", async ({ page, browser }) => {
    await set("reviews/company/subject", "company");
    await set("reviews/company/require_purchase", "false");
    // An account that exists, made in a browser of its own
    const other = await browser.newContext();
    const { email } = await registerCustomer(await other.newPage(), { email: uniqueEmail("company-review") });
    await other.close();

    await expect(async () => {
      await open(page, `/${slug}`);
      await expect(page.locator("#company-reviews").getByRole("button", { name: "Write a review" })).toBeVisible({ timeout: 1000 });
    }).toPass({ timeout: 15_000 });
    const block = page.locator("#company-reviews");
    await block.getByRole("button", { name: "Write a review" }).click();
    await block.getByRole("link", { name: "Sign in to write a review" }).click();

    const login = main(page);
    await login.getByLabel("Email", { exact: true }).fill(email);
    await login.getByLabel("Password", { exact: true }).fill(PASSWORD);
    await login.getByRole("button", { name: "Sign in" }).click();

    // Back on the page, with the form already open
    await expect(page).toHaveURL(new RegExp(`/${slug}\\?writeReview=1`));
    await expect(block.getByRole("radiogroup", { name: "Overall rating" })).toBeVisible();
    await rateEverything(block, 5);
    await block.getByRole("button", { name: "Submit review" }).click();
    await expect(block.getByRole("status")).toHaveText("Thank you. Your review is waiting for approval.");
  });
});

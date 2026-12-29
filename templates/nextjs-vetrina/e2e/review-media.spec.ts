import { deflateSync } from "node:zlib";

import { expect, test } from "@playwright/test";

import { adminSession, type Admin } from "./admin";
import { main, open } from "./helpers";

// A shopper's photos on a review, in a real browser: the picker takes ten files and names the one it left out, and a
// review with a photo goes through - the file sent from the page to the object store, and read by the backend when
// the review is submitted
//
// The spec lets a guest review on the dev channel without a purchase and lifts the channel's upload budget, and puts
// all three settings back when it is done. The files it uploads and leaves unsubmitted are swept like any shopper's.
// The review it writes is rejected at the end, which takes its photo off the storefront

// The dev stack signs an upload for the object store at the host's localhost, which in the runner's container is the
// container itself. The browser is told where that name leads; the address it asks for stays as signed
const base = new URL(process.env.E2E_BASE_URL ?? "http://localhost:3000");
if (base.hostname !== "localhost") {
  test.use({ launchOptions: { args: [`--host-resolver-rules=MAP localhost ${base.hostname}`] } });
}

// Reviewing as a guest, with no order behind it, and with no ceiling on uploads: one run asks for eleven, and the
// channel's thirty an hour would turn the third run away
const SETTINGS = {
  "reviews/policy/require_authentication": "false",
  "reviews/policy/require_verified_purchase": "false",
  "general/security/upload_budget_review_media": "0",
} as const;
type Setting = keyof typeof SETTINGS;

// An 8x8 grey PNG, built here so the backend finds a real picture when it reads the upload
function png(): Buffer {
  const table = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (bytes: Buffer) => {
    let c = 0xffffffff;
    for (const b of bytes) c = table[(c ^ b) & 0xff]! ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type: string, data: Buffer) => {
    const length = Buffer.alloc(4);
    length.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type), data]);
    const sum = Buffer.alloc(4);
    sum.writeUInt32BE(crc(body));
    return Buffer.concat([length, body, sum]);
  };
  const header = Buffer.alloc(13);
  header.writeUInt32BE(8, 0);
  header.writeUInt32BE(8, 4);
  header[8] = 8; // bits a channel
  header[9] = 2; // RGB
  const rows = Buffer.concat(Array.from({ length: 8 }, () => Buffer.concat([Buffer.from([0]), Buffer.alloc(24, 0x80)])));
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", header),
    chunk("IDAT", deflateSync(rows)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

const photo = (name: string) => ({ name, mimeType: "image/png", buffer: png() });

test.describe.configure({ mode: "serial" });

test.describe("review photos", () => {
  let admin: Admin;
  let scope: { kind: "CHANNEL"; channelId: string };
  // What the channel held before the run: its own value, or nothing of its own
  const before = new Map<Setting, string | null>();
  let productId = "";
  let reviewId = "";
  const title = `E2E review ${Date.now().toString(36)}`;

  const set = (path: Setting, value: string) =>
    admin.gql("mutation ($p: String!, $v: String!, $s: ConfigScopeInput) { setConfigValue(path: $p, value: $v, scope: $s) { path } }", { p: path, v: value, s: scope });

  test.beforeAll(async () => {
    admin = await adminSession();
    scope = { kind: "CHANNEL", channelId: admin.channelId };
    for (const path of Object.keys(SETTINGS) as Setting[]) {
      const res = await admin.gql<{ configValue: { value: string; scope: { kind: string } } }>(
        "query ($p: String!, $s: ConfigScopeInput) { configValue(path: $p, scope: $s) { value scope { kind } } }",
        { p: path, s: scope },
      );
      before.set(path, res.configValue.scope.kind === "CHANNEL" ? res.configValue.value : null);
      await set(path, SETTINGS[path]);
    }

    type Listing = { channelId: string; isPublished: boolean };
    const { products } = await admin.gql<{ products: { id: string; listings: Listing[] }[] }>(
      "query ($ch: ID!) { products(channelId: $ch) { id listings { channelId isPublished } } }",
      { ch: admin.channelId },
    );
    const listed = products.find((p) => p.listings.some((l) => l.channelId === admin.channelId && l.isPublished));
    expect(listed, "the dev catalogue needs a product published on the storefront's channel").toBeTruthy();
    productId = listed!.id;
  });

  test.afterAll(async () => {
    if (!admin) return;
    if (reviewId) await admin.gql("mutation ($id: ID!) { rejectReview(id: $id, note: \"storefront browser test\") { id } }", { id: reviewId }).catch(() => {});
    for (const [path, value] of before) {
      if (value === null) {
        await admin.gql("mutation ($p: String!, $s: ConfigScopeInput) { resetConfigValue(path: $p, scope: $s) { path } }", { p: path, s: scope }).catch(() => {});
      } else {
        await set(path, value).catch(() => {});
      }
    }
    await admin.dispose();
  });

  // The backend refuses a review that names an eleventh file. The form used to upload every file picked and fail on
  // submit, with nothing said about a limit
  test("the picker takes ten files and names the one it left out", async ({ page }) => {
    await open(page, `/products/${productId}/review`);
    const form = main(page);
    const picker = form.getByLabel("Photos & videos (optional)");
    await expect(picker).toHaveAccessibleDescription("Up to 10 photos or videos.");

    await picker.setInputFiles(Array.from({ length: 11 }, (_, i) => photo(`e2e-${i + 1}.png`)));
    await expect(form.getByRole("alert")).toHaveText("A review takes up to 10 files. Not added: e2e-11.png");
    await expect(form.locator("ul img")).toHaveCount(10, { timeout: 45_000 });
    await expect(picker).toBeDisabled();
    await expect(picker).toHaveAccessibleDescription("A review takes 10 files, and this one has them. Remove one to add another.");

    await form.getByRole("button", { name: "Remove e2e-1.png" }).click();
    await expect(picker).toBeEnabled();
    await expect(form.getByRole("alert")).toHaveCount(0);
  });

  test("a review with a photo is submitted, and the backend has the photo", async ({ page }) => {
    await open(page, `/products/${productId}/review`);
    const form = main(page);
    await form.getByLabel(/Display name/).fill("E2E shopper");
    await form.getByLabel("Title (optional)").fill(title);
    await form.getByLabel("Your review").fill("Looks like the pictures.");
    // Whatever the store asks: five stars on every rating, yes to every yes-or-no
    for (const star of await form.getByRole("button", { name: "5 stars" }).all()) await star.click();
    for (const yes of await form.getByRole("button", { name: "Yes", exact: true }).all()) await yes.click();

    await form.getByLabel("Photos & videos (optional)").setInputFiles(photo("e2e-review.png"));
    await expect(form.getByRole("img", { name: "e2e-review.png" })).toBeVisible({ timeout: 30_000 });
    await form.getByRole("button", { name: "Submit review" }).click();
    await expect(main(page).getByText(/your review is pending moderation/)).toBeVisible({ timeout: 30_000 });

    type Row = { id: string; title: string; media: { mimeType: string; url: string }[] };
    const { reviews } = await admin.gql<{ reviews: { items: Row[] } }>(
      "query ($f: ReviewFilter) { reviews(filter: $f, limit: 50) { items { id title media { mimeType url } } } }",
      { f: { productId, channelId: admin.channelId, status: ["PENDING"] } },
    );
    const mine = reviews.items.find((r) => r.title === title);
    expect(mine, "the review reached the moderation queue").toBeTruthy();
    reviewId = mine!.id;
    expect(mine!.media.map((m) => m.mimeType)).toEqual(["image/png"]);
    expect(mine!.media[0]!.url).not.toBe("");
  });
});

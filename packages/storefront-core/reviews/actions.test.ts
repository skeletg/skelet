import { beforeEach, describe, expect, it, vi } from "vitest";
import { useTestRequest } from "../testing";

const mocks = vi.hoisted(() => ({ gqlFetch: vi.fn() }));
vi.mock("../graphql", () => ({
  gqlFetch: mocks.gqlFetch,
  GraphQLRequestError: class extends Error { constructor(message: string, readonly errors: unknown[]) { super(message); } },
}));
useTestRequest({});
vi.mock("../auth/session", () => ({ getAccessToken: async () => null }));
vi.mock("../catalog/read", () => ({ getProduct: vi.fn() }));
vi.mock("../locale/read", () => ({ getCurrentLocale: async () => "en" }));
vi.mock("../revalidate", () => ({ revalidatePublicPath: vi.fn() }));

const { requestReviewMediaUploadAction } = await import("./actions");
const { GraphQLRequestError } = await import("../graphql");

const ask = () =>
  requestReviewMediaUploadAction({ productId: "p1", filename: "photo.jpg", mimeType: "image/jpeg", sizeBytes: 10 });
const refuse = (code: string | undefined, message: string) =>
  mocks.gqlFetch.mockRejectedValue(new GraphQLRequestError(message, [{ message, extensions: code ? { code } : {} }]));

beforeEach(() => {
  vi.clearAllMocks();
});

// The form says a refusal by the key it gets back. The backend's sentence for these names content types in English
describe("a review photo the backend will not take an upload for", () => {
  it.each([
    ["MEDIA_INVALID_MIME_TYPE", "fileTypeNotAllowed"],
    ["RATE_LIMITED", "tooManyUploads"],
    ["REVIEW_GUEST_NOT_ALLOWED", "reviewSignInRequired"],
  ])("says %s in the shopper's words", async (code, key) => {
    refuse(code, "review media must be one of image/jpeg, image/png");
    await expect(ask()).resolves.toEqual({ ok: false, error: key });
  });

  it("keeps the backend's text for a refusal it has no words for", async () => {
    refuse("ACME_REVIEW_BLOCKED", "this shop takes no photos today");
    await expect(ask()).resolves.toEqual({ ok: false, error: "this shop takes no photos today" });
  });

  it("answers with where to send the file when the upload is allowed", async () => {
    mocks.gqlFetch.mockResolvedValue({ data: { requestReviewMediaUpload: { assetId: "a1", uploadUrl: "https://store/put", expiresAt: "2026-12-29T12:00:00Z" } } });
    await expect(ask()).resolves.toEqual({ ok: true, assetId: "a1", uploadUrl: "https://store/put", expiresAt: "2026-12-29T12:00:00Z" });
  });
});

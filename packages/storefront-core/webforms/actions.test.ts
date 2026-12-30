import { beforeEach, expect, it, vi } from "vitest";

const gqlFetch = vi.hoisted(() => vi.fn());
vi.mock("../graphql", async (original) => ({ ...(await original<typeof import("../graphql")>()), gqlFetch }));

const { presignWebFormUploadAction, submitWebFormAction } = await import("./actions");
const { BackendUnavailableError, GraphQLRequestError } = await import("../graphql");

const error = vi.spyOn(console, "error").mockImplementation(() => {});
beforeEach(() => {
  vi.clearAllMocks();
});

const answered = (code: string, cls: string, message: string, requestId?: string) =>
  new GraphQLRequestError(message, [{ message, extensions: { code, class: cls, request_id: requestId } }]);
const submit = () => submitWebFormAction({ formId: "f1", values: { name: "Ada" } });
const presign = () => presignWebFormUploadAction({ formId: "f1", fieldKey: "cv", filename: "cv.pdf", contentType: "application/pdf", sizeBytes: 10 });

// A web form's fields and messages are the merchant's, so a refusal is said in the backend's own sentence
it("shows the backend's sentence for a refused form", async () => {
  gqlFetch.mockRejectedValue(answered("WEB_FORM_CLOSED", "CONFLICT", "this form is no longer taking answers"));
  expect(await submit()).toEqual({ ok: false, errors: [{ field: "", message: "this form is no longer taking answers" }] });
  gqlFetch.mockRejectedValue(answered("FILE_TYPE_NOT_ALLOWED", "VALIDATION", "this field takes PDF files only"));
  expect(await presign()).toEqual({ error: "this field takes PDF files only" });
});

// The sentence of a fault is "internal error", which the shopper used to read
it("never shows a fault's sentence, and gives the request id to quote", async () => {
  gqlFetch.mockRejectedValue(answered("INTERNAL", "INTERNAL", "internal error", "req-1"));
  expect(await submit()).toEqual({ ok: false, errors: [{ field: "", message: "Something went wrong. Please try again." }], ref: "req-1" });
  expect(await presign()).toEqual({ error: "Upload could not be prepared.", ref: "req-1" });
  gqlFetch.mockRejectedValue(new BackendUnavailableError("fetch failed", "req-2"));
  expect(await submit()).toMatchObject({ ok: false, ref: "req-2", errors: [{ message: "Something went wrong. Please try again." }] });
  expect(error).not.toHaveBeenCalled();
});

it("logs what did not come from the backend", async () => {
  const bug = new TypeError("values is not iterable");
  gqlFetch.mockRejectedValue(bug);
  expect(await submit()).toEqual({ ok: false, errors: [{ field: "", message: "Something went wrong. Please try again." }] });
  expect(error).toHaveBeenCalledExactlyOnceWith("web form submit failed:", bug);
});

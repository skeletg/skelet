// Custom form (`form` CMS block) submission + presigned file uploads
// File bytes go browser -> object storage directly, never proxied through Next

import { readBackendError } from "../errors/read";
import { gqlFetch, logUnlessBackend } from "../graphql";
import { PresignWebFormUploadDocument, SubmitWebFormDocument } from "./operations.gql";

export type WebFormFile = {
  fieldKey: string;
  objectKey: string;
  name: string;
};

export type WebFormSubmitResult = {
  ok: boolean;
  successMessage?: string | null;
  redirectUrl?: string | null;
  errors: { field: string; message: string }[];
  // The request id to quote, when the form could not be sent and the shopper did nothing wrong
  ref?: string;
};

// A web form answers in sentences, not keys: its fields and their messages are the merchant's. So a refusal is the
// backend's own sentence, and a fault - whose sentence is "internal error" - is the caller's
function refusalOr(context: string, err: unknown, fallback: string): { message: string; ref?: string } {
  logUnlessBackend(context, err);
  const failure = readBackendError(err);
  if (failure && !failure.fault && failure.message) return { message: failure.message };
  return { message: fallback, ref: failure?.requestId };
}

export async function submitWebFormAction(args: {
  formId: string;
  values: Record<string, unknown>;
  files?: WebFormFile[];
  honeypot?: string;
  captchaToken?: string;
}): Promise<WebFormSubmitResult> {
  try {
    const res = await gqlFetch(SubmitWebFormDocument, {
      input: {
        formId: args.formId,
        values: args.values,
        files: args.files ?? [],
        honeypot: args.honeypot ?? "",
        captchaToken: args.captchaToken ?? "",
      },
    });
    const r = res.data.submitWebForm;
    return {
      ok: r.ok,
      successMessage: r.successMessage,
      redirectUrl: r.redirectUrl,
      errors: r.errors ?? [],
    };
  } catch (err) {
    const { message, ref } = refusalOr("web form submit failed", err, "Something went wrong. Please try again.");
    return { ok: false, errors: [{ field: "", message }], ref };
  }
}

export async function presignWebFormUploadAction(args: {
  formId: string;
  fieldKey: string;
  filename: string;
  contentType: string;
  sizeBytes: number;
}): Promise<{ url: string; objectKey: string } | { error: string; ref?: string }> {
  try {
    const res = await gqlFetch(PresignWebFormUploadDocument, args);
    return { url: res.data.presignWebFormUpload.url, objectKey: res.data.presignWebFormUpload.objectKey };
  } catch (err) {
    const { message, ref } = refusalOr("web form upload request failed", err, "Upload could not be prepared.");
    return { error: message, ref };
  }
}

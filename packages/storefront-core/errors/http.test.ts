import { describe, expect, it } from "vitest";

import { httpRefusalOf, refusalMessage, responseRefusalMessage } from "./http";

const refused = { error: { code: "FILE_TOO_LARGE", class: "VALIDATION", message: "body size does not match the signed upload", request_id: "req-1", field: "file" } };
const fault = { error: { code: "INTERNAL", class: "INTERNAL", message: "internal error", request_id: "req-2" } };
const json = (body: unknown, status: number) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

describe("httpRefusalOf", () => {
  it("reads the code, class, message, request id and field", () => {
    expect(httpRefusalOf(refused)).toEqual({ code: "FILE_TOO_LARGE", class: "VALIDATION", message: "body size does not match the signed upload", requestId: "req-1", field: "file" });
  });
  it("is undefined for anything that is not the error body", () => {
    for (const body of [null, undefined, "text", {}, { error: "a sentence" }, { error: { message: "no code" } }, { error: { code: "X" } }]) {
      expect(httpRefusalOf(body)).toBeUndefined();
    }
  });
});

describe("refusalMessage", () => {
  it("gives a refusal's sentence, and none for a fault", () => {
    expect(refusalMessage(refused)).toBe("body size does not match the signed upload");
    expect(refusalMessage(fault)).toBeUndefined();
    expect(refusalMessage({ error: { code: "MEDIA_BUSY", class: "UNAVAILABLE", message: "internal error" } })).toBeUndefined();
  });
  it("still reads a backend that answered the sentence alone", () => {
    expect(refusalMessage({ error: "enter a valid email address" })).toBe("enter a valid email address");
  });
});

describe("responseRefusalMessage", () => {
  it("reads a refused upload's reason off the response", async () => {
    expect(await responseRefusalMessage(json(refused, 413))).toBe("body size does not match the signed upload");
  });
  it("says nothing when the answer is not the backend's to read", async () => {
    expect(await responseRefusalMessage(new Response("<Error><Code>AccessDenied</Code></Error>", { status: 403, headers: { "content-type": "application/xml" } }))).toBeUndefined();
    expect(await responseRefusalMessage(new Response("{nope", { status: 500, headers: { "content-type": "application/json" } }))).toBeUndefined();
    expect(await responseRefusalMessage(json(fault, 500))).toBeUndefined();
    expect(await responseRefusalMessage(new Response("", { status: 502 }))).toBeUndefined();
  });
});

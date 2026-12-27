import { describe, expect, it } from "vitest";

import de from "@/messages/de.json";
import en from "@/messages/en.json";
import { COMPANY_REVIEW_CODE_MESSAGE_KEYS } from "@skelet/storefront-core/company-reviews/codes";
import { REVIEW_CODE_MESSAGE_KEYS } from "@skelet/storefront-core/reviews/codes";

type Messages = { [key: string]: string | Messages };

function keys(messages: Messages, prefix = ""): string[] {
  return Object.entries(messages).flatMap(([k, v]) => (typeof v === "object" ? keys(v, `${prefix}${k}.`) : [`${prefix}${k}`]));
}

function at(messages: Messages, path: string): Messages {
  let node: string | Messages | undefined = messages;
  for (const part of path.split(".")) node = typeof node === "object" ? node[part] : undefined;
  return typeof node === "object" ? node : {};
}

describe("messages", () => {
  // English is the base every locale is laid over and the one t() is typed against, so a key only German has is one
  // nothing can ask for
  it("has no German key English lacks", () => {
    const english = new Set(keys(en));
    expect(keys(de).filter((k) => !english.has(k))).toEqual([]);
  });

  // These are looked up by a value the backend sends - a status, an event kind, a requirement type. A missing one doesn't
  // fail typecheck or fall back to a German sentence, it prints English in the middle of a German page
  it.each(["order.status", "order.paymentStatus", "order.returnStatus", "order.events", "account.subscriptions.status", "checkout.requirements"])(
    "says every %s value in German",
    (namespace) => {
      expect(keys(at(en, namespace)).length).toBeGreaterThan(0);
      expect(keys(at(de, namespace)).sort()).toEqual(keys(at(en, namespace)).sort());
    },
  );

  // The review form says a backend refusal by the key its code maps to. One with no message prints the key itself,
  // and one with no German prints English under a German form
  it.each(["en", "de"] as const)("has %s words for every review refusal", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(REVIEW_CODE_MESSAGE_KEYS.filter((key) => typeof errors[key] !== "string")).toEqual([]);
  });

  // A company review's refusal is worded in the browser from its code, so a code with no words in a shipped language
  // would print its key under the form
  it.each(["en", "de"] as const)("has %s words for every company-review refusal", (locale) => {
    const errors = at(locale === "en" ? en : de, "companyReviews.errors");
    expect(COMPANY_REVIEW_CODE_MESSAGE_KEYS.length).toBeGreaterThan(0);
    expect(COMPANY_REVIEW_CODE_MESSAGE_KEYS.filter((key) => typeof errors[key] !== "string")).toEqual([]);
  });

  // Company reviews are written and read in the shopper's own language: nothing in them falls back to English
  it("says every companyReviews message in German", () => {
    expect(keys(at(en, "companyReviews")).length).toBeGreaterThan(0);
    expect(keys(at(de, "companyReviews")).sort()).toEqual(keys(at(en, "companyReviews")).sort());
  });

  // Reviews are read by shoppers in their own language end to end - the section and the form
  it.each(["product.reviews", "product.reviewForm"])("says every %s message in German", (namespace) => {
    expect(keys(at(en, namespace)).length).toBeGreaterThan(0);
    expect(keys(at(de, namespace)).sort()).toEqual(keys(at(en, namespace)).sort());
  });
});

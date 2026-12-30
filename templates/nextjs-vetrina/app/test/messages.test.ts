import { describe, expect, it } from "vitest";

import de from "@/messages/de.json";
import en from "@/messages/en.json";
import { COMPANY_REVIEW_CODE_MESSAGE_KEYS } from "@skelet/storefront-core/company-reviews/codes";
import { CODE_MESSAGE_KEYS, wordingOf } from "@skelet/storefront-core/errors/codes";
import { SHOPPER_CODES } from "@skelet/storefront-core/errors/codes.gen";
import { INVALIDATED_MESSAGE_KEYS } from "@skelet/storefront-core/promotions/applied-code";
import { REVIEW_CODE_MESSAGE_KEYS } from "@skelet/storefront-core/reviews/codes";
import { UPLOAD_CODE_MESSAGE_KEYS } from "@skelet/storefront-core/uploads/codes";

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

  // Every code the backend lists as one a shopper can be answered with is said here, in each language the template
  // ships. One with no words would be read as its key, and one with no German as English on a German page. A company
  // review's refusals and the assistant's are worded by their own forms, under their own names
  const NAMESPACE = { form: "forms.errors", companyReview: "companyReviews.errors", assistant: "assistant.problems" } as const;
  it.each(["en", "de"] as const)("has %s words for every code a shopper can be answered with", (locale) => {
    const messages = locale === "en" ? en : de;
    expect(SHOPPER_CODES.length).toBeGreaterThan(150);
    const unworded = SHOPPER_CODES.flatMap((code) => {
      const wording = wordingOf(code);
      if (!wording) return [`${code}: no key in the storefront's table`];
      return typeof at(messages, NAMESPACE[wording.said])[wording.key] === "string" ? [] : [`${code}: ${NAMESPACE[wording.said]}.${wording.key} is not in ${locale}.json`];
    });
    expect(unworded).toEqual([]);
  });

  // The same from the table's side: a key it names, for a code that is the checkout's own or a plugin's, has words too
  it.each(["en", "de"] as const)("has %s words for every key the code table names", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(CODE_MESSAGE_KEYS.filter((key) => typeof errors[key] !== "string")).toEqual([]);
  });

  // What a shopper reads when the failure is the shop's, and the line the reference to quote is shown on
  it.each(["en", "de"] as const)("says a fault and an unreachable store in %s", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(typeof errors.serverFault).toBe("string");
    expect(typeof errors.storeUnreachable).toBe("string");
    expect(String(at(en, "errors").ref)).toContain("{digest}");
  });

  // The review form says a backend refusal by the key its code maps to. One with no message prints the key itself,
  // and one with no German prints English under a German form
  it.each(["en", "de"] as const)("has %s words for every review refusal", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(REVIEW_CODE_MESSAGE_KEYS.filter((key) => typeof errors[key] !== "string")).toEqual([]);
  });

  // A refused upload - a review's photo, a product option's file - is said by the key its code maps to, under the
  // review form, the option's file picker and the add-to-cart button alike
  it.each(["en", "de"] as const)("has %s words for every upload refusal", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(UPLOAD_CODE_MESSAGE_KEYS.length).toBeGreaterThan(0);
    expect(UPLOAD_CODE_MESSAGE_KEYS.filter((key) => typeof errors[key] !== "string")).toEqual([]);
  });

  // forms.errors is read by key alone, with nothing to fill a placeholder in: one in a message would print the key
  it.each(["en", "de"] as const)("keeps placeholders out of the %s form errors", (locale) => {
    const errors = at(locale === "en" ? en : de, "forms.errors");
    expect(keys(errors).filter((key) => /[{}]/.test(String(errors[key])))).toEqual([]);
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

  // German had no word about coupons: the form, the applied line and every refusal read English on a German cart
  it("says every cart.coupon message in German", () => {
    expect(keys(at(en, "cart.coupon")).length).toBeGreaterThan(0);
    expect(keys(at(de, "cart.coupon")).sort()).toEqual(keys(at(en, "cart.coupon")).sort());
  });

  // Why a code stopped working arrives as a code and is worded here, in the cart and in the checkout summary. One with
  // no message prints its key, so each language holds all of them - and the general line for a code it does not know
  it.each([
    ["en", "cart.coupon.invalidated"],
    ["de", "cart.coupon.invalidated"],
    ["en", "checkout.invalidated"],
    ["de", "checkout.invalidated"],
  ] as const)("has %s words under %s for every reason a code stops working", (locale, namespace) => {
    const reasons = at(locale === "en" ? en : de, namespace);
    expect(INVALIDATED_MESSAGE_KEYS).toContain("other");
    expect(INVALIDATED_MESSAGE_KEYS.filter((key) => typeof reasons[key] !== "string")).toEqual([]);
  });

  // A coupon the backend refuses is said by a forms.errors key - among them the code reserved for another email, which
  // had none and showed the backend's own text
  it("words every coupon refusal in both languages", () => {
    const coupon = (messages: Messages) => keys(at(messages, "forms.errors")).filter((k) => k.startsWith("coupon")).sort();
    expect(coupon(en)).toContain("couponEmailRestricted");
    expect(coupon(de)).toEqual(coupon(en));
  });

  // The coupon lines of the checkout summary
  it.each(["freeGifts", "freeShip", "discountCode"])("says checkout.%s in German", (key) => {
    expect(typeof at(en, "checkout")[key]).toBe("string");
    expect(typeof at(de, "checkout")[key]).toBe("string");
  });
});

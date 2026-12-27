import { describe, expect, it } from "vitest";

import de from "@/messages/de.json";
import en from "@/messages/en.json";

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
});

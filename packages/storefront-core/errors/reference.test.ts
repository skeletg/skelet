import { expect, it } from "vitest";

import { splitReference, withReference } from "./reference";

it("puts the reference beside its sentence, and only when there is one", () => {
  expect(withReference("serverFault", "req-1")).toEqual(["serverFault", "ref:req-1"]);
  expect(withReference("couponExpired", undefined)).toEqual(["couponExpired"]);
});

it("reads a list back as its messages and its reference", () => {
  expect(splitReference(["serverFault", "ref:req-1"])).toEqual({ messages: ["serverFault"], ref: "req-1" });
  expect(splitReference(["required", "email"])).toEqual({ messages: ["required", "email"], ref: undefined });
  expect(splitReference(["ref:"])).toEqual({ messages: [], ref: undefined });
  expect(splitReference(undefined)).toEqual({ messages: [], ref: undefined });
  expect(splitReference(null)).toEqual({ messages: [], ref: undefined });
});

// What it wrote is what it reads
it("round-trips", () => {
  expect(splitReference(withReference("storeUnreachable", "01JH30C5V2W9K7D4"))).toEqual({ messages: ["storeUnreachable"], ref: "01JH30C5V2W9K7D4" });
});

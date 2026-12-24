import { expect, it } from "vitest";

import { memoryJar, useTestRequest } from "../testing";
import { clearSessionCookies, setSessionCookies } from "./session";

const jar = (initial: Record<string, string>) => {
  const j = memoryJar(initial);
  useTestRequest({ cookies: async () => j });
  return j;
};

// The masquerade marker is what shows the "shopping as" banner. It carries no authority, so it has to leave with the
// session it describes - otherwise the banner sits over the next person's own sign-in on that browser
it("signing out takes the masquerade marker with the session", async () => {
  const j = jar({ storefront_access_token: "a", storefront_refresh_token: "r", storefront_masquerade: "1" });
  await clearSessionCookies();
  expect(j.get("storefront_access_token")).toBeUndefined();
  expect(j.get("storefront_refresh_token")).toBeUndefined();
  expect(j.get("storefront_masquerade")).toBeUndefined();
});

it("signing in replaces a masquerade, marker included", async () => {
  const j = jar({ storefront_access_token: "msq", storefront_masquerade: "1" });
  await setSessionCookies("access", "refresh");
  expect(j.get("storefront_access_token")?.value).toBe("access");
  expect(j.get("storefront_refresh_token")?.value).toBe("refresh");
  expect(j.get("storefront_masquerade")).toBeUndefined();
});

"use server";
import "../setup";

import * as core from "@skelet/storefront-core/catalog/actions";

export type * from "@skelet/storefront-core/catalog/actions";

export async function facetValuesAction(...args: Parameters<typeof core.facetValuesAction>) {
  return core.facetValuesAction(...args);
}

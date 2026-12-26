// Typed RPC entry so the client facet sidebar can reach browseFacetValues - gqlFetch is
// server-only, it reads cookies and sets X-Channel-Id from request context

import type { BrowseProductsQueryVariables } from "./operations.gql";
import { browseFacetValues, type BrowseFacetValuesPage } from "./read";

// The listing a facet belongs to: the query and filter its browseProducts call took, so the
// values come back counted over the same products the grid shows
export type FacetScope = Pick<BrowseProductsQueryVariables, "query" | "filter">;

export type FacetValuesInput = {
  slug: string;
  scope: FacetScope;
  // What the shopper typed into the filter's search box
  search?: string;
  offset?: number;
};

const NONE: BrowseFacetValuesPage = { buckets: [], hasMore: false };
const MAX_SEARCH = 64;
const PAGE = 50;

// Anyone can call an action with anything, so the shape is checked here and the values are
// left to the backend, which clamps the page and refuses a slug that is not a public facet
export async function facetValuesAction(input: FacetValuesInput): Promise<BrowseFacetValuesPage> {
  if (!input || typeof input.slug !== "string" || input.slug === "") return NONE;
  const scope = input.scope && typeof input.scope === "object" ? input.scope : {};
  const filter = scope.filter && typeof scope.filter === "object" ? scope.filter : null;
  const offset = Number.isInteger(input.offset) && (input.offset as number) > 0 ? (input.offset as number) : 0;
  return browseFacetValues({
    slug: input.slug,
    query: typeof scope.query === "string" && scope.query.trim() ? scope.query : null,
    filter,
    search: typeof input.search === "string" ? input.search.trim().slice(0, MAX_SEARCH) : null,
    limit: PAGE,
    offset,
  });
}

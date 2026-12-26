- **A filter with more values than the page carries can be searched and paged.** The storefront API caps each
  facet of `browseProducts` at **Max filter values per facet** (`search/browse/facet_max_values`, 50). A facet the
  cap cut now says so with `BrowseFacet.hasMore`, and the new `browseFacetValues(slug, query, filter, search, limit,
  offset)` returns the rest a page at a time, or only the values whose name contains `search`, counted over the same
  listing. In the Next.js template a capped filter's search box asks the server as the shopper types, and
  **More values** loads the next page.

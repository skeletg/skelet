// Shared chrome for every list page (/products, /search, categories, collections) so
// they stay identical. Caller picks the base filter and forwards searchParams; facet
// selections layer on top and each checkbox is a Link, so the URL drives re-renders
// Page-specific chrome goes in the header/prefix slots, not in here

import { getSiteUrl } from "@skelet/storefront-next/channel/site";
import type { ReactNode } from "react";
import { permanentRedirect } from "next/navigation";
import { getLocale, getTranslations } from "next-intl/server";

import { ViewTransition } from "react";

import { FacetSidebar, type FacetGroupInput } from "./FacetSidebar";
import { Pagination } from "./Pagination";
import { ProductCard } from "./ProductCard";
import { SortSelect } from "./SortSelect";
import {
  browseProducts,
  browseProductsSlim,
  productSortOptions,
  synapseTrackedSlugs,
  type BrowseProductsItem,
  type ProductSummary,
} from "@skelet/storefront-next/catalog/read";
import { LoadMore } from "./LoadMore";
import { getSeoConfig } from "@skelet/storefront-next/config/read";
import { getBrowsePageSize, getPlpPaginationStyle } from "@skelet/storefront-next/config/read";
import type { BrowseProductsQueryVariables } from "@skelet/storefront-core/catalog/operations.gql";
import { joinBasePathWithFilters } from "@skelet/storefront-core/filter-path";
import { hrefForPage, mergeSlices, parsePage, planSlices } from "@skelet/storefront-core/pagination";
import { withLocalePrefix } from "@skelet/storefront-next/locale/path";
import { canonicalPathMapper } from "@skelet/storefront-next/locale/alternates";
import { productHref } from "@skelet/storefront-core/entity-href";
import { itemListJsonLd } from "@skelet/storefront-core/json-ld";
import { JsonLd } from "./JsonLd";
import { LensTrack } from "./LensTrack";
import { AnalyticsEvent } from "./AnalyticsEvent";
import { ItemListEvents } from "./ItemListEvents";
import { ga4Item } from "@skelet/storefront-core/track/items";
import { Slots } from "@/app/plugins/Slots";

type RawSearchParams = Record<string, string | string[] | undefined>;

function describeFilters(
  attributes: { slug: string; values: string[] }[],
  facets: { slug: string; name: string; buckets: { slug: string; value: string }[] }[],
): string {
  if (attributes.length === 0) return "";
  const bySlug = new Map(facets.map((f) => [f.slug, f]));
  return attributes
    .map((a) => {
      const f = bySlug.get(a.slug);
      const label = f?.name ?? a.slug;
      const vals = a.values.map((vs) => f?.buckets.find((b) => b.slug === vs)?.value ?? vs);
      return `${label}: ${vals.join(", ")}`;
    })
    .join(" · ");
}

// The searchParams object back as a query string, repeated keys kept - what the facet links carry
function toQueryString(sp: RawSearchParams): string {
  const qs = new URLSearchParams();
  for (const [k, raw] of Object.entries(sp)) {
    if (raw === undefined) continue;
    for (const v of Array.isArray(raw) ? raw : [raw]) qs.append(k, v);
  }
  return qs.toString();
}

// Query params that are NOT attribute filters
const RESERVED_QUERY_KEYS = new Set(["q", "page"]);

function parseAttributeFilters(
  sp: RawSearchParams,
): { slug: string; values: string[] }[] {
  const out: { slug: string; values: string[] }[] = [];
  for (const [k, raw] of Object.entries(sp)) {
    if (raw === undefined || RESERVED_QUERY_KEYS.has(k)) continue;
    const joined = Array.isArray(raw) ? raw.join(",") : raw;
    const values = joined
      .split(",")
      .map((v) => v.trim())
      .filter(Boolean);
    if (values.length > 0) out.push({ slug: k, values });
  }
  return out;
}

type Props = {
  header?: ReactNode;
  prefix?: ReactNode;
  // shown only when the backend says this listing gets an AI overview
  overview?: ReactNode;
  // Rendered full-width below the sidebar+grid row - the SEO copy block on category/collection pages
  suffix?: ReactNode;
  filter?: BrowseProductsQueryVariables["filter"];
  query?: string;
  // The page's searchParams from Next.js (already awaited)
  searchParams: RawSearchParams;
  // Pages that use path-based filters (category / collection / search) pre-parse the
  // chain and pass it in. When omitted, the shell falls back to query-string filtering
  // - that's the plain path /products and the /[...slug] catch-all still take
  pathFilters?: { slug: string; values: string[] }[];
  pathSort?: string;
  // The /pg/<n> segment, already parsed by the page - the page is part of the path
  // grammar, not a query param
  pathPage?: number;
  basePath?: string;
  limit?: number;
  emptyText?: string;
};

export async function ProductListShell({
  header,
  prefix,
  overview,
  suffix,
  filter,
  query,
  searchParams,
  pathFilters,
  pathSort,
  pathPage,
  basePath,
  limit,
  emptyText,
}: Props) {
  const t = await getTranslations("listing");
  // Page size: caller override wins; otherwise the admin-configured value
  const pageSize = limit ?? (await getBrowsePageSize());
  // Path-based callers feed pathFilters directly; query-based callers (/products today, the [...slug] catch-all when no
  // /f/ marker is present) fall back to parseAttributeFilters on searchParams
  const attributes = pathFilters ?? parseAttributeFilters(searchParams);

  // Sort is encoded as the path segment `/s/<slug>` and parsed by the catch-all pages - read it from the prop, not the
  // query string, so the URL stays canonical with no querystring noise
  const sortSlug = pathSort ?? "";

  const currentPage = pathPage ?? 1;

  // Pager href base: the entity path plus this listing's /f/../v/../s/.. chain - the pager
  // components hang /pg/<n> off the end of it
  const paginationBase = pathFilters
    ? joinBasePathWithFilters(basePath ?? "/", pathFilters, sortSlug)
    : (basePath ?? "/");
  const preservedParams: Record<string, string> = {};
  if (query && query.trim()) preservedParams.q = query.trim();
  if (!pathFilters) {
    for (const f of attributes) {
      preservedParams[f.slug] = [...f.values].sort().join(",");
    }
  }

  // Paging moved from ?page=N into the path (/pg/N) - anything still arriving with the old
  // query param is an external bookmark or a stale index entry, so send it to the canonical
  // path form BEFORE fetching, rather than silently serving page 1 under a duplicate URL
  const legacyPage = parsePage(searchParams);
  if (legacyPage > 1 && basePath) {
    // hrefForPage carries q and friends across, so nothing is dropped by the move
    const target = hrefForPage(paginationBase, preservedParams, legacyPage);
    permanentRedirect(await withLocalePrefix(target, await getLocale()));
  }

  // load_more/hybrid render ?page=N cumulatively (items 1..N, one slice query per page,
  // capped) so the Load more control can be a plain link - past the cap, and always in
  // pagination mode, ?page=N is the classic single window
  const style = await getPlpPaginationStyle();
  const plan =
    style === "pagination"
      ? { cumulative: false as const, offset: (currentPage - 1) * pageSize }
      : planSlices(currentPage, pageSize);
  const offset = plan.cumulative ? 0 : plan.offset;

  const varsFor = (sliceOffset: number) => ({
    query: query && query.trim() ? query : null,
    filter: {
      ...(filter ?? {}),
      attributes: attributes.length > 0 ? attributes : null,
    },
    sort: sortSlug || null,
    limit: pageSize,
    offset: sliceOffset,
  });

  // The offset-0 slice uses the full query: facets aggregate over the whole filtered set,
  // so they're offset-independent and only need fetching once - the slim slices skip them
  const [head, sortOptions, ...restSlices] = await Promise.all([
    browseProducts(varsFor(plan.cumulative ? 0 : plan.offset)),
    productSortOptions(),
    ...(plan.cumulative
      ? plan.offsets.slice(1).map((o) => browseProductsSlim(varsFor(o)))
      : []),
  ]);
  const data = plan.cumulative
    ? {
        ...head.data,
        items: mergeSlices([
          head.data.items,
          ...restSlices.map((s) => s.data.items as typeof head.data.items),
        ]),
      }
    : head.data;

  // Backend returns facets in ascending sortOrder, then name - render in receive order
  // rather than re-sorting locally
  // Identity of "which results are these" - a change here is what the crossfade animates between
  const gridKey = [
    query?.trim() ?? "",
    sortSlug,
    (attributes ?? []).map((a) => `${a.slug}:${a.values.join("+")}`).join(","),
    plan.cumulative ? "" : currentPage,
  ].join("|");

  const facetInputs: FacetGroupInput[] = data.facets.map((f) => ({
    slug: f.slug,
    label: f.name,
    description: f.description,
    defaultCollapsed: f.defaultCollapsed,
    buckets: f.buckets,
    hasMore: f.hasMore,
  }));

  const filterLabel = describeFilters(attributes, data.facets);
  // Stamp affinity signals (attr:<slug>) for any flagged attribute among the active filters - using value labels (not
  // URL slugs) so they aggregate with the PDP-view affinities on the Synapse profile
  const flagged = await synapseTrackedSlugs();
  const affinityProps: Record<string, string> = {};
  for (const a of attributes) {
    if (!flagged.has(a.slug)) continue;
    const facet = data.facets.find((f) => f.slug === a.slug);
    const labels = a.values.map((vs) => facet?.buckets.find((b) => b.slug === vs)?.value ?? vs);
    if (labels.length) affinityProps["attr:" + a.slug] = labels.join(", ");
  }

  // Every PLP (category, collection, search, /products) gets the ItemList through this one
  // shell - each entry pointing at the locale-canonical PDP URL, positions running across pages
  const [canonical, base] = await Promise.all([canonicalPathMapper(), getSiteUrl()]);
  // The list GA4 reports a grid under - the search, or the page's own path, which names a category or collection
  const term = query?.trim() ?? "";
  const path = basePath ?? "/products";
  const list = term ? { id: "search", name: "Search results" } : { id: path, name: path };
  const listItems = data.items.map((p: BrowseProductsItem, i: number) => ga4Item(p, offset + i, list));

  return (
    <main className="mx-auto w-full max-w-8xl px-6 md:px-10 pt-6 pb-14">
      {data.items.length > 0 && (
        <JsonLd data={itemListJsonLd(data.items, (p) => canonical(productHref(p)), offset, base)} />
      )}
      {filterLabel && (
        <LensTrack
          key={filterLabel}
          event="product_filter"
          props={{ filters: filterLabel, ...affinityProps }}
        />
      )}
      {/* The search, to GA4 and to Lens - /search only, keyed on the query so each fires once per term */}
      {term && (
        <>
          <AnalyticsEvent key={`ga4-search:${term.toLowerCase()}`} event="search" payload={{ searchTerm: term }} />
          <LensTrack key={`search:${term.toLowerCase()}`} event="$search" props={{ query: term, results: data.totalCount, ...(data.byMeaningOnly && { byMeaningOnly: true }) }} />
        </>
      )}
      <div className="listing-top">
        {header}
        {prefix}
        {data.aiOverview && overview}
      </div>

      {/* minmax(0, ...) stops intrinsic content pushing a column wider than its track
          The sidebar column only exists when there are facets to put in it: FacetSidebar renders
          NOTHING on a listing with none, and the products section then auto-placed into the 240px
          sidebar track and squashed the whole grid into it */}
      <div
        className={`mt-10 grid grid-cols-1 gap-10 md:items-start ${
          facetInputs.length > 0 ? "md:grid-cols-[minmax(0,240px)_minmax(0,1fr)]" : ""
        }`}
      >
        <FacetSidebar
          facets={facetInputs}
          basePath={basePath}
          pathFilters={pathFilters}
          pathSort={sortSlug}
          currentQuery={toQueryString(searchParams)}
          scope={{ query: varsFor(0).query, filter: varsFor(0).filter }}
          facetRules={await (async () => {
            const seo = await getSeoConfig();
            return { combinations: seo.facetCombinations, minResults: seo.minFacetResults };
          })()}
        />

        <section className="min-w-0">
          <div className="flex flex-wrap items-baseline justify-between gap-4">
            <h2 className="text-sm font-semibold uppercase tracking-wider text-muted-foreground">
              {t("products")}
            </h2>
            <div className="flex items-center gap-4">
              <SortSelect
                options={sortOptions}
                currentSlug={sortSlug}
                basePath={basePath}
                pathFilters={pathFilters}
                currentQuery={toQueryString(searchParams)}
              />
              <p className="text-xs text-muted-foreground">
                {data.totalCount} match{data.totalCount === 1 ? "" : "es"}
              </p>
            </div>
          </div>
          {query && data.byMeaningOnly && data.items.length > 0 && (
            <p className="mt-3 text-sm text-muted-foreground">{t("byMeaningOnly", { query: query.trim() })}</p>
          )}
          {/* Over the results of every category, collection, catalog and search listing */}
          <Slots zone="listing:top" ctx={{ path: basePath, total: data.totalCount, query: query ?? "" }} />
          {data.items.length === 0 ? (
            <p className="mt-3 text-sm text-muted-foreground">{emptyText ?? t("empty")}</p>
          ) : (
            <>
              {/* Re-filtering, re-sorting or paging swaps the grid's contents while everything around
                  it stays put, so it crossfades rather than hard-cutting - "same place, different
                  results". The key is what makes React treat the two grids as an exit/enter pair
                  instead of an in-place update
                  Cumulative load-more is excluded from the key on purpose: it APPENDS to the list, so
                  keying on the page would crossfade rows the shopper is already reading */}
              <ViewTransition
                key={gridKey}
                name="product-grid"
                share="auto"
                enter="auto"
                // Leaving for a PDP must stay the image's moment - without this the grid would
                // animate on that navigation too and compete with the morph
                default="none"
              >
                <ItemListEvents key={gridKey} list={list} currency={data.items[0]?.defaultCurrencyCode ?? ""} items={listItems}>
                  <ul className="mt-4 grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-3">
                    {data.items.map((p: BrowseProductsItem, i: number) => (
                      <li key={p.id} data-item-index={i}>
                        {/* BrowseProductsItem ⊇ ProductSummary at runtime; the
                            generated/hand-written types drift on nested shapes. */}
                        <ProductCard
                          product={p as unknown as ProductSummary}
                          morphToDetail
                        />
                      </li>
                    ))}
                  </ul>
                </ItemListEvents>
              </ViewTransition>
              {(style !== "pagination" && plan.cumulative) && (
                <LoadMore
                  basePath={paginationBase}
                  preservedParams={preservedParams}
                  currentPage={currentPage}
                  pageSize={pageSize}
                  shownCount={data.items.length}
                  totalCount={data.totalCount}
                />
              )}
              {/* hybrid keeps the numbered pager under the button so crawlers and deep
                  links lose nothing; past the cumulative cap load_more degrades to the
                  classic pager too, since a lone Load more would imply state that isn't there */}
              {(style === "pagination" || style === "hybrid" || !plan.cumulative) && (
                <Pagination
                  totalCount={data.totalCount}
                  pageSize={pageSize}
                  currentPage={currentPage}
                  basePath={paginationBase}
                  preservedParams={preservedParams}
                />
              )}
            </>
          )}
        </section>
      </div>

      {suffix}
    </main>
  );
}

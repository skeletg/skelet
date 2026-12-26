import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { renderWithIntl } from "@/app/test/render";

vi.mock("@/app/components/LocaleLink", () => ({
  Link: ({ href, children, ...rest }: { href: string; children: React.ReactNode }) => <a href={href} {...rest}>{children}</a>,
  useRouter: () => ({ push: vi.fn() }),
  usePathname: () => "/tyres",
}));
const facetValuesAction = vi.fn();
vi.mock("@skelet/storefront-next/catalog/actions", () => ({ facetValuesAction: (...a: unknown[]) => facetValuesAction(...a) }));

const { FacetSidebar } = await import("./FacetSidebar");

const bucket = (n: number) => ({ value: `Brand ${n}`, slug: `brand-${n}`, isIndexable: false, count: 100 - n });
const brand = (count: number, hasMore: boolean) => ({
  slug: "brand",
  label: "Brand",
  description: "",
  defaultCollapsed: false,
  buckets: Array.from({ length: count }, (_, i) => bucket(i + 1)),
  hasMore,
});
const scope = { query: null, filter: { categoryId: "c1" } };
const shown = () => screen.getAllByRole("listitem").filter((li) => !li.hidden).map((li) => li.textContent);

beforeEach(() => {
  vi.useFakeTimers();
  facetValuesAction.mockReset();
});
afterEach(() => vi.useRealTimers());

it("searches the server for a capped facet's values and lists what the page never carried", async () => {
  facetValuesAction.mockResolvedValue({ buckets: [bucket(7), { ...bucket(77), value: "Brand 77" }], hasMore: false });
  renderWithIntl(<FacetSidebar facets={[brand(50, true)]} basePath="/tyres" pathFilters={[]} scope={scope} />);

  fireEvent.change(screen.getByRole("searchbox"), { target: { value: "Brand 7" } });
  // Typing is debounced - nothing is asked until the shopper pauses
  expect(facetValuesAction).not.toHaveBeenCalled();
  await act(() => vi.advanceTimersByTimeAsync(300));

  expect(facetValuesAction).toHaveBeenCalledWith({ slug: "brand", scope, search: "brand 7", offset: 0 });
  // Brand 7 was on the page and appears once; Brand 77 is past the cap and only the server knew it
  expect(shown()).toEqual(["Brand 793", "Brand 7723"]);
});

it("pages through the rest of a capped facet from where the page's list ended", async () => {
  facetValuesAction.mockResolvedValueOnce({ buckets: [bucket(50), bucket(51), bucket(52)], hasMore: true });
  facetValuesAction.mockResolvedValueOnce({ buckets: [bucket(53)], hasMore: false });
  renderWithIntl(<FacetSidebar facets={[brand(50, true)]} basePath="/tyres" pathFilters={[]} scope={scope} />);

  expect(shown()).toHaveLength(8);
  fireEvent.click(screen.getByRole("button", { name: "Show more" }));
  expect(shown()).toHaveLength(50);

  await act(async () => fireEvent.click(screen.getByRole("button", { name: "More values" })));
  expect(facetValuesAction).toHaveBeenLastCalledWith({ slug: "brand", scope, search: "", offset: 50 });
  // Brand 50 came back again and is not repeated
  expect(shown()).toHaveLength(52);

  // The next page starts after everything the server has returned, repeats included
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "More values" })));
  expect(facetValuesAction).toHaveBeenLastCalledWith({ slug: "brand", scope, search: "", offset: 53 });
  expect(shown()).toHaveLength(53);
  expect(screen.queryByRole("button", { name: "More values" })).toBeNull();
});

it("starts paging far enough back that a selected value past the cap can't hide one", async () => {
  // 50 from the cap plus the selected value the backend put back - the server's next offset is 50, not 51
  const facet = brand(50, true);
  facet.buckets.push(bucket(90));
  facetValuesAction.mockResolvedValue({ buckets: [], hasMore: false });
  renderWithIntl(<FacetSidebar facets={[facet]} basePath="/tyres" pathFilters={[{ slug: "brand", values: ["brand-90"] }]} scope={scope} />);

  fireEvent.click(screen.getByRole("button", { name: "Show more" }));
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "More values" })));
  expect(facetValuesAction).toHaveBeenLastCalledWith({ slug: "brand", scope, search: "", offset: 50 });
});

it("filters a whole facet on the page and never calls the server", async () => {
  renderWithIntl(<FacetSidebar facets={[brand(20, false)]} basePath="/tyres" pathFilters={[]} scope={scope} />);

  fireEvent.change(screen.getByRole("searchbox"), { target: { value: "brand 2" } });
  await act(() => vi.advanceTimersByTimeAsync(300));
  expect(facetValuesAction).not.toHaveBeenCalled();
  expect(shown()).toEqual(["Brand 298", "Brand 2080"]);
  expect(screen.queryByRole("button", { name: "More values" })).toBeNull();
});

import { revalidateAccount } from "../revalidate";
import {
  AddToWishlistDocument,
  MoveToCartDocument,
  RemoveFromWishlistDocument,
  WishlistProductIdsDocument,
} from "./operations.gql";
import { getCart } from "../cart/read";
import type { Cart } from "../cart/types";
import { gqlFetch } from "../graphql";
import { errorWords } from "../forms/reply";

export async function toggleWishlistAction(
  productId: string,
  add: boolean,
): Promise<{ authed: boolean }> {
  try {
    if (add) {
      await gqlFetch(AddToWishlistDocument, { productId });
    } else {
      await gqlFetch(RemoveFromWishlistDocument, { productId });
    }
    revalidateAccount();
    return { authed: true };
  } catch {
    // UNAUTHENTICATED (guest) or transient failure - client keeps local
    return { authed: false };
  }
}

export async function wishlistIdsAction(): Promise<string[]> {
  try {
    const res = await gqlFetch(WishlistProductIdsDocument, {});
    return res.data.wishlistProductIds;
  } catch {
    return [];
  }
}

// moveToCartAction moves a wishlist item into the cart (add + remove from wishlist). The header's cart badge reads the
// client cart store, not the layout, so the updated cart goes back to the caller instead of revalidating every page. No
// revalidation here either: the caller drops the guest copy of the item before it refreshes, which a refresh riding on
// this response would race
export async function moveToCartAction(
  productId: string,
): Promise<{ ok: boolean; error?: string; ref?: string; cart?: Cart | null }> {
  try {
    await gqlFetch(MoveToCartDocument, { productId });
    return { ok: true, cart: await getCart() };
  } catch (err) {
    // A product that needs options chosen reads as needsOptions, by its code; the backend's own sentence loses the
    // prefix it puts on a refused add
    const { text, ref } = errorWords(err, "moveFailed");
    return { ok: false, error: text.replace(/^add to cart(?: rejected)?:\s*/i, ""), ref };
  }
}

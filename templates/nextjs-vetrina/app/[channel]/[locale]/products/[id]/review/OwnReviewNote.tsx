import { getTranslations } from "next-intl/server";

import type { OwnReview } from "@skelet/storefront-next/reviews/read";

// Above the form when a customer edits their own review: where it stands, and that saving sends it back for approval
export async function OwnReviewNote({ status }: { status: OwnReview["status"] | undefined }) {
  if (!status) return null;
  const t = await getTranslations("product.reviewForm");
  const message =
    status === "APPROVED" ? t("editingApproved") : status === "REJECTED" ? t("editingRejected") : t("editingPending");
  return (
    <p className="mt-4 rounded-md border border-border bg-muted px-4 py-3 text-sm text-muted-foreground">
      {message}
    </p>
  );
}

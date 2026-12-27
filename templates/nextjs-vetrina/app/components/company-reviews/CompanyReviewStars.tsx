import { StarIcon } from "lucide-react";

// A rating out of five as stars, filled to the fraction - 3.5 is three and a half. The wording a screen reader gets is
// the caller's, in the page's language
export function CompanyReviewStars({ value, label, size = "sm" }: { value: number; label: string; size?: "sm" | "lg" }) {
  const pct = Math.max(0, Math.min(100, (value / 5) * 100));
  const star = size === "lg" ? "h-5 w-5" : "h-4 w-4";
  const row = (
    <>
      {[1, 2, 3, 4, 5].map((n) => (
        <StarIcon key={n} className={`${star} shrink-0 fill-current`} strokeWidth={0} aria-hidden="true" />
      ))}
    </>
  );
  return (
    <span role="img" aria-label={label} className="relative inline-flex">
      <span className="flex text-border">{row}</span>
      <span className="absolute inset-y-0 left-0 flex overflow-hidden text-amber-500" style={{ width: `${pct}%` }}>
        {row}
      </span>
    </span>
  );
}

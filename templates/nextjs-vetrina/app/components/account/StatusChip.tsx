import type { ReactNode } from "react";
import { useTranslations } from "next-intl";

// One chip for every order/payment status the account area shows, so the
// list, the overview and the receipt can't drift apart

// The enum as words - what a status reads as when the theme has no wording for it
export function humanizeStatus(status: string) {
  return status.replace(/_/g, " ").toLowerCase();
}

// Where each kind of status keeps its wording in the messages, keyed by the enum value in lower case
const STATUS_MESSAGES = {
  order: "order.status",
  payment: "order.paymentStatus",
  return: "order.returnStatus",
  subscription: "account.subscriptions.status",
} as const;

// A status in the page's language. The backend sends the enum, so printing it showed English on every locale; a value
// the messages don't cover - one a newer backend added - still shows, as the humanized enum
export function StatusText({ kind, status }: { kind: keyof typeof STATUS_MESSAGES; status: string }) {
  const t = useTranslations();
  // An untyped lookup, as in useErrorText: the value is only known at runtime, and t.has is what vets it
  const key = `${STATUS_MESSAGES[kind]}.${status.toLowerCase()}` as Parameters<typeof t>[0];
  return <>{t.has(key) ? t(key) : humanizeStatus(status)}</>;
}

export function StatusChip({
  children,
  tone = "muted",
}: {
  children: ReactNode;
  tone?: "muted" | "positive";
}) {
  return (
    <span
      className={`inline-block whitespace-nowrap rounded-sm px-2.5 py-0.5 text-[0.65rem] font-semibold uppercase tracking-wider ${
        tone === "positive"
          ? "bg-emerald-500/10 text-emerald-700"
          : "bg-muted text-muted-foreground"
      }`}
    >
      {children}
    </span>
  );
}

export function PaymentChip({ status }: { status: string }) {
  return (
    <StatusChip tone={status === "PAID" ? "positive" : "muted"}>
      <StatusText kind="payment" status={status} />
    </StatusChip>
  );
}

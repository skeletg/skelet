// Shared formatting and constants for the Promotions hub and the per-promotion page - a plain
// .ts module with no component exports, so fast-refresh stays happy and both format identically

import { formatCents as formatMoney } from '@/lib/format'

export { CHART_ACCENT as ACCENT } from '@/lib/chart-colors'

// An amount in one currency, as the analytics return money: a figure is a list of these, one per currency the orders were
// placed in. They are never added - a discount in dollars and one in euros do not make a number
export type CurrencyAmount = { currency: string; cents: number }

// A rule's own amount. With the currency of the rule's channel it is money in it; a rule with no channel has none, and
// the amount stays a plain number instead of a guessed "$"
export function formatCents(c: number, currency = ''): string {
  return formatMoney(c, currency)
}

// A figure in one currency reads as money in it, one in several as a figure each. Nothing at all is zero in the currency
// in view - the channel's - or a plain 0 when no single currency is
export function formatAmounts(amounts: readonly CurrencyAmount[], currencyInView = ''): string {
  if (amounts.length === 0) return currencyInView ? formatMoney(0, currencyInView) : '0'
  return amounts.map((a) => formatMoney(a.cents, a.currency)).join(' · ')
}

// The currency a set of figures is in when it is one, null when they are in several or in none - a chart compares
// amounts, so it can only draw the first case
export function soleCurrency(figures: readonly (readonly CurrencyAmount[])[]): string | null {
  const seen = new Set(figures.flatMap((f) => f.map((a) => a.currency)))
  return seen.size === 1 ? [...seen][0] : null
}

export function fmtDay(d: string): string {
  const dt = new Date(`${d}T00:00:00`)
  return Number.isNaN(dt.getTime())
    ? d
    : dt.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

export type DailyPoint = {
  date: string
  redemptionCount: number
  discountByCurrency: readonly CurrencyAmount[]
}

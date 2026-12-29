import type { StockHistoryKind } from '@/graphql/schema.types'

// What a history entry reads as, by the kind of ledger row behind it
export const STOCK_HISTORY_KIND_LABELS: Record<StockHistoryKind, string> = {
  ADJUSTMENT: 'Adjustment',
  TRANSFER_SHIPPED: 'Transfer shipped',
  TRANSFER_RECEIVED: 'Transfer received',
  TRANSFER_CANCELLED: 'Transfer cancelled',
}

// A change always shows which way it went: +3, −2. Zero has no sign
export function signedQuantity(delta: number, formatQty: (n: number) => string): string {
  const size = formatQty(Math.abs(delta))
  if (delta > 0) return `+${size}`
  if (delta < 0) return `−${size}`
  return size
}

import type { InventoryTransferFilter, InventoryTransferStatus } from '@/graphql/schema.types'
import { TRANSFER_STATUSES } from './transfer-status'

// The transfer table's filters as the list query takes them. They come out of the URL, so anything that isn't a list
// of strings - or a status that doesn't exist - is dropped rather than sent
export function transferFiltersForQuery(filters: { id: string; value: unknown }[]): InventoryTransferFilter {
  const strings = (id: string) => {
    const raw = filters.find((filter) => filter.id === id)?.value
    return Array.isArray(raw) ? raw.filter((value): value is string => typeof value === 'string' && value !== '') : []
  }
  return {
    statuses: strings('status').filter((value): value is InventoryTransferStatus => TRANSFER_STATUSES.includes(value as InventoryTransferStatus)),
    sourceLocationIds: strings('source'),
    destinationLocationIds: strings('destination'),
  }
}

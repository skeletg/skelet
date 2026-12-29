import type { InventoryTransferStatus } from '@/graphql/schema.types'

// In the order a transfer goes through them
export const TRANSFER_STATUSES: InventoryTransferStatus[] = ['DRAFT', 'IN_TRANSIT', 'RECEIVED', 'CANCELLED']

export const TRANSFER_STATUS_LABELS: Record<InventoryTransferStatus, string> = {
  DRAFT: 'Draft',
  IN_TRANSIT: 'In transit',
  RECEIVED: 'Received',
  CANCELLED: 'Cancelled',
}

// What flat mode does to transfers, said on both transfer pages
export const FLAT_MODE_TRANSFERS =
  "Transfers move stock between locations, which flat mode doesn't use. What is here stays readable, and a transfer can still be cancelled - but none can be created, shipped or received until you switch back to multi-location mode under Settings → Inventory."

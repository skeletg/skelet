import { Badge } from '@/components/ui/badge'
import type { InventoryTransferStatus } from '@/graphql/schema.types'
import { TRANSFER_STATUS_LABELS } from './transfer-status'

// State tokens only: on its way is info, arrived is success, and the two with no stock moving are muted
export function TransferStatusBadge({ status }: { status: InventoryTransferStatus }) {
  const label = TRANSFER_STATUS_LABELS[status]
  if (status === 'IN_TRANSIT') return <Badge variant="info">{label}</Badge>
  if (status === 'RECEIVED') return <Badge variant="success">{label}</Badge>
  return (
    <Badge variant="outline" className="text-muted-foreground">
      {label}
    </Badge>
  )
}

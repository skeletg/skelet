import { useMemo } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@apollo/client/react'
import { useDebounced } from '@/shared/hooks/useDebounced'
import { type ColumnDef } from '@/components/data-table/tanstack'
import { PlusIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DataTable, useListUrlState } from '@/components/data-table'
import { usePermissions } from '@/shared/auth/usePermissions'
import { formatDateTime } from '@/lib/format'
import type { InventoryTransferStatus } from '@/graphql/schema.types'
import { FlatModeDormancyBanner } from './FlatModeDormancyBanner'
import { InventoryLocationOptionsDocument, InventoryModeDocument, InventoryTransfersPagedDocument } from './Inventory.gql'
import { transferFiltersForQuery } from './transfer-filters'
import { FLAT_MODE_TRANSFERS, TRANSFER_STATUSES, TRANSFER_STATUS_LABELS } from './transfer-status'
import { TransferStatusBadge } from './TransferStatusBadge'

type TransferRow = {
  id: string
  number: string
  status: InventoryTransferStatus
  source: string
  destination: string
  lineCount: number
  createdAt: string
  shippedAt: string | null
  receivedAt: string | null
}

// Inventory → Transfers: every transfer, newest first. Paging, search and the three filters run on the server
export function InventoryTransfersList() {
  // URL-backed, so a filtered view survives navigation and can be pasted to someone else
  const {
    globalFilter: search,
    setGlobalFilter: setSearch,
    columnFilters,
    setColumnFilters,
    pagination,
    setPagination,
  } = useListUrlState()
  const debouncedSearch = useDebounced(search.trim(), 300)
  const filter = useMemo(() => transferFiltersForQuery(columnFilters), [columnFilters])
  const navigate = useNavigate()

  const { has } = usePermissions()
  const canManage = has('inventory.manage')
  const modeQuery = useQuery(InventoryModeDocument, { fetchPolicy: 'cache-first' })
  const isFlatMode = modeQuery.data?.inventoryMode === 'FLAT'

  const { data, loading, error } = useQuery(InventoryTransfersPagedDocument, {
    variables: {
      search: debouncedSearch || null,
      filter,
      limit: pagination.pageSize,
      offset: pagination.pageIndex * pagination.pageSize,
    },
  })
  const rows = useMemo<TransferRow[]>(
    () =>
      (data?.inventoryTransfers ?? []).map((t) => ({
        id: t.id,
        number: t.number,
        status: t.status,
        source: t.source.name,
        destination: t.destination.name,
        lineCount: t.lineCount,
        createdAt: t.createdAt,
        shippedAt: t.shippedAt ?? null,
        receivedAt: t.receivedAt ?? null,
      })),
    [data],
  )
  const totalCount = data?.inventoryTransfersCount ?? 0

  const locationsQuery = useQuery(InventoryLocationOptionsDocument)
  const locationOptions = useMemo(
    () => (locationsQuery.data?.inventoryLocations ?? []).map((l) => ({ value: l.id, label: l.name })),
    [locationsQuery.data],
  )

  // The server orders the list (newest first), so no column sorts on its own
  const columns = useMemo<ColumnDef<TransferRow>[]>(
    () => [
      {
        accessorKey: 'number',
        header: 'Number',
        enableSorting: false,
        cell: ({ row }) => (
          <Link to={`/inventory/transfers/${row.original.id}`} className="font-mono text-xs font-medium hover:underline">
            {row.original.number}
          </Link>
        ),
      },
      { accessorKey: 'source', header: 'From', enableSorting: false },
      { accessorKey: 'destination', header: 'To', enableSorting: false },
      {
        accessorKey: 'status',
        header: 'Status',
        size: 120,
        enableSorting: false,
        cell: ({ row }) => <TransferStatusBadge status={row.original.status} />,
      },
      {
        accessorKey: 'lineCount',
        header: 'Lines',
        size: 70,
        enableSorting: false,
        cell: ({ row }) => <span className="font-mono text-xs">{row.original.lineCount}</span>,
      },
      {
        accessorKey: 'createdAt',
        header: 'Created',
        enableSorting: false,
        cell: ({ row }) => <span className="text-xs text-muted-foreground">{formatDateTime(row.original.createdAt)}</span>,
      },
      {
        accessorKey: 'shippedAt',
        header: 'Shipped',
        enableSorting: false,
        cell: ({ row }) => <span className="text-xs text-muted-foreground">{formatDateTime(row.original.shippedAt)}</span>,
      },
      {
        accessorKey: 'receivedAt',
        header: 'Received',
        enableSorting: false,
        cell: ({ row }) => <span className="text-xs text-muted-foreground">{formatDateTime(row.original.receivedAt)}</span>,
      },
    ],
    [],
  )

  return (
    <div className="grid gap-4">
      <div className="grid gap-1">
        <h1 className="text-2xl font-bold tracking-tight">Transfers</h1>
        <p className="text-sm text-muted-foreground">
          Stock moved from one location to another. Shipping a transfer takes the stock off the source at once;
          it counts at the destination when the transfer is received.
        </p>
      </div>

      <FlatModeDormancyBanner>{FLAT_MODE_TRANSFERS}</FlatModeDormancyBanner>

      <DataTable
        target="inventory.transfers"
        columns={columns}
        data={rows}
        loading={loading && rows.length === 0}
        error={error ? { message: error.message } : null}
        getRowId={(row) => row.id}
        emptyState="No transfers yet."
        searchPlaceholder="Search by number…"
        filters={[
          { column: 'status', title: 'Status', options: TRANSFER_STATUSES.map((value) => ({ value, label: TRANSFER_STATUS_LABELS[value] })) },
          { column: 'source', title: 'From', options: locationOptions },
          { column: 'destination', title: 'To', options: locationOptions },
        ]}
        manual={{
          rowCount: totalCount,
          pagination,
          onPaginationChange: setPagination,
          globalFilter: search,
          onGlobalFilterChange: setSearch,
          columnFilters,
          onColumnFiltersChange: setColumnFilters,
        }}
        toolbarRightSlot={
          canManage && (
            <Button size="sm" disabled={isFlatMode} onClick={() => navigate('/inventory/transfers/new')}>
              <PlusIcon className="size-4" />
              New transfer
            </Button>
          )
        }
      />
    </div>
  )
}

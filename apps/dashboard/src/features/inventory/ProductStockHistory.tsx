import { useId, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@apollo/client/react'
import { type ColumnDef, type PaginationState } from '@/components/data-table/tanstack'
import { DataTable } from '@/components/data-table'
import { formatDateTime } from '@/lib/format'
import type { StockHistoryKind } from '@/graphql/schema.types'
import { ProductStockHistoryDocument } from './Inventory.gql'
import { STOCK_HISTORY_KIND_LABELS, signedQuantity } from './stock-history'

type HistoryRow = {
  id: string
  createdAt: string
  kind: StockHistoryKind
  location: string
  quantityDelta: number
  reason: string
  transfer: { id: string; number: string } | null
  note: string
  actorName: string
}

// How a product's stock was changed by hand and by transfers, newest first, a page at a time. What orders did to it is
// not here - that is the Reserved column above, and each order's own page
//
// The section above remounts this (by key) after a save that changed stock, and every mount asks the server again:
// a transfer shipped from another page has to show up here too
export function ProductStockHistory({ productId, formatQty }: { productId: string; formatQty: (n: number) => string }) {
  const headingId = useId()
  const [pagination, setPagination] = useState<PaginationState>({ pageIndex: 0, pageSize: 10 })
  const { data, loading, error } = useQuery(ProductStockHistoryDocument, {
    variables: { productId, limit: pagination.pageSize, offset: pagination.pageIndex * pagination.pageSize },
    fetchPolicy: 'cache-and-network',
  })
  const rows = useMemo<HistoryRow[]>(
    () =>
      (data?.productStockHistory ?? []).map((e) => ({
        id: e.id,
        createdAt: e.createdAt,
        kind: e.kind,
        location: e.location.name,
        quantityDelta: e.quantityDelta,
        reason: e.reason?.name ?? '',
        transfer: e.transfer ? { id: e.transfer.id, number: e.transfer.number } : null,
        note: e.note,
        actorName: e.actorName ?? '',
      })),
    [data],
  )

  // The server orders the entries (newest first), so no column sorts on its own
  const columns = useMemo<ColumnDef<HistoryRow>[]>(
    () => [
      {
        accessorKey: 'createdAt',
        header: 'Date',
        enableSorting: false,
        cell: ({ row }) => <span className="text-xs whitespace-nowrap text-muted-foreground">{formatDateTime(row.original.createdAt)}</span>,
      },
      {
        accessorKey: 'kind',
        header: 'What',
        enableSorting: false,
        cell: ({ row }) => {
          const { kind, transfer } = row.original
          return (
            <span className="text-sm">
              {STOCK_HISTORY_KIND_LABELS[kind]}
              {transfer && (
                <>
                  {' '}
                  <Link to={`/inventory/transfers/${transfer.id}`} className="font-mono text-xs font-medium hover:underline">
                    {transfer.number}
                  </Link>
                </>
              )}
            </span>
          )
        },
      },
      { accessorKey: 'location', header: 'Location', enableSorting: false },
      {
        accessorKey: 'quantityDelta',
        header: 'Change',
        size: 90,
        enableSorting: false,
        cell: ({ row }) => <span className="font-mono text-sm font-semibold">{signedQuantity(row.original.quantityDelta, formatQty)}</span>,
      },
      { accessorKey: 'reason', header: 'Reason', enableSorting: false },
      {
        accessorKey: 'note',
        header: 'Note',
        enableSorting: false,
        cell: ({ row }) => <span className="text-sm text-muted-foreground">{row.original.note}</span>,
      },
      { accessorKey: 'actorName', header: 'By', enableSorting: false },
    ],
    [formatQty],
  )

  return (
    <div role="group" aria-labelledby={headingId} className="grid gap-2">
      <div className="grid gap-0.5">
        <h4 id={headingId} className="text-sm font-semibold">Stock history</h4>
        <p className="text-xs text-muted-foreground">
          Changes made by hand and by transfers, newest first. What orders reserve and release is not listed.
        </p>
      </div>
      <DataTable
        columns={columns}
        data={rows}
        loading={loading && rows.length === 0}
        error={error ? { message: error.message } : null}
        getRowId={(row) => row.id}
        emptyState="No stock changes yet."
        manual={{
          rowCount: data?.productStockHistoryCount ?? 0,
          pagination,
          onPaginationChange: setPagination,
          globalFilter: '',
          onGlobalFilterChange: () => {},
          columnFilters: [],
          onColumnFiltersChange: () => {},
        }}
      />
    </div>
  )
}

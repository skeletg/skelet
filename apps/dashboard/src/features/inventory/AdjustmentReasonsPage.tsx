import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@apollo/client/react'
import { type ColumnDef } from '@/components/data-table/tanstack'
import { MoreHorizontalIcon, PlusIcon, Trash2Icon } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { DataTable, DataTableColumnHeader, useListUrlState } from '@/components/data-table'
import { ConfirmDialog } from '@/shared/dialogs/ConfirmDialog'
import { usePermissions } from '@/shared/auth/usePermissions'
import { DeleteInventoryAdjustmentReasonDocument, InventoryAdjustmentReasonsDocument } from './Inventory.gql'
import { AdjustmentReasonFormDialog } from './AdjustmentReasonFormDialog'
import type { ExistingReason } from './schemas/adjustment-reason'

// Inventory → Adjustment reasons: the list an admin picks from when they change stock by hand. A list page - a row is
// created and edited in a dialog with its own Save, and deleted behind a confirm
export function AdjustmentReasonsPage() {
  // URL-backed, so a filtered view survives navigation and can be pasted to someone else
  const urlState = useListUrlState()
  const { has } = usePermissions()
  const canManage = has('inventory.manage')

  const { data, loading, error, refetch } = useQuery(InventoryAdjustmentReasonsDocument, {
    variables: { includeInactive: true },
  })
  const rows = useMemo<ExistingReason[]>(
    () =>
      (data?.inventoryAdjustmentReasons ?? []).map((r) => ({
        id: r.id,
        code: r.code,
        name: r.name,
        isActive: r.isActive,
        sortOrder: r.sortOrder,
      })),
    [data],
  )

  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<ExistingReason | null>(null)
  const [confirmingDelete, setConfirmingDelete] = useState<ExistingReason | null>(null)
  const [deleteReason] = useMutation(DeleteInventoryAdjustmentReasonDocument)

  // Throws when the reason is in use - ConfirmDialog stays open and shows why
  async function onConfirmDelete() {
    if (!confirmingDelete) return
    await deleteReason({ variables: { id: confirmingDelete.id } })
    void refetch()
  }

  const columns = useMemo<ColumnDef<ExistingReason>[]>(() => {
    function openEdit(row: ExistingReason) {
      setEditing(row)
      setFormOpen(true)
    }
    const cols: ColumnDef<ExistingReason>[] = [
      {
        accessorKey: 'name',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Name" />,
        cell: ({ row }) =>
          canManage ? (
            <button type="button" className="font-medium hover:underline" onClick={() => openEdit(row.original)}>
              {row.original.name}
            </button>
          ) : (
            <span className="font-medium">{row.original.name}</span>
          ),
      },
      {
        accessorKey: 'code',
        header: 'Code',
        cell: ({ row }) => <code className="font-mono text-xs text-muted-foreground">{row.original.code}</code>,
      },
      {
        accessorKey: 'isActive',
        header: 'Status',
        size: 110,
        cell: ({ row }) => <Badge variant="outline">{row.original.isActive ? 'Active' : 'Inactive'}</Badge>,
      },
      {
        accessorKey: 'sortOrder',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Sort" />,
        size: 70,
      },
    ]
    if (!canManage) return cols
    return [
      ...cols,
      {
        id: 'actions',
        size: 48,
        enableSorting: false,
        enableHiding: false,
        cell: ({ row }) => (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="ghost" size="icon" className="size-8" aria-label={`Actions for ${row.original.name}`}>
                <MoreHorizontalIcon className="size-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => openEdit(row.original)}>Edit</DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => setConfirmingDelete(row.original)}>
                <Trash2Icon className="size-4" />
                Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ),
      },
    ]
  }, [canManage])

  return (
    <div className="grid gap-4">
      <div className="grid gap-1">
        <h1 className="text-2xl font-bold tracking-tight">Adjustment reasons</h1>
        <p className="text-sm text-muted-foreground">
          Why stock was changed by hand: a delivery, a breakage, a recount. An admin picks one when they edit a
          quantity, and when a transfer arrives short. Integrations and stock imports send the code.
        </p>
      </div>

      <DataTable
        target="inventory.adjustment-reasons"
        urlState={urlState}
        columns={columns}
        data={rows}
        loading={loading && rows.length === 0}
        error={error ? { message: error.message } : null}
        getRowId={(row) => row.id}
        emptyState="No adjustment reasons. Stock changes are saved without one."
        searchPlaceholder="Search name or code…"
        initialSorting={[{ id: 'sortOrder', desc: false }]}
        filters={[{ column: 'isActive', title: 'Status', kind: 'boolean', trueLabel: 'Active', falseLabel: 'Inactive' }]}
        toolbarRightSlot={
          canManage && (
            <Button
              size="sm"
              onClick={() => {
                setEditing(null)
                setFormOpen(true)
              }}
            >
              <PlusIcon className="size-4" />
              New reason
            </Button>
          )
        }
      />

      <AdjustmentReasonFormDialog
        open={formOpen}
        onOpenChange={(open) => {
          setFormOpen(open)
          if (!open) setEditing(null)
        }}
        existing={editing}
        onSaved={() => void refetch()}
      />

      <ConfirmDialog
        open={!!confirmingDelete}
        onOpenChange={(open) => !open && setConfirmingDelete(null)}
        title={<>Delete {confirmingDelete?.name}?</>}
        description="It leaves the list and every picker. A reason that a stock change already uses can't be deleted: deactivate it instead."
        confirmLabel="Delete reason"
        busyLabel="Deleting…"
        destructive
        onConfirm={onConfirmDelete}
      />
    </div>
  )
}

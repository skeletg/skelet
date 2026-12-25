import type { ReactNode } from 'react'
import type { ColumnDef, RowData } from '@/components/data-table/tanstack'
import { PluginRender } from '@/plugins/PluginBoundary'
import type { BulkAction } from './BulkActions'
import type { RowAction } from './columns'
import type { ListColumnEntry } from './extensions'

// What a plugin adds to a list runs inside the list's own render: a cell, a header, the test that hides a row action.
// One of them throwing took the Products, Orders or Customers list down with it, core columns and all. Each is fenced
// here, so a broken plugin column is an empty cell and a broken action is a missing menu item - the list stays

function quietly<T>(id: string, what: string, run: () => T, otherwise: T): T {
  try {
    return run()
  } catch (error) {
    console.error(`plugin ${what} "${id}" failed`, error)
    return otherwise
  }
}

// A cell has no room for the boundary's sentence - a dash, with the id on hover
const emptyCell = (id: string) => (
  <span className="text-xs text-muted-foreground" title={`${id} couldn't be shown here`}>
    -
  </span>
)

export function guardedColumn<TData extends RowData>(entry: ListColumnEntry<TData>): ColumnDef<TData, unknown> {
  const { id, column } = entry
  const fenced = <C,>(render: unknown): unknown =>
    typeof render === 'function'
      ? (ctx: C) => <PluginRender id={id} fallback={emptyCell(id)} render={() => (render as (ctx: C) => ReactNode)(ctx)} />
      : render
  const guarded = { ...column, cell: fenced(column.cell), header: fenced(column.header), footer: fenced(column.footer) } as ColumnDef<TData, unknown>
  // The value a column sorts and filters on is read while the table builds its rows, outside any boundary
  if ('accessorFn' in column && typeof column.accessorFn === 'function') {
    const read = column.accessorFn
    Object.assign(guarded, { accessorFn: (row: TData, index: number) => quietly(id, 'column', () => read(row, index), undefined) })
  }
  return guarded
}

export function guardedRowAction<TData extends RowData>(action: RowAction<TData>, key: string): RowAction<TData> {
  const { hidden, to } = action
  return {
    ...action,
    // An action that can't say whether it applies to the row is left out of the row's menu
    hidden: (row) =>
      quietly(
        key,
        'row action',
        () => {
          to?.(row) // asked here too, so a link that can't be built hides the item instead of throwing in the menu
          return hidden?.(row) ?? false
        },
        true,
      ),
    to: to ? (row) => quietly(key, 'row action', () => to(row), '#') : undefined,
  }
}

export function guardedMassAction<TData extends RowData>(action: BulkAction<TData>, key: string): BulkAction<TData> {
  const { disabled, confirm } = action
  const text = <T,>(v: T | ((rows: TData[]) => T), otherwise: T) =>
    typeof v === 'function' ? (rows: TData[]) => quietly(key, 'mass action', () => (v as (rows: TData[]) => T)(rows), otherwise) : v
  return {
    ...action,
    // One that can't say whether it applies to the selection stays disabled
    disabled: disabled ? (rows, scope) => quietly(key, 'mass action', () => disabled(rows, scope), true) : undefined,
    confirm: confirm
      ? { ...confirm, title: text(confirm.title, action.label), description: confirm.description === undefined ? undefined : text<ReactNode>(confirm.description, null) }
      : undefined,
  }
}

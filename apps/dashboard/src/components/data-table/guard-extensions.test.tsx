import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DataTable } from './DataTable'
import { __resetListExtensionsForTests, registerListColumn, registerListMassAction, registerListRowAction } from './extensions'
import { guardedMassAction, guardedRowAction } from './guard-extensions'

vi.mock('@/lib/admin-prefs', () => ({
  usePreference: <T,>(_key: string, fallback: T) => [fallback, () => {}],
  useOptionalPreference: <T,>(_key: string, fallback: T) => fallback,
}))

type Row = { id: string; name: string }
const rows: Row[] = [
  { id: '1', name: 'Ada' },
  { id: '2', name: 'Grace' },
]
const boom = (): never => {
  throw new Error('plugin bug')
}

afterEach(() => {
  __resetListExtensionsForTests()
  vi.restoreAllMocks()
})

// A plugin's column renders inside a core list. One that throws used to take the whole list down through the
// route's error boundary - Products, Orders, Customers
describe('a plugin column that throws', () => {
  it('costs its own cells, and the list with its core columns stays', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    registerListColumn<Row>({ id: 'acme:margin', target: 'customers', column: { id: 'margin', header: 'Margin', cell: boom } })
    render(<DataTable<Row> target="customers" columns={[{ accessorKey: 'name', header: 'Name' }]} data={rows} />)
    expect(screen.getByText('Ada')).toBeDefined()
    expect(screen.getByText('Grace')).toBeDefined()
    expect(screen.getAllByTitle("acme:margin couldn't be shown here")).toHaveLength(2)
  })

  it('survives a header and a value reader that throw too', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    registerListColumn<Row>({ id: 'acme:score', target: 'customers', column: { id: 'score', header: boom, accessorFn: boom, cell: () => 'x' } })
    render(<DataTable<Row> target="customers" columns={[{ accessorKey: 'name', header: 'Name' }]} data={rows} />)
    expect(screen.getByText('Ada')).toBeDefined()
    expect(screen.getAllByText('x')).toHaveLength(2)
  })

  it('leaves a working plugin column exactly as it was', () => {
    registerListColumn<Row>({ id: 'acme:upper', target: 'customers', column: { id: 'upper', header: 'Upper', cell: ({ row }) => row.original.name.toUpperCase() } })
    render(<DataTable<Row> target="customers" columns={[{ accessorKey: 'name', header: 'Name' }]} data={rows} />)
    expect(screen.getByText('ADA')).toBeDefined()
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Name', 'Upper'])
  })
})

describe('a plugin action that throws while the list renders', () => {
  it('leaves a row action out of the menu when it cannot say whether it applies, or where it leads', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(guardedRowAction<Row>({ label: 'Flag', hidden: boom }, 'acme:flag').hidden?.(rows[0])).toBe(true)
    expect(guardedRowAction<Row>({ label: 'Open', to: boom }, 'acme:open').hidden?.(rows[0])).toBe(true)
    expect(guardedRowAction<Row>({ label: 'Open', to: (r) => `/x/${r.id}` }, 'acme:open').hidden?.(rows[0])).toBe(false)
  })

  it('keeps a mass action disabled when it cannot say whether it applies', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const scope = { allMatching: false } as never
    expect(guardedMassAction<Row>({ label: 'Export', perform: async () => {}, disabled: boom }, 'acme:export').disabled?.(rows, scope)).toBe(true)
  })

  it('renders the list with both registered', () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    registerListRowAction<Row>({ id: 'acme:flag', target: 'customers', action: { label: 'Flag', hidden: boom } })
    registerListMassAction<Row>({ id: 'acme:export', target: 'customers', action: { label: 'Export', perform: async () => {}, disabled: boom } })
    render(<DataTable<Row> target="customers" columns={[{ accessorKey: 'name', header: 'Name' }]} data={rows} />)
    expect(screen.getByText('Ada')).toBeDefined()
  })
})

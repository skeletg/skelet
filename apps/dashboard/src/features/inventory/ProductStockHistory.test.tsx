import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, renderPage } from '@/test/page-harness'
import { ProductStockHistory } from './ProductStockHistory'
import { ProductStockHistoryDocument } from './Inventory.gql'
import { signedQuantity } from './stock-history'

// What these pin: each entry reads with its date, what it was, where, which way and how much, why and who - a
// transfer movement links to its transfer, an adjustment with no reason shows none - and the list is asked for a page
// at a time

const place = (id: string, name: string) => ({ __typename: 'InventoryLocation' as const, id, name })
const warehouse = place('loc-1', 'Central warehouse')
const shop = place('loc-2', 'High street shop')
const transfer = { __typename: 'InventoryTransfer' as const, id: 't1', number: 'TR-000007' }

const entry = (id: string, kind: string, location: typeof warehouse, quantityDelta: number, extra: Record<string, unknown> = {}) => ({
  __typename: 'StockHistoryEntry' as const,
  id,
  createdAt: '2026-12-02T10:30:00Z',
  kind,
  location,
  quantityDelta,
  reason: null,
  transfer: null,
  note: '',
  actorName: null,
  ...extra,
})

const entries = [
  entry('h5', 'TRANSFER_CANCELLED', warehouse, 2, { transfer: { ...transfer, id: 't2', number: 'TR-000008' }, actorName: 'Ada Admin' }),
  entry('h4', 'TRANSFER_RECEIVED', shop, 3, { transfer, actorName: 'ERP sync' }),
  entry('h3', 'TRANSFER_SHIPPED', warehouse, -4, { transfer, actorName: 'Ada Admin' }),
  entry('h2', 'ADJUSTMENT', warehouse, -1.5, {
    reason: { __typename: 'InventoryAdjustmentReason', id: 'r2', code: 'damaged', name: 'Damaged' },
    note: 'crushed in the stockroom',
    actorName: 'Ada Admin',
  }),
  // Made before reasons existed, by nobody the ledger recorded
  entry('h1', 'ADJUSTMENT', warehouse, 20),
]

const formatQty = (n: number) => String(n)

function renderHistory(pages: { rows: typeof entries; count: number }, onRequest = vi.fn()) {
  renderPage({
    path: '/',
    adminId: 'admin-1',
    routes: { '/': <ProductStockHistory productId="p1" formatQty={formatQty} /> },
    mocks: [
      {
        request: { query: ProductStockHistoryDocument, variables: captureInput(onRequest) },
        result: { data: { productStockHistory: pages.rows, productStockHistoryCount: pages.count } },
        maxUsageCount: 5,
      },
    ],
  })
  return onRequest
}

// A row's cells as text, the date left out - it follows the machine's timezone
const cellsOf = (row: HTMLElement) =>
  within(row)
    .getAllByRole('cell')
    .slice(1)
    .map((c) => c.textContent?.replace(/\s+/g, ' ').trim())

afterEach(() => localStorage.clear())

describe('ProductStockHistory', () => {
  it('reads each entry with what it was, where, how much, why and who', async () => {
    renderHistory({ rows: entries, count: 5 })
    await screen.findByText('Damaged', {}, SLOW)
    const rows = screen.getAllByRole('row').slice(1)
    expect(rows.map(cellsOf)).toEqual([
      ['Transfer cancelled TR-000008', 'Central warehouse', '+2', '', '', 'Ada Admin'],
      ['Transfer received TR-000007', 'High street shop', '+3', '', '', 'ERP sync'],
      ['Transfer shipped TR-000007', 'Central warehouse', '−4', '', '', 'Ada Admin'],
      ['Adjustment', 'Central warehouse', '−1.5', 'Damaged', 'crushed in the stockroom', 'Ada Admin'],
      ['Adjustment', 'Central warehouse', '+20', '', '', ''],
    ])
    // Every row has its date
    for (const row of rows) expect(within(row).getAllByRole('cell')[0].textContent).toMatch(/2026/)
    // A transfer movement leads to its transfer; an adjustment leads nowhere
    expect(screen.getAllByRole('link', { name: 'TR-000007' }).map((a) => a.getAttribute('href'))).toEqual(['/inventory/transfers/t1', '/inventory/transfers/t1'])
    expect(screen.getByRole('link', { name: 'TR-000008' }).getAttribute('href')).toBe('/inventory/transfers/t2')
    expect(within(rows[3]).queryByRole('link')).toBeNull()
  })

  it('asks for a page at a time', async () => {
    const onRequest = renderHistory({ rows: entries, count: 23 })
    await screen.findByText('Damaged', {}, SLOW)
    expect(onRequest).toHaveBeenLastCalledWith({ productId: 'p1', limit: 10, offset: 0 })
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(onRequest).toHaveBeenLastCalledWith({ productId: 'p1', limit: 10, offset: 10 }), SLOW)
  })

  it('says so when nothing was changed yet', async () => {
    renderHistory({ rows: [], count: 0 })
    expect(await screen.findByText('No stock changes yet.', {}, SLOW)).toBeDefined()
  })
})

describe('signedQuantity', () => {
  it('always says which way a change went', () => {
    expect(signedQuantity(3, formatQty)).toBe('+3')
    expect(signedQuantity(-2.5, formatQty)).toBe('−2.5')
    expect(signedQuantity(0, formatQty)).toBe('0')
    // The size is formatted the way the product counts
    expect(signedQuantity(-2, (n) => n.toFixed(2))).toBe('−2.00')
  })
})

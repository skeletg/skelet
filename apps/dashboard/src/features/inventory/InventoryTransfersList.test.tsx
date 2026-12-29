import { screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW, meMock, renderPage } from '@/test/page-harness'
import { InventoryTransfersList } from './InventoryTransfersList'
import { InventoryLocationOptionsDocument, InventoryModeDocument, InventoryTransfersPagedDocument } from './Inventory.gql'

// What these pin: the list asks the server for exactly what the URL's search and filters say, shows what comes back
// with the count, and offers New only to someone who can write - and not in flat mode

const place = (id: string, name: string) => ({ __typename: 'InventoryLocation' as const, id, name })
const transfer = {
  __typename: 'InventoryTransfer' as const,
  id: 't1',
  number: 'TR-000007',
  status: 'IN_TRANSIT' as const,
  lineCount: 3,
  createdAt: '2026-12-01T09:00:00Z',
  shippedAt: '2026-12-02T10:30:00Z',
  receivedAt: null,
  source: place('loc-1', 'Central warehouse'),
  destination: place('loc-2', 'High street shop'),
}

function renderList({
  path = '/inventory/transfers',
  onQuery = vi.fn(),
  mode = 'MULTI_LOCATION',
  me = meMock(),
}: { path?: string; onQuery?: (vars: Record<string, unknown>) => void; mode?: 'MULTI_LOCATION' | 'FLAT'; me?: ReturnType<typeof meMock> } = {}) {
  renderPage({
    path,
    // The table keeps its layout per admin
    adminId: 'admin-1',
    routes: { '/inventory/transfers': <InventoryTransfersList /> },
    mocks: [
      me,
      { request: { query: InventoryModeDocument }, result: { data: { inventoryMode: mode } }, maxUsageCount: 5 },
      {
        request: { query: InventoryLocationOptionsDocument },
        result: {
          data: {
            inventoryLocations: [
              { ...place('loc-1', 'Central warehouse'), isActive: true },
              { ...place('loc-2', 'High street shop'), isActive: true },
            ],
          },
        },
        maxUsageCount: 5,
      },
      {
        request: {
          query: InventoryTransfersPagedDocument,
          variables: (vars: Record<string, unknown>) => {
            onQuery(vars)
            return true
          },
        },
        result: { data: { inventoryTransfers: [transfer], inventoryTransfersCount: 1 } },
        maxUsageCount: 10,
      },
    ],
  })
  return onQuery
}

afterEach(() => localStorage.clear())

describe('InventoryTransfersList', () => {
  it('lists a transfer with where it is going and how far it got', async () => {
    const onQuery = renderList()
    const link = await screen.findByRole('link', { name: 'TR-000007' }, SLOW)
    expect(link.getAttribute('href')).toBe('/inventory/transfers/t1')
    const row = link.closest('tr')!
    expect(within(row).getByText('Central warehouse')).toBeDefined()
    expect(within(row).getByText('High street shop')).toBeDefined()
    expect(within(row).getByText('In transit')).toBeDefined()
    expect(within(row).getByText('3')).toBeDefined()
    // Nothing picked filters nothing
    expect(onQuery).toHaveBeenCalledWith({
      search: null,
      filter: { statuses: [], sourceLocationIds: [], destinationLocationIds: [] },
      limit: 20,
      offset: 0,
    })
  })

  it("asks the server for the URL's search, filters and page", async () => {
    const filters = JSON.stringify([
      { id: 'status', value: ['IN_TRANSIT', 'RECEIVED'] },
      { id: 'source', value: ['loc-1'] },
      { id: 'destination', value: ['loc-2'] },
    ])
    const onQuery = renderList({ path: `/inventory/transfers?q=TR-0000&f=${encodeURIComponent(filters)}&page=2&size=10` })
    await waitFor(
      () =>
        expect(onQuery).toHaveBeenCalledWith({
          search: 'TR-0000',
          filter: { statuses: ['IN_TRANSIT', 'RECEIVED'], sourceLocationIds: ['loc-1'], destinationLocationIds: ['loc-2'] },
          limit: 10,
          offset: 10,
        }),
      SLOW,
    )
  })

  it('offers New transfer only to someone who can write, and not in flat mode', async () => {
    renderList({ me: meMock({ superuser: false, permissions: ['inventory.view'] }) })
    await screen.findByRole('link', { name: 'TR-000007' }, SLOW)
    expect(screen.queryByRole('button', { name: 'New transfer' })).toBeNull()
  })

  it('says what flat mode does and disables New transfer', async () => {
    renderList({ mode: 'FLAT' })
    expect(await screen.findByText(/none can be created, shipped or received/, {}, SLOW)).toBeDefined()
    // The list is still there to read
    expect(await screen.findByRole('link', { name: 'TR-000007' }, SLOW)).toBeDefined()
    await waitFor(() => expect((screen.getByRole('button', { name: 'New transfer' }) as HTMLButtonElement).disabled).toBe(true), SLOW)
  })
})

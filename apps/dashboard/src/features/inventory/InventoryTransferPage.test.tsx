import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, meMock, renderPage } from '@/test/page-harness'
import { InventoryTransferCreatePage, InventoryTransferEditPage } from './InventoryTransferPage'
import {
  CreateInventoryTransferDocument,
  InventoryLocationOptionsDocument,
  InventoryModeDocument,
  InventoryTransferDocument,
  UpdateInventoryTransferDocument,
} from './Inventory.gql'

// The picker is its own page-sized surface with its own tests - here it is a button that hands back two products
vi.mock('@/features/catalog/ProductPickerDialog', () => ({
  ProductPickerDialog: ({ open, onConfirm, onOpenChange, takenIds }: { open: boolean; onConfirm: (picks: unknown[]) => void; onOpenChange: (open: boolean) => void; takenIds: ReadonlySet<string> }) =>
    open ? (
      <button
        type="button"
        data-taken={[...takenIds].join(',')}
        onClick={() => {
          onConfirm([
            { product: { id: 'p8', sku: 'CAP', name: 'Cap' }, extra: null },
            { product: { id: 'p9', sku: 'SOCK', name: null }, extra: null },
          ])
          onOpenChange(false)
        }}
      >
        pick two products
      </button>
    ) : null,
}))

// What these pin, through the real page: a draft's edits light the header Save, the review lists each change by name,
// and the mutation carries only what changed; a transfer in transit takes its note and nothing else; a received one
// is there to read; and a new one is created and opened

const place = (id: string, name: string, isActive = true) => ({ __typename: 'InventoryLocation' as const, id, name, isActive })
const warehouse = place('loc-1', 'Central warehouse')
const shop = place('loc-2', 'High street shop')
const outlet = place('loc-3', 'Outlet', false)

const line = (id: string, productId: string | null, sku: string, productName: string | null, quantity: number, extra: Record<string, unknown> = {}) => ({
  __typename: 'InventoryTransferLine' as const,
  id,
  productId,
  productName,
  sku,
  quantity,
  receivedQuantity: null,
  shortfall: null,
  shortfallNote: '',
  shortfallReason: null,
  ...extra,
})

const event = (action: string, at: string, actorName: string | null) => ({ __typename: 'InventoryTransferEvent' as const, action, at, actorName })

const draft = {
  __typename: 'InventoryTransfer' as const,
  id: 't1',
  number: 'TR-000007',
  status: 'DRAFT',
  note: 'Opening stock',
  createdAt: '2026-12-01T09:00:00Z',
  shippedAt: null,
  receivedAt: null,
  cancelledAt: null,
  source: warehouse,
  destination: shop,
  lines: [line('l1', 'p1', 'TEE-BLUE', 'Blue tee', 3), line('l2', 'p2', 'MUG', 'Mug', 2)],
  events: [event('CREATED', '2026-12-01T09:00:00Z', 'Ada Admin')],
}

type Stored = Omit<typeof draft, 'status' | 'shippedAt' | 'receivedAt'> & { status: string; shippedAt: string | null; receivedAt: string | null }

function renderTransfer(transfer: Stored, { onUpdate = vi.fn(), me = meMock(), mode = 'MULTI_LOCATION' }: { onUpdate?: (input: Record<string, unknown>) => void; me?: ReturnType<typeof meMock>; mode?: string } = {}) {
  renderPage({
    path: '/inventory/transfers/t1',
    adminId: 'admin-1',
    routes: { '/inventory/transfers/:id': <InventoryTransferEditPage /> },
    mocks: [
      me,
      { request: { query: InventoryModeDocument }, result: { data: { inventoryMode: mode } }, maxUsageCount: 5 },
      { request: { query: InventoryLocationOptionsDocument }, result: { data: { inventoryLocations: [warehouse, shop, outlet] } }, maxUsageCount: 5 },
      { request: { query: InventoryTransferDocument, variables: { id: 't1' } }, result: { data: { inventoryTransfer: transfer } }, maxUsageCount: 5 },
      {
        request: { query: UpdateInventoryTransferDocument, variables: captureInput(onUpdate) },
        result: { data: { updateInventoryTransfer: transfer } },
        maxUsageCount: 5,
      },
    ],
  })
  return onUpdate
}

const saveButton = () => screen.getByRole('button', { name: 'Save changes' }) as HTMLButtonElement

beforeAll(() => {
  // Radix Select scrolls the picked option into view, which jsdom has no notion of
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
})
afterEach(() => localStorage.clear())

describe('InventoryTransferPage: a draft', () => {
  it('stages its edits under the header Save and sends only what changed', async () => {
    const onUpdate = renderTransfer(draft)
    const quantity = await screen.findByLabelText('Quantity of TEE-BLUE', {}, SLOW)
    expect(saveButton().disabled).toBe(true)

    fireEvent.change(quantity, { target: { value: '5' } })
    fireEvent.click(screen.getByRole('button', { name: 'Remove MUG' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add products' }))
    // What is already on the transfer is taken in the picker
    const picker = screen.getByRole('button', { name: 'pick two products' })
    expect(picker.getAttribute('data-taken')).toBe('p1')
    fireEvent.click(picker)
    fireEvent.change(await screen.findByLabelText('Quantity of CAP'), { target: { value: '12' } })
    fireEvent.change(screen.getByLabelText('Note'), { target: { value: 'Second delivery' } })

    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    for (const label of ['Note', 'Line · TEE-BLUE · quantity', 'Line · MUG', 'Line · CAP', 'Line · SOCK']) {
      expect(within(dialog).getByText(label)).toBeDefined()
    }
    expect(within(dialog).getByText('12 × Cap')).toBeDefined()
    // A product with no name reads by its SKU
    expect(within(dialog).getByText('1 × SOCK')).toBeDefined()
    // The route was not touched, so it is not in the review
    expect(within(dialog).queryByText('From')).toBeNull()

    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 5 changes/ }))
    await waitFor(
      () =>
        expect(onUpdate).toHaveBeenCalledWith({
          id: 't1',
          note: 'Second delivery',
          lines: [
            { productId: 'p1', quantity: 5 },
            { productId: 'p8', quantity: 12 },
            { productId: 'p9', quantity: 1 },
          ],
        }),
      SLOW,
    )
  })

  it('changes the route, warns about an inactive destination, and refuses the same location twice', async () => {
    const onUpdate = renderTransfer(draft)
    fireEvent.click(await screen.findByRole('combobox', { name: 'To' }, SLOW))
    fireEvent.click(await screen.findByRole('option', { name: 'Outlet (inactive)' }))
    expect(await screen.findByText('Outlet is inactive')).toBeDefined()
    expect(screen.getByText(/can't be sold until the location is active again/)).toBeDefined()

    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('To')).toBeDefined()
    expect(within(dialog).getByText('High street shop')).toBeDefined()
    expect(within(dialog).getByText('Outlet')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith({ id: 't1', destinationLocationId: 'loc-3' }), SLOW)
  })

  it('keeps the review open when a quantity is not more than zero', async () => {
    const onUpdate = renderTransfer(draft)
    fireEvent.change(await screen.findByLabelText('Quantity of TEE-BLUE', {}, SLOW), { target: { value: '0' } })
    expect(await screen.findByText('More than zero')).toBeDefined()
    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    expect(await within(dialog).findByText(/More than zero/)).toBeDefined()
    expect(onUpdate).not.toHaveBeenCalled()
  })

  it('shows a line whose product was deleted, and leaves it out of the form', async () => {
    renderTransfer({ ...draft, lines: [...draft.lines, line('l3', null, 'GONE', null, 4)] })
    const row = (await screen.findByText('GONE', {}, SLOW)).closest('tr')!
    expect(within(row).getByText(/Product deleted/)).toBeDefined()
    expect(within(row).queryByRole('spinbutton')).toBeNull()
    expect(saveButton().disabled).toBe(true)
  })

  it('is read-only without inventory.manage', async () => {
    renderTransfer(draft, { me: meMock({ superuser: false, permissions: ['inventory.view'] }) })
    // RecordFormPage disables the whole form through its fieldset, which the control's own `disabled` does not show
    const quantity = await screen.findByLabelText('Quantity of TEE-BLUE', {}, SLOW)
    expect(quantity.matches(':disabled')).toBe(true)
    expect(screen.getByRole('button', { name: 'Add products' }).matches(':disabled')).toBe(true)
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull()
  })
})

describe('InventoryTransferPage: after it has shipped', () => {
  const inTransit = {
    ...draft,
    status: 'IN_TRANSIT',
    shippedAt: '2026-12-02T10:30:00Z',
    events: [...draft.events, event('SHIPPED', '2026-12-02T10:30:00Z', 'ERP sync')],
  }

  it('keeps only the note editable while in transit', async () => {
    const onUpdate = renderTransfer(inTransit)
    expect(await screen.findByText('In transit', {}, SLOW)).toBeDefined()
    // The route and the lines are fixed
    expect(screen.queryByRole('combobox')).toBeNull()
    expect(screen.queryByRole('spinbutton')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Add products' })).toBeNull()
    expect(screen.getByText('TEE-BLUE')).toBeDefined()

    fireEvent.change(screen.getByLabelText('Note'), { target: { value: 'Left on the 14:00 truck' } })
    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith({ id: 't1', note: 'Left on the 14:00 truck' }), SLOW)
  })

  it('reads back what arrived, what did not and who did each step', async () => {
    renderTransfer({
      ...inTransit,
      status: 'RECEIVED',
      receivedAt: '2026-12-03T08:00:00Z',
      lines: [
        line('l1', 'p1', 'TEE-BLUE', 'Blue tee', 3, { receivedQuantity: 3, shortfall: 0 }),
        line('l2', 'p2', 'MUG', 'Mug', 2, {
          receivedQuantity: 1,
          shortfall: 1,
          shortfallNote: 'one cracked',
          shortfallReason: { __typename: 'InventoryAdjustmentReason', id: 'r2', code: 'damaged', name: 'Damaged' },
        }),
        line('l3', null, 'GONE', null, 4, { receivedQuantity: 0, shortfall: 0 }),
      ],
      events: [...inTransit.events, event('RECEIVED', '2026-12-03T08:00:00Z', null)],
    })
    const mug = (await screen.findByText('MUG', {}, SLOW)).closest('tr')!
    expect(within(mug).getByText('1 short')).toBeDefined()
    expect(within(mug).getByText(/Damaged/)).toBeDefined()
    expect(within(mug).getByText(/one cracked/)).toBeDefined()
    expect(within(screen.getByText('GONE').closest('tr')!).getByText('Product deleted')).toBeDefined()

    const timeline = screen.getByRole('heading', { name: /Timeline/ }).closest('section')!
    expect(within(timeline).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim().replace(/(by [A-Za-z ]+?)?[A-Z][a-z]{2} \d.*$/, '$1'))).toEqual([
      'Created by Ada Admin',
      'Shipped by ERP sync',
      'Received',
    ])
    // Nothing left to change
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull()
    expect(screen.getByLabelText('Note').matches(':disabled')).toBe(true)
  })
})

describe('InventoryTransferPage: a new transfer', () => {
  function renderCreate(onCreate = vi.fn(), mode = 'MULTI_LOCATION') {
    renderPage({
      path: '/inventory/transfers/new',
      adminId: 'admin-1',
      routes: {
        '/inventory/transfers/new': <InventoryTransferCreatePage />,
        '/inventory/transfers/:id': <p>the new transfer's page</p>,
      },
      mocks: [
        meMock(),
        { request: { query: InventoryModeDocument }, result: { data: { inventoryMode: mode } }, maxUsageCount: 5 },
        { request: { query: InventoryLocationOptionsDocument }, result: { data: { inventoryLocations: [warehouse, shop, outlet] } }, maxUsageCount: 5 },
        {
          request: { query: CreateInventoryTransferDocument, variables: captureInput(onCreate) },
          result: { data: { createInventoryTransfer: { __typename: 'InventoryTransfer', id: 't9', number: 'TR-000009' } } },
        },
      ],
    })
    return onCreate
  }

  it('creates the draft and opens it', async () => {
    const onCreate = renderCreate()
    const create = (await screen.findByRole('button', { name: 'Create transfer' }, SLOW)) as HTMLButtonElement
    // Nothing picked yet: the create is refused under the fields it is about
    fireEvent.click(create)
    expect(await screen.findByText('Pick the location the stock leaves')).toBeDefined()
    expect(onCreate).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('combobox', { name: 'From' }))
    fireEvent.click(await screen.findByRole('option', { name: 'Central warehouse' }))
    fireEvent.click(screen.getByRole('combobox', { name: 'To' }))
    fireEvent.click(await screen.findByRole('option', { name: 'Central warehouse' }))
    expect(await screen.findByText('Pick a different location from the one the stock leaves')).toBeDefined()
    fireEvent.click(screen.getByRole('combobox', { name: 'To' }))
    fireEvent.click(await screen.findByRole('option', { name: 'High street shop' }))

    fireEvent.click(screen.getByRole('button', { name: 'Add products' }))
    fireEvent.click(screen.getByRole('button', { name: 'pick two products' }))
    fireEvent.change(await screen.findByLabelText('Quantity of CAP'), { target: { value: '2.5' } })
    fireEvent.change(screen.getByLabelText('Note'), { target: { value: ' Opening stock ' } })

    fireEvent.click(create)
    await screen.findByText("the new transfer's page", {}, SLOW)
    expect(onCreate).toHaveBeenCalledWith({
      sourceLocationId: 'loc-1',
      destinationLocationId: 'loc-2',
      note: 'Opening stock',
      lines: [
        { productId: 'p8', quantity: 2.5 },
        { productId: 'p9', quantity: 1 },
      ],
    })
  })

  it('says why and offers no Create in flat mode', async () => {
    renderCreate(vi.fn(), 'FLAT')
    expect(await screen.findByText(/none can be created, shipped or received/, {}, SLOW)).toBeDefined()
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Create transfer' })).toBeNull(), SLOW)
  })
})

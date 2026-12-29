import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, meMock, renderSection } from '@/test/page-harness'
import { ProductInventorySection } from './ProductInventorySection'
import {
  AdjustInventoryLevelDocument,
  InventoryAdjustmentReasonsDocument,
  InventoryLocationsDocument,
  InventoryModeDocument,
  ProductInventoryDocument,
} from './Inventory.gql'

// What these pin, through the section hosted the way the product page hosts it: a quantity edit opens a reason and a
// note for that location, the confirm dialog shows both beside the quantity, the mutation carries them - and an edit
// with neither sends neither, as it always did

const location = (id: string, slug: string, name: string) => ({
  __typename: 'InventoryLocation' as const,
  id,
  slug,
  name,
  isActive: true,
  storefrontVisible: false,
  type: 'WAREHOUSE' as const,
  line1: '',
  line2: '',
  city: '',
  region: '',
  postalCode: '',
  countryCode: '',
  latitude: null,
  longitude: null,
  timezone: '',
  hours: {},
  email: '',
  phone: '',
  contactName: '',
  externalReference: '',
  pickupEnabled: false,
  pickupInstructions: '',
  metadata: [],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
})
const main = location('loc-1', 'main', 'Main warehouse')
const shop = location('loc-2', 'shop', 'High street shop')

const level = (loc: typeof main, quantity: number) => ({
  __typename: 'InventoryLevel' as const,
  location: { __typename: 'InventoryLocation' as const, id: loc.id, slug: loc.slug, name: loc.name, isActive: true, storefrontVisible: false },
  quantity,
  reservedQuantity: 0,
  available: quantity,
})

const inventory = {
  __typename: 'InventoryItem' as const,
  id: 'item-1',
  tracked: true,
  backorderable: false,
  lowStockThreshold: 0,
  quantity: 0,
  lastSyncedAt: null,
  lastSyncedSource: null,
  levels: [level(main, 20)],
  product: { __typename: 'Product' as const, id: 'p1', url: 'tee', quantityDecimals: 0, quantityStep: 1 },
}

const reason = (id: string, code: string, name: string, sortOrder: number) => ({
  __typename: 'InventoryAdjustmentReason' as const,
  id,
  code,
  name,
  isActive: true,
  sortOrder,
})

function renderInventory(onAdjust = vi.fn(), mode: 'MULTI_LOCATION' | 'FLAT' = 'MULTI_LOCATION') {
  renderSection(<ProductInventorySection productId="p1" />, [
    meMock(),
    { request: { query: ProductInventoryDocument, variables: { productId: 'p1' } }, result: { data: { productInventory: inventory } }, maxUsageCount: 5 },
    { request: { query: InventoryLocationsDocument }, result: { data: { inventoryLocations: [main, shop] } }, maxUsageCount: 5 },
    { request: { query: InventoryModeDocument }, result: { data: { inventoryMode: mode } }, maxUsageCount: 5 },
    {
      request: { query: InventoryAdjustmentReasonsDocument, variables: {} },
      result: { data: { inventoryAdjustmentReasons: [reason('r1', 'received', 'Received from supplier', 10), reason('r2', 'damaged', 'Damaged', 30)] } },
      maxUsageCount: 5,
    },
    {
      request: { query: AdjustInventoryLevelDocument, variables: captureInput(onAdjust) },
      result: {
        data: {
          adjustInventoryLevel: {
            __typename: 'InventoryLevel',
            location: { __typename: 'InventoryLocation', id: main.id, slug: main.slug, name: main.name },
            quantity: 18,
            reservedQuantity: 0,
            available: 18,
          },
        },
      },
      maxUsageCount: 5,
    },
  ])
  return onAdjust
}

// The quantity box of a location's row
async function quantityAt(name: string) {
  const row = (await screen.findByText(name, {}, SLOW)).closest('tr')!
  return within(row).getByRole('spinbutton')
}

const saveButton = () => screen.getByRole('button', { name: 'Save changes' }) as HTMLButtonElement

beforeAll(() => {
  // Radix Select scrolls the picked option into view, which jsdom has no notion of
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, writable: true, value: vi.fn() })
})

describe('ProductInventorySection: why a quantity changed', () => {
  it('stages a reason and a note with the edit, shows them in the review and sends them', async () => {
    const onAdjust = renderInventory()
    const box = await quantityAt('Main warehouse')
    // Nothing to explain until something changes
    expect(screen.queryByRole('combobox', { name: 'Reason for the change at Main warehouse' })).toBeNull()

    fireEvent.change(box, { target: { value: '18' } })
    fireEvent.click(await screen.findByRole('combobox', { name: 'Reason for the change at Main warehouse' }))
    // Only what the list offers: the active reasons, and none
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['No reason', 'Received from supplier', 'Damaged'])
    fireEvent.click(screen.getByRole('option', { name: 'Damaged' }))
    fireEvent.change(screen.getByLabelText('Note for the change at Main warehouse'), { target: { value: ' two crushed in transit ' } })
    // The untouched row asks for nothing
    expect(screen.queryByRole('combobox', { name: 'Reason for the change at High street shop' })).toBeNull()

    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Stock at Main warehouse')).toBeDefined()
    expect(within(dialog).getByText('20')).toBeDefined()
    expect(within(dialog).getByText('18 · Damaged · “two crushed in transit”')).toBeDefined()

    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await waitFor(
      () =>
        expect(onAdjust).toHaveBeenCalledWith({
          productId: 'p1',
          locationId: 'loc-1',
          newQuantity: 18,
          reasonCode: 'damaged',
          note: 'two crushed in transit',
        }),
      SLOW,
    )
  })

  it('sends no reason and no note when neither was given', async () => {
    const onAdjust = renderInventory()
    fireEvent.change(await quantityAt('High street shop'), { target: { value: '5' } })
    await waitFor(() => expect(saveButton().disabled).toBe(false))
    fireEvent.click(saveButton())
    const dialog = await screen.findByRole('alertdialog')
    // A location with no stock yet reads as "-" before, and the bare quantity after
    expect(within(dialog).getByText('Stock at High street shop')).toBeDefined()
    expect(within(dialog).getByText('5')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: /Apply 1 change/ }))
    await waitFor(() => expect(onAdjust).toHaveBeenCalledWith({ productId: 'p1', locationId: 'loc-2', newQuantity: 5 }), SLOW)
  })

  it('drops the reason with the edit when the quantity is typed back', async () => {
    renderInventory()
    const box = await quantityAt('Main warehouse')
    fireEvent.change(box, { target: { value: '18' } })
    fireEvent.click(await screen.findByRole('combobox', { name: 'Reason for the change at Main warehouse' }))
    fireEvent.click(screen.getByRole('option', { name: 'Damaged' }))
    await waitFor(() => expect(saveButton().disabled).toBe(false))

    fireEvent.change(box, { target: { value: '20' } })
    await waitFor(() => expect(saveButton().disabled).toBe(true))
    expect(screen.queryByRole('combobox', { name: 'Reason for the change at Main warehouse' })).toBeNull()
  })

  it('asks for no reason in flat mode, where the one quantity carries none', async () => {
    renderInventory(vi.fn(), 'FLAT')
    const box = await screen.findByLabelText('Quantity', {}, SLOW)
    fireEvent.change(box, { target: { value: '7' } })
    await waitFor(() => expect(saveButton().disabled).toBe(false))
    expect(screen.queryByRole('combobox')).toBeNull()
    expect(screen.queryByPlaceholderText('Note (optional)')).toBeNull()
  })
})

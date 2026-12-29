import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SLOW, captureInput, meMock, renderPage } from '@/test/page-harness'
import { AdjustmentReasonsPage } from './AdjustmentReasonsPage'
import {
  CreateInventoryAdjustmentReasonDocument,
  DeleteInventoryAdjustmentReasonDocument,
  InventoryAdjustmentReasonsDocument,
  UpdateInventoryAdjustmentReasonDocument,
} from './Inventory.gql'

// What these pin: the page lists every reason, inactive ones too; a new one is created from the dialog; an edit can
// rename, reorder and deactivate but never sends a code; a delete the server refuses says why and stays open; and
// without inventory.manage there is nothing to write with

const reason = (id: string, code: string, name: string, sortOrder: number, isActive = true) => ({
  __typename: 'InventoryAdjustmentReason' as const,
  id,
  code,
  name,
  isActive,
  sortOrder,
})
const damaged = reason('r1', 'damaged', 'Damaged', 30)
const retired = reason('r2', 'old_count', 'Old count', 90, false)

const listMock = {
  request: { query: InventoryAdjustmentReasonsDocument, variables: { includeInactive: true } },
  result: { data: { inventoryAdjustmentReasons: [damaged, retired] } },
  maxUsageCount: 5,
}

function renderReasons(mocks: Parameters<typeof renderPage>[0]['mocks'], me = meMock()) {
  renderPage({
    path: '/inventory/adjustment-reasons',
    // The table keeps its layout per admin
    adminId: 'admin-1',
    routes: { '/inventory/adjustment-reasons': <AdjustmentReasonsPage /> },
    mocks: [me, listMock, ...mocks],
  })
}

async function openRowAction(name: string, action: string) {
  // The row menu only renders behind inventory.manage - findBy waits for the grants
  await screen.findByRole('button', { name: `Actions for ${name}` }, SLOW)
  // A late re-render of the row can drop an open menu, so open it until it stays
  await waitFor(() => {
    if (!screen.queryByRole('menuitem', { name: action })) {
      fireEvent.pointerDown(screen.getByRole('button', { name: `Actions for ${name}` }), { button: 0, ctrlKey: false })
    }
    expect(screen.getByRole('menuitem', { name: action })).toBeDefined()
  }, SLOW)
  fireEvent.click(screen.getByRole('menuitem', { name: action }))
}

afterEach(() => localStorage.clear())

describe('AdjustmentReasonsPage', () => {
  it('lists every reason, the inactive ones too', async () => {
    renderReasons([])
    expect(await screen.findByText('Damaged', {}, SLOW)).toBeDefined()
    const row = screen.getByText('Old count').closest('tr')!
    expect(within(row).getByText('old_count')).toBeDefined()
    expect(within(row).getByText('Inactive')).toBeDefined()
  })

  it('creates a reason from the dialog', async () => {
    const onCreate = vi.fn()
    renderReasons([
      {
        request: { query: CreateInventoryAdjustmentReasonDocument, variables: captureInput(onCreate) },
        result: { data: { createInventoryAdjustmentReason: reason('r3', 'sample', 'Sample given away', 0) } },
      },
    ])
    fireEvent.click(await screen.findByRole('button', { name: 'New reason' }, SLOW))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Sample given away' } })
    fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: 'Sample!' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create reason' }))
    expect(await within(dialog).findByText('Lowercase letters, numbers, underscores and hyphens only')).toBeDefined()
    expect(onCreate).not.toHaveBeenCalled()

    fireEvent.change(within(dialog).getByLabelText('Code'), { target: { value: 'sample' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create reason' }))
    await waitFor(() => expect(onCreate).toHaveBeenCalledWith({ code: 'sample', name: 'Sample given away', sortOrder: 0, isActive: true }), SLOW)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull(), SLOW)
  })

  it('renames and deactivates a reason without sending its code', async () => {
    const onUpdate = vi.fn()
    renderReasons([
      {
        request: { query: UpdateInventoryAdjustmentReasonDocument, variables: captureInput(onUpdate) },
        result: { data: { updateInventoryAdjustmentReason: { ...damaged, name: 'Broken', isActive: false } } },
      },
    ])
    fireEvent.click(await screen.findByRole('button', { name: 'Damaged' }, SLOW))
    const dialog = await screen.findByRole('dialog')
    expect((within(dialog).getByLabelText('Code') as HTMLInputElement).disabled).toBe(true)
    fireEvent.change(within(dialog).getByLabelText('Name'), { target: { value: 'Broken' } })
    fireEvent.click(within(dialog).getByLabelText('Active'))
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(onUpdate).toHaveBeenCalledWith({ id: 'r1', name: 'Broken', sortOrder: 30, isActive: false }), SLOW)
  })

  it('deletes a reason, and says why when it is in use', async () => {
    const onDelete = vi.fn()
    renderReasons([
      {
        request: { query: DeleteInventoryAdjustmentReasonDocument, variables: { id: 'r1' } },
        result: { errors: [{ message: 'adjustment reason is used by stock changes - deactivate it instead' }] },
      },
      {
        request: {
          query: DeleteInventoryAdjustmentReasonDocument,
          variables: (vars: Record<string, unknown>) => {
            if (vars.id !== 'r2') return false
            onDelete(vars)
            return true
          },
        },
        result: { data: { deleteInventoryAdjustmentReason: true } },
      },
    ])
    await openRowAction('Damaged', 'Delete')
    const refused = await screen.findByRole('alertdialog')
    fireEvent.click(within(refused).getByRole('button', { name: 'Delete reason' }))
    expect(await within(refused).findByText('adjustment reason is used by stock changes - deactivate it instead', {}, SLOW)).toBeDefined()
    fireEvent.click(within(refused).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull(), SLOW)

    await openRowAction('Old count', 'Delete')
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete reason' }))
    await waitFor(() => expect(onDelete).toHaveBeenCalledWith({ id: 'r2' }), SLOW)
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull(), SLOW)
  })

  it('is read-only without inventory.manage', async () => {
    renderReasons([], meMock({ superuser: false, permissions: ['inventory.view'] }))
    expect(await screen.findByText('Damaged', {}, SLOW)).toBeDefined()
    expect(screen.queryByRole('button', { name: 'New reason' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Actions for Damaged' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Damaged' })).toBeNull()
  })
})

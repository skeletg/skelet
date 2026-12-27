import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, globalScope, meMock, renderPage } from '@/test/page-harness'
import { hasUnsavedChanges, unsavedLabels } from '@/lib/unsaved-changes'
import { CompanyReviewAspects } from './CompanyReviewAspects'
import { CompanyReviewAspectsDocument, SaveCompanyReviewAspectsDocument } from './CompanyReviews.gql'

// What these pin: a channel's aspects are edited as one staged list - nothing is written until the header's Save,
// whose dialog names each change, and confirming sends the whole list once, in order. What the server refuses is
// said in that dialog with the edits kept, staged edits are unsaved work, and with every channel in view the page
// asks for one

const shop = { id: 'c-de', name: 'German store', defaultLocale: 'de', locales: [{ code: 'de' }, { code: 'en' }], isActive: true }
const onShop = {
  ...globalScope,
  channels: [shop],
  scope: { mode: 'CHANNEL' as const, channelId: 'c-de', locale: '' },
  selectedChannel: shop,
  isGlobal: false,
  isChannel: true,
  effectiveChannelId: 'c-de',
}

const label = (locale: string, text: string) => ({ __typename: 'CompanyReviewAspectLabel' as const, locale, label: text })
const aspect = (id: string, labels: ReturnType<typeof label>[], more: { isRequired?: boolean; retiredAt?: string | null; ratingCount?: number; sortOrder: number }) => ({
  __typename: 'CompanyReviewAspect' as const,
  id,
  channelId: 'c-de',
  labels,
  isRequired: false,
  retiredAt: null,
  ratingCount: 0,
  ...more,
})
// Delivery has been rated, support has not
const delivery = aspect('a1', [label('de', 'Lieferung'), label('en', 'Delivery')], { isRequired: true, ratingCount: 12, sortOrder: 0 })
const support = aspect('a2', [label('de', 'Kundenservice')], { sortOrder: 1 })

type Saved = { channelId: string; aspects: unknown[] }

function renderAspects(opts: { scope?: typeof onShop | typeof globalScope; permissions?: string[]; refuse?: string } = {}) {
  const sent: Saved[] = []
  const reads: Record<string, unknown>[] = []
  renderPage({
    path: '/reviews/company/aspects',
    scope: opts.scope ?? onShop,
    routes: { '/reviews/company/aspects': <CompanyReviewAspects /> },
    mocks: [
      opts.permissions ? meMock({ superuser: false, permissions: opts.permissions }) : meMock(),
      {
        request: { query: CompanyReviewAspectsDocument, variables: (v: Record<string, unknown>) => (reads.push(v), true) },
        result: { data: { companyReviewAspects: [delivery, support] } },
        maxUsageCount: 5,
      },
      {
        request: { query: SaveCompanyReviewAspectsDocument, variables: (v: Record<string, unknown>) => (sent.push(v as Saved), true) },
        result: opts.refuse
          ? { errors: [{ message: opts.refuse, extensions: { code: 'COMPANY_REVIEW_ASPECT_IN_USE' } }] }
          : {
              data: {
                saveCompanyReviewAspects: [
                  { ...delivery, labels: [label('de', 'Lieferung'), label('en', 'Shipping')], retiredAt: '2026-02-01T00:00:00Z' },
                  aspect('a3', [label('de', 'Verpackung')], { sortOrder: 1 }),
                  { ...support, isRequired: true, sortOrder: 2 },
                ],
              },
            },
        maxUsageCount: 3,
      },
    ],
  })
  return { sent, reads }
}

const field = (name: string) => screen.findByLabelText(name, {}, SLOW) as Promise<HTMLInputElement>
const rowNames = () => screen.getAllByTestId('aspect-row').map((row) => row.getAttribute('aria-label'))

describe('CompanyReviewAspects', () => {
  it('asks for a channel when every channel is in view', async () => {
    const { reads } = renderAspects({ scope: { ...globalScope, channels: [shop] } })
    expect(await screen.findByText('Pick a shop', {}, SLOW)).toBeDefined()
    expect(screen.getByRole('button', { name: 'German store' })).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
    expect(reads).toEqual([])
  })

  it('stages every edit, names each in the dialog and saves the whole list once', async () => {
    const { sent, reads } = renderAspects()
    // A label per language of the channel, the default one first
    expect((await field('Lieferung: Label in de (default)')).value).toBe('Lieferung')
    expect((await field('Lieferung: Label in en')).value).toBe('Delivery')
    expect((await field('Kundenservice: Label in en')).value).toBe('')
    expect(reads).toEqual([{ channelId: 'c-de' }])
    const save = screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement
    expect(save.disabled).toBe(true)
    expect(hasUnsavedChanges()).toBe(false)

    fireEvent.change(await field('Lieferung: Label in en'), { target: { value: 'Shipping ' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Kundenservice is required' }))
    fireEvent.click(within(screen.getAllByTestId('aspect-row')[0]).getByRole('button', { name: 'Retire' }))
    fireEvent.click(screen.getByRole('button', { name: 'Add aspect' }))
    fireEvent.change(await field('Unnamed aspect: Label in de (default)'), { target: { value: 'Verpackung' } })
    fireEvent.click(screen.getByRole('button', { name: 'Move Verpackung up' }))
    expect(rowNames()).toEqual(['Lieferung', 'Verpackung', 'Kundenservice'])

    // Staged: nothing has been written, and the page says it holds unsaved work
    expect(sent).toEqual([])
    await vi.waitFor(() => expect(hasUnsavedChanges()).toBe(true), SLOW)
    expect(unsavedLabels()).toContain('Company review aspects')
    expect(save.disabled).toBe(false)

    fireEvent.click(save)
    const dialog = await screen.findByRole('alertdialog')
    for (const text of ['Lieferung · label (en)', 'Delivery', 'Shipping', 'Lieferung · retired', 'Kundenservice · required', 'Aspect · Verpackung']) {
      expect(within(dialog).getByText(text, { exact: false }), text).toBeDefined()
    }
    expect(within(dialog).getByText('German store')).toBeDefined()
    // The two that were already there keep their order, so no move is listed
    expect(within(dialog).queryByText(/position$/)).toBeNull()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply 4 changes' }))
    await vi.waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull(), SLOW)
    expect(sent).toEqual([
      {
        channelId: 'c-de',
        aspects: [
          { id: 'a1', labels: [{ locale: 'de', label: 'Lieferung' }, { locale: 'en', label: 'Shipping' }], isRequired: true, retired: true },
          { labels: [{ locale: 'de', label: 'Verpackung' }], isRequired: false, retired: false },
          { id: 'a2', labels: [{ locale: 'de', label: 'Kundenservice' }], isRequired: true, retired: false },
        ],
      },
    ])
    // The page now shows what the server answered with, and nothing is pending
    await vi.waitFor(() => expect(hasUnsavedChanges()).toBe(false), SLOW)
    expect(screen.queryByText('New')).toBeNull()
    expect(within(screen.getAllByTestId('aspect-row')[0]).getByRole('button', { name: 'Restore' })).toBeDefined()
    expect(reads).toEqual([{ channelId: 'c-de' }])
  })

  it('lists a move, and a removal of an aspect nobody has rated', async () => {
    const { sent } = renderAspects()
    await field('Kundenservice: Label in de (default)')
    // Only an aspect without ratings can be removed - a rated one is retired
    expect(screen.queryByRole('button', { name: 'Remove Lieferung' })).toBeNull()
    expect(screen.getByText(/can be retired but not removed/)).toBeDefined()

    fireEvent.click(screen.getByRole('button', { name: 'Move Kundenservice up' }))
    expect(rowNames()).toEqual(['Kundenservice', 'Lieferung'])
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    let dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Kundenservice · position')).toBeDefined()
    expect(within(dialog).getByText('Lieferung · position')).toBeDefined()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await vi.waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull(), SLOW)

    fireEvent.click(screen.getByRole('button', { name: 'Discard changes' }))
    expect(rowNames()).toEqual(['Lieferung', 'Kundenservice'])
    fireEvent.click(screen.getByRole('button', { name: 'Remove Kundenservice' }))
    expect(rowNames()).toEqual(['Lieferung'])
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).getByText('Aspect · Kundenservice')).toBeDefined()
    expect(within(dialog).getByRole('button', { name: 'Apply 1 change' })).toBeDefined()
    expect(sent).toEqual([])
  })

  it('shows what the server refused and keeps the edits', async () => {
    const refusal = "this aspect has ratings and can't be deleted - retire it instead"
    const { sent } = renderAspects({ refuse: refusal })
    fireEvent.click(await screen.findByRole('button', { name: 'Remove Kundenservice' }, SLOW))
    fireEvent.click(screen.getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply 1 change' }))

    expect(await within(dialog).findByText(refusal, {}, SLOW)).toBeDefined()
    expect(sent).toHaveLength(1)
    // Still staged: the row is still gone from the list and the page still holds unsaved work
    expect(rowNames()).toEqual(['Lieferung'])
    expect(hasUnsavedChanges()).toBe(true)
  })

  it('will not save an aspect with no label in the default language, and says so', async () => {
    renderAspects()
    fireEvent.change(await field('Kundenservice: Label in de (default)'), { target: { value: '  ' } })
    expect(await screen.findByText("Needs a label in de, the channel's default language", {}, SLOW)).toBeDefined()
    // Only the field that is wrong is marked
    const marked = screen.getAllByRole('textbox').filter((el) => el.getAttribute('aria-invalid') === 'true')
    expect(marked.map((el) => el.getAttribute('aria-label'))).toEqual(['Unnamed aspect: Label in de (default)'])
    expect((screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('stops offering another aspect once ten are asked', async () => {
    renderAspects()
    await field('Lieferung: Label in de (default)')
    const add = screen.getByRole('button', { name: 'Add aspect' }) as HTMLButtonElement
    for (let i = 0; i < 8; i++) fireEvent.click(add)
    expect(screen.getAllByTestId('aspect-row')).toHaveLength(10)
    expect(add.disabled).toBe(true)
    expect(screen.getByText(/10 are asked already/)).toBeDefined()
    // Retiring one makes room again
    fireEvent.click(within(screen.getAllByTestId('aspect-row')[0]).getByRole('button', { name: 'Retire' }))
    expect(add.disabled).toBe(false)
  })

  it('is read-only without reviews.manage', async () => {
    renderAspects({ permissions: ['reviews.view'] })
    expect((await field('Lieferung: Label in de (default)')).disabled).toBe(true)
    for (const name of ['Save', 'Add aspect', 'Retire', 'Remove Kundenservice', 'Move Kundenservice up']) {
      expect(screen.queryByRole('button', { name })).toBeNull()
    }
    expect((screen.getByRole('checkbox', { name: 'Lieferung is required' }) as HTMLButtonElement).disabled).toBe(true)
  })
})

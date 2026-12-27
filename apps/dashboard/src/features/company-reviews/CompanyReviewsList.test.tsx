import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, globalScope, meMock, renderPage } from '@/test/page-harness'
import { CompanyReviewsList } from './CompanyReviewsList'
import { CompanyReviewsDocument } from './CompanyReviews.gql'

// What these pin: company reviews have a list of their own whose rows say what an admin moderates by, the status,
// rating and language picked reach the server with the page asked for, and the tiles are the server's counts for
// those same filters

const base = {
  __typename: 'CompanyReview' as const,
  status: 'PENDING' as const,
  verifiedBuyer: false,
  orderId: null,
  orderNumber: null,
  submittedAt: '2026-01-01T10:00:00Z',
}
const german = { ...base, id: 'cr-german', channelId: 'c-de', locale: 'de', rating: 2, comment: 'Lieferung kam spät', authorName: 'Jonas M.' }
const english = {
  ...base,
  id: 'cr-english',
  channelId: 'c-us',
  locale: 'en',
  rating: 5,
  comment: 'Fast and friendly',
  authorName: 'Mila J.',
  status: 'APPROVED' as const,
  verifiedBuyer: true,
  orderId: 'o-77',
  orderNumber: 'ORD-1077',
}

const channel = (id: string, name: string, code: string) => ({ id, name, defaultLocale: code, locales: [{ code }], isActive: true })
const twoChannels = { ...globalScope, channels: [channel('c-us', 'US store', 'en'), channel('c-de', 'German store', 'de')] }

function renderList({ path = '/reviews/company', scope = twoChannels, totalCount = 2 } = {}) {
  const requests: Record<string, unknown>[] = []
  renderPage({
    path,
    scope,
    adminId: 'admin-1', // the table keeps its column preferences per admin
    routes: { '/reviews/company': <CompanyReviewsList /> },
    mocks: [
      meMock(),
      {
        request: {
          query: CompanyReviewsDocument,
          variables: (vars: Record<string, unknown>) => {
            requests.push(vars)
            return true
          },
        },
        result: {
          data: {
            companyReviews: {
              __typename: 'CompanyReviewListPage',
              totalCount,
              counts: { __typename: 'CompanyReviewCounts', pending: 31, approved: 12, rejected: 4, total: 47 },
              items: [german, english],
            },
          },
        },
        maxUsageCount: 8,
      },
    ],
  })
  return requests
}

function rowOf(text: string): Promise<HTMLElement> {
  return vi.waitFor(() => {
    const row = screen.getByText(text).closest('tr')
    if (!row) throw new Error(`${text} is not in a table row yet`)
    return row
  }, SLOW)
}

const filtersParam = (filters: { id: string; value: string[] }[]) => encodeURIComponent(JSON.stringify(filters))

describe('CompanyReviewsList', () => {
  it('lists each review with its rating, author, order, channel, language, status and date', async () => {
    const requests = renderList()

    const approved = await rowOf('Fast and friendly')
    expect(within(approved).getByRole('img', { name: '5 out of 5' })).toBeDefined()
    expect(within(approved).getByText('Mila J.')).toBeDefined()
    expect(within(approved).getByLabelText('Verified buyer')).toBeDefined()
    expect(within(approved).getByText('ORD-1077').closest('a')?.getAttribute('href')).toBe('/orders/o-77')
    expect(within(approved).getByText('US store')).toBeDefined()
    expect(within(approved).getByText('en')).toBeDefined()
    expect(within(approved).getByText('Approved')).toBeDefined()
    expect(within(approved).getByText(new Date(english.submittedAt).toLocaleString())).toBeDefined()
    expect(within(approved).getByText('Fast and friendly').closest('a')?.getAttribute('href')).toBe('/reviews/company/cr-english')

    const pending = await rowOf('Lieferung kam spät')
    expect(within(pending).getByRole('img', { name: '2 out of 5' })).toBeDefined()
    expect(within(pending).getByText('German store')).toBeDefined()
    expect(within(pending).getByText('de')).toBeDefined()
    expect(within(pending).getByText('Pending')).toBeDefined()
    expect(within(pending).queryByLabelText('Verified buyer')).toBeNull()
    expect(within(pending).queryAllByRole('link').some((a) => a.getAttribute('href')?.startsWith('/orders/'))).toBe(false)

    // Unfiltered, the channel is left to the header and the first page is asked for
    expect(requests[0].filter).toBeNull()
    expect(requests[0].offset).toBe(0)
    expect(typeof requests[0].limit).toBe('number')
  })

  it('shows the counts the server gave for the same filters', async () => {
    renderList()
    await rowOf('Fast and friendly')
    for (const [label, value] of [['Pending', '31'], ['Approved', '12'], ['Rejected', '4'], ['Total', '47']] as const) {
      const tile = screen.getAllByText(label).map((el) => el.parentElement).find((el) => el?.textContent?.includes(value))
      expect(tile, `${label} tile reading ${value}`).toBeTruthy()
    }
  })

  it('sends the status, rating and language picked, and the page asked for, to the server', async () => {
    const f = filtersParam([
      { id: 'status', value: ['PENDING'] },
      { id: 'rating', value: ['4'] },
      { id: 'locale', value: ['de'] },
    ])
    const requests = renderList({ path: `/reviews/company?f=${f}&page=3&size=10`, totalCount: 47 })
    await rowOf('Fast and friendly')
    expect(requests[0]).toEqual({ filter: { status: 'PENDING', rating: 4, locale: 'de' }, limit: 10, offset: 20 })
    // The tiles are narrowed by rating and language with the rows, and say so
    expect(screen.getByText(/rated 4, written in de/)).toBeDefined()
  })

  it('reaches the next page by asking the server for it', async () => {
    const requests = renderList({ path: '/reviews/company?size=10', totalCount: 47 })
    await rowOf('Fast and friendly')
    expect(requests[0]).toMatchObject({ limit: 10, offset: 0 })
    fireEvent.click(await screen.findByRole('button', { name: 'Next page' }, SLOW))
    await vi.waitFor(() => expect(requests.at(-1)).toMatchObject({ limit: 10, offset: 10 }), SLOW)
  })

  it('never asks for a page larger than the server hands out', async () => {
    const requests = renderList({ path: '/reviews/company?size=500&page=2', totalCount: 470 })
    await rowOf('Fast and friendly')
    expect(requests[0]).toMatchObject({ limit: 100, offset: 100 })
  })

  it('offers a language filter only when the channels in view sell in more than one', async () => {
    renderList()
    await rowOf('Fast and friendly')
    expect(screen.getByRole('button', { name: /Language/ })).toBeDefined()
    expect(screen.getByRole('button', { name: /Status/ })).toBeDefined()
    expect(screen.getByRole('button', { name: /Rating/ })).toBeDefined()
  })

  it('offers no language filter on a channel with one language', async () => {
    const us = channel('c-us', 'US store', 'en')
    renderList({ scope: { ...twoChannels, scope: { mode: 'CHANNEL', channelId: 'c-us', locale: '' }, selectedChannel: us, isGlobal: false, isChannel: true, effectiveChannelId: 'c-us' } })
    await rowOf('Fast and friendly')
    expect(screen.queryByRole('button', { name: /Language/ })).toBeNull()
    expect(screen.getByText(/on US store/)).toBeDefined()
  })
})

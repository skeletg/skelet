import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, globalScope, meMock, renderPage } from '@/test/page-harness'
import { ReviewsList } from './ReviewsList'
import { ReviewCategoriesDocument, ReviewModerationTagsDocument, ReviewsDocument } from './Reviews.gql'

// What these pin: a row says which product the review is about, which channel it was written on
// and in which language, and an unfiltered queue leaves the channel to the header

const base = {
  __typename: 'Review' as const,
  customerId: null,
  isVerifiedPurchase: false,
  status: 'PENDING' as const,
  submittedAt: '2026-01-01T00:00:00Z',
  moderatedAt: null,
  moderatedBy: null,
  moderatorNote: '',
  moderationLabel: '',
  moderationReason: '',
  moderationTags: [],
  categorySlugs: [],
  merchantReply: '',
  merchantReplyAt: null,
  answers: [],
  media: [],
}
const german = { ...base, id: 'rv-german', productId: 'p0987654321', channelId: 'c-de', locale: 'de', title: 'Schnelle Lieferung', body: '' }
const english = { ...base, id: 'rv-english', productId: 'p1234567890', channelId: 'c-us', locale: 'en', title: 'Great tee', body: '' }

const channel = (id: string, name: string, code: string) => ({ id, name, defaultLocale: code, locales: [{ code }], isActive: true })
const scope = { ...globalScope, channels: [channel('c-us', 'US store', 'en'), channel('c-de', 'German store', 'de')] }

function renderList() {
  const requests: Record<string, unknown>[] = []
  renderPage({
    path: '/reviews',
    scope,
    adminId: 'admin-1', // the table keeps its column preferences per admin
    routes: { '/reviews': <ReviewsList /> },
    mocks: [
      meMock(),
      {
        request: {
          query: ReviewsDocument,
          variables: (vars: Record<string, unknown>) => {
            requests.push(vars)
            return true
          },
        },
        result: { data: { reviews: { __typename: 'ReviewListPage', totalCount: 2, items: [german, english] } } },
        maxUsageCount: 5,
      },
      { request: { query: ReviewCategoriesDocument }, result: { data: { reviewCategories: [] } }, maxUsageCount: 3 },
      { request: { query: ReviewModerationTagsDocument }, result: { data: { reviewModerationTags: [] } }, maxUsageCount: 3 },
    ],
  })
  return requests
}

// The table re-renders once its preferences and the lookups land, so the row is read once it has settled
function rowOf(title: string): Promise<HTMLElement> {
  return vi.waitFor(() => {
    const row = screen.getByText(title).closest('tr')
    if (!row) throw new Error(`${title} is not in a table row yet`)
    return row
  }, SLOW)
}

describe('ReviewsList', () => {
  it('says which product each review is about, where it was written and in which language', async () => {
    const requests = renderList()
    const germanRow = await rowOf('Schnelle Lieferung')
    expect(within(germanRow).getByText('German store')).toBeDefined()
    expect(within(germanRow).getByText('de')).toBeDefined()
    expect(within(germanRow).getAllByRole('link').some((a) => a.getAttribute('href') === '/products/p0987654321')).toBe(true)

    const englishRow = await rowOf('Great tee')
    expect(within(englishRow).getByText('US store')).toBeDefined()
    expect(within(englishRow).getByText('en')).toBeDefined()
    expect(within(englishRow).getAllByRole('link').some((a) => a.getAttribute('href') === '/products/p1234567890')).toBe(true)
    // unfiltered: the server decides the channel from the header, the queue adds nothing
    expect(requests[0]).toEqual({ filter: null, limit: 50, offset: 0 })
  })
})

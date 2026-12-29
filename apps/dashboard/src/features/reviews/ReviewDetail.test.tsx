import { fireEvent, screen, within } from '@testing-library/react'
import { useQuery } from '@apollo/client/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { SLOW, meMock, renderPage } from '@/test/page-harness'
import { hasUnsavedChanges, unsavedLabels } from '@/lib/unsaved-changes'
import { ReviewDetail } from './ReviewDetail'
import {
  ApproveReviewDocument,
  ReviewCategoriesDocument,
  ReviewDocument,
  ReviewModerationTagsDocument,
  ReviewsAiStatusDocument,
  ReviewsDocument,
  type ReviewMediaFieldsFragment,
  type ReviewsQueryVariables,
} from './Reviews.gql'
import { reviewMediaFileUrl } from '@/lib/api-endpoint'
import { STORAGE_KEY } from '@/shared/auth/auth'

// What these pin: approving answers with the whole review, so the page updates from the response
// without fetching the review again, and the reviews list is refetched by its generated document -
// whichever copy is mounted, with that copy's own filter and page

const review = {
  __typename: 'Review' as const,
  id: 'rv1',
  productId: 'p1',
  customerId: null,
  channelId: 'c1',
  locale: 'en',
  title: 'Great tee',
  body: 'Soft and fits well',
  isVerifiedPurchase: true,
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

// The pending queue, page two - variables no mutation site could know
const listVariables: ReviewsQueryVariables = { filter: { status: ['PENDING'] }, limit: 20, offset: 20 }

// Stands in for ReviewsList: watches the list under its own variables
function ReviewsListProbe() {
  useQuery(ReviewsDocument, { variables: listVariables })
  return null
}

const recorder = (calls: Record<string, unknown>[]) => (vars: Record<string, unknown>) => {
  calls.push(vars)
  return true
}

function renderReview(shown: typeof review | (Omit<typeof review, 'status' | 'media'> & { status: 'REJECTED'; media: ReviewMediaFieldsFragment[] }) = review) {
  const detailRequests: Record<string, unknown>[] = []
  const listRequests: Record<string, unknown>[] = []
  renderPage({
    path: '/reviews/rv1',
    routes: {
      '/reviews/:id': (
        <>
          <ReviewsListProbe />
          <ReviewDetail />
        </>
      ),
    },
    mocks: [
      meMock(),
      {
        request: { query: ReviewDocument, variables: recorder(detailRequests) },
        result: { data: { review: shown } },
        maxUsageCount: 5,
      },
      {
        request: { query: ReviewsDocument, variables: recorder(listRequests) },
        result: { data: { reviews: { __typename: 'ReviewListPage', totalCount: 0, items: [] } } },
        maxUsageCount: 5,
      },
      {
        request: { query: ApproveReviewDocument, variables: { id: 'rv1', note: null } },
        result: {
          data: {
            approveReview: { ...review, status: 'APPROVED', moderatedAt: '2026-01-02T00:00:00Z', moderatedBy: 'admin-1' },
          },
        },
      },
      { request: { query: ReviewsAiStatusDocument }, result: { data: { aiStatus: { __typename: 'AiStatus', enabled: false } } }, maxUsageCount: 3 },
      { request: { query: ReviewCategoriesDocument }, result: { data: { reviewCategories: [] } }, maxUsageCount: 3 },
      { request: { query: ReviewModerationTagsDocument }, result: { data: { reviewModerationTags: [] } }, maxUsageCount: 3 },
    ],
  })
  return { detailRequests, listRequests }
}

describe('ReviewDetail', () => {
  it('approves from the response and refetches only the mounted list', async () => {
    const { detailRequests, listRequests } = renderReview()
    await vi.waitFor(() => expect(listRequests).toHaveLength(1), SLOW)

    fireEvent.click(await screen.findByRole('button', { name: 'Approve' }, SLOW))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve' }))

    await vi.waitFor(() => expect(listRequests).toHaveLength(2), SLOW)
    expect(listRequests[1]).toEqual(listVariables)
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull(), SLOW)
    expect(detailRequests).toEqual([{ id: 'rv1' }])
  })
})

// A half-written reply used to vanish on navigation without a prompt - it now registers as unsaved work
describe('ReviewDetail reply draft', () => {
  it('counts as unsaved work until it matches the saved reply', async () => {
    renderReview()
    const box = await screen.findByPlaceholderText('Write a reply…', {}, SLOW)
    expect(hasUnsavedChanges()).toBe(false)

    fireEvent.change(box, { target: { value: 'Thanks for the feedback!' } })
    expect(hasUnsavedChanges()).toBe(true)
    expect(unsavedLabels()).toContain('Review reply')

    fireEvent.change(box, { target: { value: '' } })
    expect(hasUnsavedChanges()).toBe(false)
  })
})

// A rejected review's photos and videos are out of the media store, so they have no address to draw them from. The
// moderator who has to judge the review still sees them: each comes through the API with the session
describe('ReviewDetail media', () => {
  const media = (over: Partial<ReviewMediaFieldsFragment>): ReviewMediaFieldsFragment => ({
    __typename: 'ReviewMedia',
    id: 'm1',
    assetId: 'a1',
    private: false,
    url: 'https://media.shop/reviews/p1/a.jpg',
    mimeType: 'image/jpeg',
    width: 800,
    height: 600,
    sizeBytes: 2 << 20,
    ...over,
  } as ReviewMediaFieldsFragment)
  const fetched = () => vi.mocked(fetch).mock.calls.map(([url]) => String(url)).filter((url) => url.includes('/reviews/media/'))

  beforeEach(() => {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ accessToken: 'tok', refreshToken: 'r', admin: { id: 'a1', email: '', firstName: '', lastName: '', isSuperuser: true, roles: [] } }))
    let n = 0
    URL.createObjectURL = vi.fn(() => `blob:review-media-${++n}`)
    URL.revokeObjectURL = vi.fn()
    vi.stubGlobal('fetch', vi.fn(async () => new Response(new Blob(['bytes']))))
  })
  afterEach(() => {
    localStorage.clear()
    vi.unstubAllGlobals()
  })

  it('draws a rejected review\'s photo from the API and says it is not on the storefront', async () => {
    renderReview({
      ...review,
      status: 'REJECTED',
      media: [
        media({ id: 'm1', assetId: 'photo-1', private: true, url: '' }),
        media({ id: 'm2', assetId: 'clip-1', private: true, url: '', mimeType: 'video/mp4', sizeBytes: 5 << 20 }),
      ],
    })
    const section = (await screen.findByRole('heading', { name: /Photos & videos/ }, SLOW)).closest('section')!
    const tiles = within(section).getAllByRole('listitem')
    expect(tiles).toHaveLength(2)
    for (const tile of tiles) expect(within(tile).getByText('Not on the storefront')).toBeTruthy()

    // The photo is asked for at once, as a smaller copy, and drawn from memory
    await vi.waitFor(() => expect(tiles[0]!.querySelector('img')?.getAttribute('src')).toBe('blob:review-media-1'), SLOW)
    expect(fetched()).toEqual([reviewMediaFileUrl('photo-1', 640)])
    expect(vi.mocked(fetch).mock.calls.find(([url]) => String(url).includes('/reviews/media/'))?.[1]).toMatchObject({ headers: { authorization: 'Bearer tok' } })

    // The video is the whole file, so it waits to be asked for
    expect(tiles[1]!.querySelector('video')).toBeNull()
    fireEvent.click(within(tiles[1]!).getByRole('button', { name: 'Load video' }))
    await vi.waitFor(() => expect(tiles[1]!.querySelector('video')?.getAttribute('src')).toBe('blob:review-media-2'), SLOW)
    expect(fetched()).toEqual([reviewMediaFileUrl('photo-1', 640), reviewMediaFileUrl('clip-1')])
  })

  it('draws what is on the storefront from its address there', async () => {
    renderReview({
      ...review,
      status: 'REJECTED',
      media: [
        media({ id: 'm1', assetId: 'photo-1', url: 'https://media.shop/reviews/p1/a.jpg' }),
        media({ id: 'm2', assetId: 'clip-1', url: 'https://media.shop/reviews/p1/b.mp4', mimeType: 'video/mp4' }),
      ],
    })
    const section = (await screen.findByRole('heading', { name: /Photos & videos/ }, SLOW)).closest('section')!
    const [photo, clip] = within(section).getAllByRole('listitem')
    expect(photo!.querySelector('img')?.getAttribute('src')).toBe('https://media.shop/reviews/p1/a.jpg')
    expect(clip!.querySelector('video')?.getAttribute('src')).toBe('https://media.shop/reviews/p1/b.mp4')
    expect(within(section).queryByText('Not on the storefront')).toBeNull()
    expect(fetched()).toEqual([])
  })

  it('says so when a private file cannot be shown or could not be loaded', async () => {
    vi.mocked(fetch).mockImplementation(async (url) =>
      String(url).includes('/reviews/media/refused') ? new Response('no', { status: 403 }) : new Response(new Blob(['bytes'])),
    )
    renderReview({
      ...review,
      status: 'REJECTED',
      media: [
        media({ id: 'm1', assetId: 'refused', private: true, url: '' }),
        media({ id: 'm2', assetId: 'heic-1', private: true, url: '', mimeType: 'image/heic' }),
        media({ id: 'm3', assetId: 'huge-clip', private: true, url: '', mimeType: 'video/mp4', sizeBytes: 200 << 20 }),
      ],
    })
    const section = (await screen.findByRole('heading', { name: /Photos & videos/ }, SLOW)).closest('section')!
    expect(await within(section).findByText('This photo could not be loaded', {}, SLOW)).toBeTruthy()
    expect(within(section).getByText('No preview for this format')).toBeTruthy()
    expect(within(section).getByText(/too large to play here/)).toBeTruthy()
    // Neither the format no browser draws nor the oversized video was fetched
    expect(fetched()).toEqual([reviewMediaFileUrl('refused', 640)])
  })
})

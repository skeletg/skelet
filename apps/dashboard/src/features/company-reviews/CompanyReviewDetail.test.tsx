import { fireEvent, screen, within } from '@testing-library/react'
import { useQuery } from '@apollo/client/react'
import { describe, expect, it, vi } from 'vitest'
import { SLOW, meMock, renderPage } from '@/test/page-harness'
import { hasUnsavedChanges, unsavedLabels } from '@/lib/unsaved-changes'
import { CompanyReviewDetail } from './CompanyReviewDetail'
import {
  ApproveCompanyReviewDocument,
  CompanyReviewDocument,
  CompanyReviewsDocument,
  RejectCompanyReviewDocument,
  ReplyToCompanyReviewDocument,
  type CompanyReviewsQueryVariables,
} from './CompanyReviews.gql'

// What these pin: the page shows what the buyer rated, overall and per aspect; a decision goes out with its note and
// the page and the mounted list follow from it; the public answer is posted and taken back from its own box and a
// half-written one is unsaved work; and an admin who may only look gets no action at all

const aspect = (id: string, label: string, retiredAt: string | null = null) => ({ __typename: 'CompanyReviewAspect' as const, id, label, retiredAt })

const pending = {
  __typename: 'CompanyReview' as const,
  id: 'cr1',
  channelId: 'c1',
  subject: 'ORDER' as const,
  status: 'PENDING' as const,
  rating: 4,
  comment: 'Arrived a day early',
  locale: 'en',
  authorName: 'Mila J.',
  verifiedBuyer: true,
  customerId: 'cust-1',
  orderId: 'o-77',
  orderNumber: 'ORD-1077',
  revision: 1,
  aspectRatings: [
    { __typename: 'CompanyReviewAspectRating' as const, rating: 5, aspect: aspect('a1', 'Delivery') },
    { __typename: 'CompanyReviewAspectRating' as const, rating: 2, aspect: aspect('a2', 'Packaging', '2026-01-03T00:00:00Z') },
  ],
  moderatedAt: null,
  moderatedBy: null,
  moderatedByIntegration: null,
  moderationNote: '',
  reply: null,
  repliedAt: null,
  repliedBy: null,
  repliedByIntegration: null,
  submittedAt: '2026-01-01T10:00:00Z',
  updatedAt: '2026-01-01T10:00:00Z',
}
const approved = { ...pending, status: 'APPROVED' as const, moderatedAt: '2026-01-02T00:00:00Z', moderatedBy: 'admin-1' }
const answered = { ...approved, reply: 'Thank you, Mila!', repliedAt: '2026-01-02T08:00:00Z', repliedBy: 'admin-1' }

// The list as some mounted copy holds it - variables no mutation site could know
const listVariables: CompanyReviewsQueryVariables = { filter: { status: 'PENDING' }, limit: 10, offset: 10 }
function ListProbe() {
  useQuery(CompanyReviewsDocument, { variables: listVariables })
  return null
}

type Review = Omit<typeof pending, 'status' | 'moderatedAt' | 'moderatedBy' | 'reply' | 'repliedAt' | 'repliedBy'> & {
  status: 'PENDING' | 'APPROVED' | 'REJECTED'
  moderatedAt: string | null
  moderatedBy: string | null
  reply: string | null
  repliedAt: string | null
  repliedBy: string | null
}

function renderReview(review: Review, opts: { permissions?: string[] } = {}) {
  const sent: { op: string; vars: Record<string, unknown> }[] = []
  const detailRequests: Record<string, unknown>[] = []
  const listRequests: Record<string, unknown>[] = []
  const record = (op: string) => (vars: Record<string, unknown>) => {
    sent.push({ op, vars })
    return true
  }
  renderPage({
    path: '/reviews/company/cr1',
    routes: {
      '/reviews/company/:id': (
        <>
          <ListProbe />
          <CompanyReviewDetail />
        </>
      ),
    },
    mocks: [
      opts.permissions ? meMock({ superuser: false, permissions: opts.permissions }) : meMock(),
      {
        request: { query: CompanyReviewDocument, variables: (v: Record<string, unknown>) => (detailRequests.push(v), true) },
        result: { data: { companyReview: review } },
        maxUsageCount: 5,
      },
      {
        request: { query: CompanyReviewsDocument, variables: (v: Record<string, unknown>) => (listRequests.push(v), true) },
        result: {
          data: {
            companyReviews: {
              __typename: 'CompanyReviewListPage',
              totalCount: 0,
              counts: { __typename: 'CompanyReviewCounts', pending: 0, approved: 0, rejected: 0, total: 0 },
              items: [],
            },
          },
        },
        maxUsageCount: 5,
      },
      {
        request: { query: ApproveCompanyReviewDocument, variables: record('approve') },
        result: { data: { approveCompanyReview: { ...approved, moderationNote: 'Checked the order' } } },
      },
      {
        request: { query: RejectCompanyReviewDocument, variables: record('reject') },
        result: { data: { rejectCompanyReview: { ...approved, status: 'REJECTED', moderationNote: 'Names a courier driver' } } },
      },
      {
        request: { query: ReplyToCompanyReviewDocument, variables: record('reply') },
        // Answers with what was asked for: a reply posted, or taken back when it is blank
        result: (vars: Record<string, unknown>) => ({
          data: { replyToCompanyReview: vars.reply ? { ...answered, reply: String(vars.reply) } : { ...approved } },
        }),
        maxUsageCount: 3,
      },
    ],
  })
  return { sent, detailRequests, listRequests }
}

describe('CompanyReviewDetail', () => {
  it('shows the overall rating and each aspect the buyer rated, a retired one marked', async () => {
    renderReview(pending)
    expect(await screen.findByText('Arrived a day early', {}, SLOW)).toBeDefined()

    const rows = screen.getAllByTestId('aspect-rating')
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByText('Delivery')).toBeDefined()
    expect(within(rows[0]).getByRole('img', { name: '5 out of 5' })).toBeDefined()
    expect(within(rows[0]).queryByText('Retired')).toBeNull()
    expect(within(rows[1]).getByText('Packaging')).toBeDefined()
    expect(within(rows[1]).getByRole('img', { name: '2 out of 5' })).toBeDefined()
    expect(within(rows[1]).getByText('Retired')).toBeDefined()

    const overall = screen.getByText('Overall').closest('div')
    expect(within(overall as HTMLElement).getByRole('img', { name: '4 out of 5' })).toBeDefined()

    expect(screen.getByText('Verified buyer')).toBeDefined()
    expect(screen.getByText('About an order')).toBeDefined()
    expect(screen.getByText('Order ORD-1077').closest('a')?.getAttribute('href')).toBe('/orders/o-77')
    expect(screen.getByText('Customer').closest('a')?.getAttribute('href')).toBe('/customers/cust-1')
  })

  it('approves with the note written, updates from the answer and refetches only the mounted list', async () => {
    const { sent, detailRequests, listRequests } = renderReview(pending)
    await vi.waitFor(() => expect(listRequests).toHaveLength(1), SLOW)

    fireEvent.click(await screen.findByRole('button', { name: 'Approve' }, SLOW))
    const dialog = await screen.findByRole('dialog')
    fireEvent.change(within(dialog).getByLabelText('Moderation note'), { target: { value: '  Checked the order ' } })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve' }))

    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull(), SLOW)
    expect(sent).toEqual([{ op: 'approve', vars: { id: 'cr1', note: 'Checked the order' } }])
    await vi.waitFor(() => expect(listRequests).toHaveLength(2), SLOW)
    expect(listRequests[1]).toEqual(listVariables)
    // The page shows the decision without asking for the review again
    expect(await screen.findByText('Checked the order', {}, SLOW)).toBeDefined()
    expect(screen.getByText('Approved')).toBeDefined()
    expect(detailRequests).toEqual([{ id: 'cr1' }])
  })

  it('rejects with a note, and with none sends null', async () => {
    const { sent } = renderReview(pending)
    fireEvent.click(await screen.findByRole('button', { name: 'Reject' }, SLOW))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reject' }))
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).toBeNull(), SLOW)
    expect(sent).toEqual([{ op: 'reject', vars: { id: 'cr1', note: null } }])
    expect(await screen.findByText('Names a courier driver', {}, SLOW)).toBeDefined()
  })

  it('posts a reply to an approved review, then takes it back', async () => {
    const { sent } = renderReview(approved)
    const box = await screen.findByLabelText('Public reply', {}, SLOW)
    const post = screen.getByRole('button', { name: 'Post reply' })
    expect((post as HTMLButtonElement).disabled).toBe(true)
    expect(screen.queryByRole('button', { name: 'Remove reply' })).toBeNull()

    fireEvent.change(box, { target: { value: ' Thank you, Mila! ' } })
    fireEvent.click(post)
    const remove = await screen.findByRole('button', { name: 'Remove reply' }, SLOW)
    expect(sent).toEqual([{ op: 'reply', vars: { id: 'cr1', reply: 'Thank you, Mila!' } }])
    expect((box as HTMLTextAreaElement).value).toBe('Thank you, Mila!')

    fireEvent.click(remove)
    await vi.waitFor(() => expect(screen.queryByRole('button', { name: 'Remove reply' })).toBeNull(), SLOW)
    expect(sent[1]).toEqual({ op: 'reply', vars: { id: 'cr1', reply: '' } })
    expect((box as HTMLTextAreaElement).value).toBe('')
  })

  it('takes no reply for a review that is not approved', async () => {
    renderReview(pending)
    const box = await screen.findByLabelText('Public reply', {}, SLOW)
    expect((box as HTMLTextAreaElement).disabled).toBe(true)
    expect(screen.getByText(/answered once it is approved/)).toBeDefined()
  })

  it('counts a half-written reply as unsaved work until it matches the saved one', async () => {
    renderReview(answered)
    const box = await screen.findByLabelText('Public reply', {}, SLOW)
    await vi.waitFor(() => expect((box as HTMLTextAreaElement).value).toBe('Thank you, Mila!'), SLOW)
    expect(hasUnsavedChanges()).toBe(false)

    fireEvent.change(box, { target: { value: 'Thank you, Mila! We' } })
    expect(hasUnsavedChanges()).toBe(true)
    expect(unsavedLabels()).toContain('Company review reply')

    fireEvent.change(box, { target: { value: 'Thank you, Mila!' } })
    expect(hasUnsavedChanges()).toBe(false)
  })

  it('offers no action to an admin who may only look', async () => {
    renderReview(answered, { permissions: ['reviews.view'] })
    expect(await screen.findByText('Arrived a day early', {}, SLOW)).toBeDefined()
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Reject' })).toBeNull()
    expect(screen.queryByLabelText('Public reply')).toBeNull()
    // By name: the page's outline has a button for the section itself
    for (const name of ['Post reply', 'Update reply', 'Remove reply']) {
      expect(screen.queryByRole('button', { name })).toBeNull()
    }
    // The answer itself is still theirs to read
    expect(screen.getByText('Thank you, Mila!')).toBeDefined()
  })
})

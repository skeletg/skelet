import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { SLOW, meMock, renderPage } from '@/test/page-harness'
import { DeadOutboxEventsDocument, RetryDeadOutboxEventDocument } from './DeadEvents.gql'
import { DeadEventsSection } from './DeadEventsSection'
import { SystemHealthDocument } from './SystemHealth.gql'

// What this pins: the dead events are listed for an admin who manages the scheduler and for nobody else, running one again asks first and the
// row then leaves the list, and a refusal is the server's sentence, in the dialog, with the row still there

const died = {
  __typename: 'DeadOutboxEvent',
  id: 'ev-1',
  eventType: 'order.placed',
  createdAt: '2026-12-29T08:00:00Z',
  diedAt: '2026-12-30T09:30:00Z',
  attempts: 10,
  lastError: 'subscribers kept failing: the mail relay refused the message',
  requestId: 'req-8f3a',
}
const byAJob = { ...died, id: 'ev-2', eventType: 'customer.registered', lastError: 'no decoder is registered for the event type', requestId: null }

const healthy = {
  systemHealth: { __typename: 'SystemHealth', status: 'OK', checkedAt: '2026-12-30T10:00:00Z', groups: [] },
}

function list(...events: object[]) {
  return { request: { query: DeadOutboxEventsDocument }, result: { data: { deadOutboxEvents: events } } }
}

function renderSection(mocks: Parameters<typeof renderPage>[0]['mocks']) {
  // adminId: the table keeps its layout per admin
  return renderPage({ path: '/health', adminId: 'admin-1', routes: { '/health': <DeadEventsSection /> }, mocks })
}

describe('DeadEventsSection', () => {
  it('lists each dead event with what it was, when it died, after how many attempts, of what, and its reference', async () => {
    renderSection([meMock({ superuser: false, permissions: ['scheduler.manage'] }), list(died, byAJob)])

    const row = (await screen.findByText('order.placed', {}, SLOW)).closest('tr')!
    expect(within(row).getByText('10')).toBeDefined()
    expect(within(row).getByText('subscribers kept failing: the mail relay refused the message')).toBeDefined()
    expect(within(row).getByText('req-8f3a')).toBeDefined()
    expect(within(row).getByRole('button', { name: 'Copy reference' })).toBeDefined()
    expect(within(row).getByText(new Date(died.diedAt).toLocaleString())).toBeDefined()
    expect(within(row).getByText(new Date(died.createdAt).toLocaleString())).toBeDefined()

    // An event no request wrote has no reference to copy
    const other = screen.getByText('customer.registered').closest('tr')!
    expect(within(other).queryByRole('button', { name: 'Copy reference' })).toBeNull()
    expect(screen.getByText('2 dead')).toBeDefined()
  })

  it('asks before running an event again, then shows it gone', async () => {
    let sent: unknown
    renderSection([
      meMock({ superuser: false, permissions: ['scheduler.manage'] }),
      list(died),
      {
        request: {
          query: RetryDeadOutboxEventDocument,
          variables: (vars: unknown) => {
            sent = vars
            return true
          },
        },
        result: { data: { retryDeadOutboxEvent: true } },
      },
      list(),
      { request: { query: SystemHealthDocument }, result: { data: healthy } },
    ])

    fireEvent.click(await screen.findByRole('button', { name: 'Run again' }, SLOW))
    // Nothing is sent until the dialog is confirmed
    const dialog = await screen.findByRole('alertdialog')
    expect(sent).toBeUndefined()
    expect(within(dialog).getByText('order.placed')).toBeDefined()

    fireEvent.click(within(dialog).getByRole('button', { name: 'Run again' }))

    expect(await screen.findByText('No dead events.', {}, SLOW)).toBeDefined()
    expect(sent).toEqual({ id: 'ev-1' })
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull(), SLOW)
    expect(screen.queryByText('order.placed')).toBeNull()
  })

  it('keeps the dialog open on a refusal and says what the server said', async () => {
    renderSection([
      meMock({ superuser: false, permissions: ['scheduler.manage'] }),
      { ...list(died), maxUsageCount: 5 },
      {
        request: { query: RetryDeadOutboxEventDocument, variables: { id: 'ev-1' } },
        result: {
          errors: [
            {
              message: 'this event is not dead: it is still being delivered, or it already was',
              extensions: { code: 'OUTBOX_EVENT_NOT_DEAD', class: 'CONFLICT' },
            },
          ],
        },
      },
    ])

    fireEvent.click(await screen.findByRole('button', { name: 'Run again' }, SLOW))
    const dialog = await screen.findByRole('alertdialog')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Run again' }))

    expect(await within(dialog).findByText('this event is not dead: it is still being delivered, or it already was', {}, SLOW)).toBeDefined()
    expect(screen.getByRole('alertdialog')).toBeDefined()
  })

  it('shows nothing, and asks the server nothing, without scheduler.manage', async () => {
    let asked = false
    renderSection([
      meMock({ superuser: false, permissions: ['scheduler.view', 'settings.manage'] }),
      {
        request: { query: DeadOutboxEventsDocument },
        result: () => {
          asked = true
          return { data: { deadOutboxEvents: [died] } }
        },
      },
    ])

    // Long enough for the grants to load and a query to go out, had one been made
    await new Promise((resolve) => setTimeout(resolve, 300))
    expect(screen.queryByText('Dead events')).toBeNull()
    expect(screen.queryByText('order.placed')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull()
    expect(asked).toBe(false)
  })
})

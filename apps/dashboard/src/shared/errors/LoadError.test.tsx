import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { LoadError } from './LoadError'

const gql = (message: string, extensions: Record<string, unknown>) => new CombinedGraphQLErrors({ errors: [{ message, extensions }] })
const show = (error: unknown, title?: string) =>
  render(
    <MemoryRouter>
      <LoadError title={title} error={error} />
    </MemoryRouter>,
  )

describe('LoadError', () => {
  it('shows a server fault as a reference to quote, and calls it transient once', () => {
    show(gql('pq: connection refused', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-1' }), "Couldn't load orders")
    expect(screen.getAllByText(/usually transient/)).toHaveLength(1)
    const notice = screen.getByRole('alert')
    expect(notice.querySelector('p')?.textContent).toMatch(/usually transient/)
    // what the server said waits behind Details, closed
    expect(notice.querySelector('details')?.open).toBe(false)
    expect(notice.querySelector('details')?.textContent).toContain('pq: connection refused')
    expect(screen.getByText('req-1')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Copy reference' })).toBeTruthy()
  })

  it("shows a refusal in the server's words, without calling it transient", () => {
    show(gql('order not found', { code: 'NOT_FOUND', class: 'NOT_FOUND', request_id: 'req-2' }))
    expect(screen.queryByText(/usually transient/)).toBeNull()
    expect(screen.getByRole('alert').textContent).toBe('order not found')
  })

  it('says the server could not be reached in those words', () => {
    show(new TypeError('Failed to fetch'))
    expect(screen.queryByText(/usually transient/)).toBeNull()
    expect(screen.getByRole('alert').textContent).toContain('could not be reached')
  })

  it("shows a page's own sentence when nothing was thrown", () => {
    show('Channel not found.')
    expect(screen.getByRole('alert').textContent).toBe('Channel not found.')
  })

  it('shows no notice when it was given no error', () => {
    show(undefined)
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByText(/usually transient/)).toBeTruthy()
  })
})

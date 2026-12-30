import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { ErrorNotice } from './ErrorNotice'
import { unreachableSentence } from './readError'

const gql = (message: string, extensions: Record<string, unknown>) => new CombinedGraphQLErrors({ errors: [{ message, extensions }] })

afterEach(() => vi.unstubAllGlobals())

describe('ErrorNotice', () => {
  it("shows a refusal as the server's sentence, with nothing to copy or open", () => {
    render(<ErrorNotice error={gql('slug is taken', { code: 'SLUG_TAKEN', class: 'CONFLICT', request_id: 'req-1' })} fallback="Save failed." />)
    expect(screen.getByRole('alert').textContent).toBe('slug is taken')
    expect(screen.queryByRole('button', { name: 'Copy reference' })).toBeNull()
    expect(screen.queryByText('Details')).toBeNull()
  })

  it('says what it was that failed, above the reason, when it is given a title', () => {
    render(<ErrorNotice error={gql('you may not see orders', { code: 'FORBIDDEN', class: 'FORBIDDEN' })} title="Couldn't load" />)
    expect([...screen.getByRole('alert').querySelectorAll('p')].map((p) => p.textContent)).toEqual(["Couldn't load", 'you may not see orders'])
  })

  it("shows a fault as the caller's sentence and the reference, and keeps the server's words behind Details", () => {
    render(<ErrorNotice error={gql('pq: connection refused', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-2' })} fallback="Save failed." />)
    const alert = screen.getByRole('alert')
    expect(alert.getAttribute('data-error-kind')).toBe('fault')
    expect(alert.querySelector('p')?.textContent).toBe('Save failed.')
    expect(screen.getByText('req-2')).toBeTruthy()

    const details = alert.querySelector('details')
    expect(details?.open).toBe(false)
    expect(details?.textContent).toContain('INTERNAL')
    expect(details?.textContent).toContain('pq: connection refused')
  })

  it('copies the reference', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
    render(<ErrorNotice error={gql('boom', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-3' })} />)
    fireEvent.click(screen.getByRole('button', { name: 'Copy reference' }))
    expect(writeText).toHaveBeenCalledWith('req-3')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Copy reference' }).textContent).toBe('Copied'))
  })

  it('leaves the reference on screen when the clipboard is refused', async () => {
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: vi.fn().mockRejectedValue(new Error('denied')) } })
    render(<ErrorNotice error={gql('boom', { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-4' })} />)
    fireEvent.click(screen.getByRole('button', { name: 'Copy reference' }))
    await waitFor(() => expect(screen.getByText('req-4')).toBeTruthy())
    expect(screen.getByRole('button', { name: 'Copy reference' }).textContent).toBe('Copy')
  })

  it('shows a fault with no reference without the copy button', () => {
    render(<ErrorNotice error={gql('boom', { class: 'INTERNAL' })} fallback="Could not load orders." />)
    expect(screen.getByRole('alert').querySelector('p')?.textContent).toBe('Could not load orders.')
    expect(screen.queryByRole('button', { name: 'Copy reference' })).toBeNull()
  })

  it('says the server could not be reached, in other words than a refusal', () => {
    render(<ErrorNotice error={new TypeError('Failed to fetch')} fallback="Save failed." />)
    const alert = screen.getByRole('alert')
    expect(alert.getAttribute('data-error-kind')).toBe('unreachable')
    expect(alert.textContent).toBe(unreachableSentence())
  })

  it("falls back to the caller's sentence when the error says nothing", () => {
    render(<ErrorNotice error={undefined} fallback="Save failed." />)
    expect(screen.getByRole('alert').textContent).toBe('Save failed.')
  })
})

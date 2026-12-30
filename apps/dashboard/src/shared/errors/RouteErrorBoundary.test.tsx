import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { RouteErrorBoundary } from './RouteErrorBoundary'

let thrown: unknown = null
function Page() {
  if (thrown) throw thrown
  return <p>the page</p>
}

beforeEach(() => {
  // React logs a caught render error itself, and the boundary logs it again
  vi.spyOn(console, 'error').mockImplementation(() => {})
})

afterEach(() => {
  thrown = null
  vi.restoreAllMocks()
})

const show = () =>
  render(
    <RouteErrorBoundary>
      <Page />
    </RouteErrorBoundary>,
  )

describe('RouteErrorBoundary', () => {
  it("shows a page's own render error in its own words, with the stack", () => {
    thrown = new Error("Cannot read properties of undefined (reading 'id')")
    show()
    expect(screen.getByText('This page hit an error')).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toBe("Cannot read properties of undefined (reading 'id')")
    expect(document.querySelector('pre')?.textContent).toContain('Error')
  })

  it('shows a server fault a page threw as a reference to quote', () => {
    thrown = new CombinedGraphQLErrors({ errors: [{ message: 'pq: connection refused', extensions: { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-9' } }] })
    show()
    expect(screen.getByRole('alert').querySelector('p')?.textContent).toBe('This page could not be shown.')
    expect(screen.getByText('req-9')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Copy reference' })).toBeTruthy()
  })

  it('renders the page again on Try again once it stops throwing', () => {
    thrown = new Error('once')
    show()
    thrown = null
    fireEvent.click(screen.getByText('Try again'))
    expect(screen.getByText('the page')).toBeTruthy()
  })
})

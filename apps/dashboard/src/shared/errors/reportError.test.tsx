import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from '@testing-library/react'
import { AppErrorBoundary } from './AppErrorBoundary'
import { RouteErrorBoundary } from './RouteErrorBoundary'
import { expectErrorReporter, reportError, setErrorReporter, type ErrorReport } from './reportError'

function Throws(): never {
  throw new Error('render went wrong')
}

beforeEach(() => {
  // React logs a caught render error itself, and the boundaries log it again
  vi.spyOn(console, 'error').mockImplementation(() => {})
  window.history.replaceState(null, '', '/catalog/products/42')
})

afterEach(() => {
  setErrorReporter(null)
  vi.restoreAllMocks()
  window.history.replaceState(null, '', '/')
})

describe('reportError', () => {
  it('hands a render error a route boundary caught to the monitor, with the route', () => {
    const reports: ErrorReport[] = []
    setErrorReporter((r) => reports.push(r))
    render(
      <RouteErrorBoundary>
        <Throws />
      </RouteErrorBoundary>,
    )
    expect(reports).toHaveLength(1)
    expect(reports[0]).toMatchObject({ boundary: 'route', route: '/catalog/products/42' })
    expect((reports[0].error as Error).message).toBe('render went wrong')
    expect(reports[0].componentStack).toContain('Throws')
  })

  it('hands over what the last-resort boundary caught too', () => {
    const reports: ErrorReport[] = []
    setErrorReporter((r) => reports.push(r))
    render(
      <AppErrorBoundary>
        <Throws />
      </AppErrorBoundary>,
    )
    expect(reports).toHaveLength(1)
    expect(reports[0]).toMatchObject({ boundary: 'app', route: '/catalog/products/42' })
  })

  it('keeps an error caught while the monitor is still loading, and hands it over when it arrives', () => {
    expectErrorReporter()
    reportError(new Error('early'), { boundary: 'app' })
    const reports: ErrorReport[] = []
    setErrorReporter((r) => reports.push(r))
    expect(reports.map((r) => (r.error as Error).message)).toEqual(['early'])
    // ...and holds only so many
    setErrorReporter(null)
    expectErrorReporter()
    for (let i = 0; i < 25; i++) reportError(new Error(`e${i}`), { boundary: 'route' })
    const later: ErrorReport[] = []
    setErrorReporter((r) => later.push(r))
    expect(later).toHaveLength(10)
  })

  it('holds nothing when no monitor was asked for', () => {
    reportError(new Error('nobody is listening'), { boundary: 'route' })
    const reports: ErrorReport[] = []
    setErrorReporter((r) => reports.push(r))
    expect(reports).toEqual([])
  })

  it('drops what it kept when the monitor never loads', () => {
    expectErrorReporter()
    reportError(new Error('early'), { boundary: 'app' })
    setErrorReporter(null)
    const reports: ErrorReport[] = []
    setErrorReporter((r) => reports.push(r))
    expect(reports).toEqual([])
  })

  it('still shows the error page when the monitor itself throws', () => {
    setErrorReporter(() => {
      throw new Error('monitor is broken')
    })
    const { getByText } = render(
      <RouteErrorBoundary>
        <Throws />
      </RouteErrorBoundary>,
    )
    expect(getByText('This page hit an error')).toBeTruthy()
  })
})

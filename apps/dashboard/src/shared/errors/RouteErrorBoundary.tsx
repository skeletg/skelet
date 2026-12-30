import { Component, type ErrorInfo, type ReactNode } from 'react'
import { ErrorNotice } from './ErrorNotice'
import { reportError } from './reportError'

// Stops one page's render error from blanking the whole app, since React unmounts the entire tree on an uncaught render error with no
// boundary - shows the error and its stack instead of a white screen, and is keyed by route path so navigating away resets it.
// What a page throws is not always its own bug: a query's error thrown out of render is shown as what it is, a refusal or a reference
type Props = { children: ReactNode }
type State = { error: Error | null }

export class RouteErrorBoundary extends Component<Props, State> {
  state: State = { error: null }

  static getDerivedStateFromError(error: Error): State {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('[route error]', error, info.componentStack)
    reportError(error, { boundary: 'route', componentStack: info.componentStack })
  }

  render() {
    const { error } = this.state
    if (!error) return this.props.children
    return (
      <div className="mx-auto max-w-2xl p-8">
        <h1 className="text-lg font-semibold text-destructive">This page hit an error</h1>
        <ErrorNotice error={error} fallback="This page could not be shown." className="mt-2" />
        {error.stack ? (
          <pre className="mt-3 max-h-80 overflow-auto rounded-lg border bg-muted p-3 text-xs">{error.stack}</pre>
        ) : null}
        <button
          type="button"
          onClick={() => this.setState({ error: null })}
          className="mt-4 rounded-md border px-3 py-1.5 text-sm font-medium hover:bg-muted"
        >
          Try again
        </button>
      </div>
    )
  }
}

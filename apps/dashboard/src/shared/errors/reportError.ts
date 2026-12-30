// Where a render error goes once a boundary has caught it. The boundaries call reportError; mount.tsx hands over the
// monitor when it has loaded one. No imports: AppErrorBoundary reports through this, and a boundary that pulls in the
// app can fail to render the very error it exists to report

export type ErrorReport = {
  error: unknown
  /** Which boundary caught it: `app` is the last resort around the shell, `route` the one around a page */
  boundary: 'app' | 'route'
  /** The path the admin was on */
  route: string
  componentStack: string | null
}

type Reporter = (report: ErrorReport) => void

let reporter: Reporter | null = null
// Reports made while the monitor is still downloading. null when no monitor was asked for, so nothing is held
let waiting: ErrorReport[] | null = null
const MAX_WAITING = 10

function send(report: ErrorReport) {
  try {
    reporter?.(report)
  } catch (e) {
    // A monitor that throws must not take the error page down with it
    console.error('[error report failed]', e)
  }
}

/** Says a monitor is on its way, so an error caught before it arrives is kept for it */
export function expectErrorReporter() {
  waiting ??= []
}

/** Hands over the monitor, or with null says none is coming and drops what was kept for it */
export function setErrorReporter(next: Reporter | null) {
  reporter = next
  const held = waiting ?? []
  waiting = null
  if (next) held.forEach(send)
}

export function reportError(error: unknown, context: { boundary: ErrorReport['boundary']; componentStack?: string | null }) {
  const report: ErrorReport = {
    error,
    boundary: context.boundary,
    route: typeof window === 'undefined' ? '' : window.location.pathname,
    componentStack: context.componentStack ?? null,
  }
  if (reporter) send(report)
  else if (waiting && waiting.length < MAX_WAITING) waiting.push(report)
}

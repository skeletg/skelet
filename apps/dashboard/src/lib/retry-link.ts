import { Observable, type Subscription } from 'rxjs'
import { ApolloLink } from '@apollo/client'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { getMainDefinition } from '@apollo/client/utilities'
import { readError } from '@/shared/errors/readError'

// A query that ran into an outage is asked again before the page is told it failed: a server that is restarting, a
// proxy answering 502 for it, a dependency that dropped a connection. Most of those are over in a second, and without
// this every one of them is an error block with a Retry button on a page that would have loaded.
//
// Only a query. A mutation is never sent twice by anything but the admin: its first send may have gone through, and
// the answer is what was lost. A subscription has its own reconnect. And a TIMEOUT is not an outage - the server spent
// the request's whole time on it, so asking the same thing again costs it that time again (readError holds that rule)

// How long to wait before the second try, then before the third. Each is stretched by up to a fifth, so the tabs that
// all lost the same server do not all come back in the same millisecond
export const RETRY_PAUSES_MS = [300, 1000] as const
const JITTER = 0.2

function isQuery(operation: ApolloLink.Operation): boolean {
  const def = getMainDefinition(operation.query)
  return def.kind === 'OperationDefinition' && def.operation === 'query'
}

// An answer that arrived, and says in its errors that asking again can help
function resultIsRetryable(result: ApolloLink.Result): boolean {
  const errors = 'errors' in result ? result.errors : undefined
  if (!errors || errors.length === 0) return false
  return readError(new CombinedGraphQLErrors({ errors })).retryable
}

export function createRetryLink({
  pauses = RETRY_PAUSES_MS,
  random = Math.random,
}: {
  pauses?: readonly number[]
  /** 0..1, for the jitter - a test passes a fixed one */
  random?: () => number
} = {}): ApolloLink {
  return new ApolloLink((operation, forward) => {
    if (!isQuery(operation)) return forward(operation)

    return new Observable<ApolloLink.Result>((observer) => {
      let tries = 0
      let sub: Subscription | undefined
      let timer: ReturnType<typeof setTimeout> | undefined

      // Schedules the next try if there is one left - false means this failure is the answer
      const again = (): boolean => {
        const pause = pauses[tries]
        if (pause === undefined) return false
        tries++
        timer = setTimeout(attempt, pause * (1 + JITTER * random()))
        return true
      }

      function attempt() {
        timer = undefined
        // An answer that has reached the page cannot be taken back, so only the first thing an attempt says can be retried
        let delivered = false
        let retrying = false
        sub = forward(operation).subscribe({
          next: (result) => {
            if (!delivered && resultIsRetryable(result) && again()) {
              retrying = true
              return
            }
            delivered = true
            observer.next(result)
          },
          error: (err) => {
            if (!delivered && readError(err).retryable && again()) return
            observer.error(err)
          },
          // The attempt being retried still completes: that is its end, not the operation's
          complete: () => {
            if (!retrying) observer.complete()
          },
        })
      }

      attempt()
      // The page went away, or asked something else: nothing more is sent for this one
      return () => {
        sub?.unsubscribe()
        if (timer !== undefined) clearTimeout(timer)
      }
    })
  })
}

export const retryLink = createRetryLink()

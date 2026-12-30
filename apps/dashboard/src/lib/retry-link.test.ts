import { Observable, of, throwError } from 'rxjs'
import { ApolloClient, ApolloLink, InMemoryCache, gql } from '@apollo/client'
import { ServerError } from '@apollo/client/errors'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { RETRY_PAUSES_MS, createRetryLink } from './retry-link'

// What this pins: a query that hit an outage is asked again twice, each pause longer than the last, before its failure
// reaches the page - and a mutation, a TIMEOUT and a refusal are never asked twice

const QUERY = gql`
  query Product {
    product {
      id
    }
  }
`
const MUTATION = gql`
  mutation Rename {
    renameProduct {
      id
    }
  }
`
const product = { product: { __typename: 'Product', id: 'p1' } }

type Answer = () => Observable<ApolloLink.Result>
const answers = (data: Record<string, unknown>): Answer => () => of({ data })
const says = (...errors: { message: string; extensions: Record<string, unknown> }[]): Answer => () => of({ data: null, errors })
const throws = (err: unknown): Answer => () => throwError(() => err)

const unreachable = () => new TypeError('Failed to fetch')
const status = (code: number, bodyText = '') =>
  new ServerError(`Response not successful: Received status code ${code}`, { response: new Response('', { status: code }), bodyText })
const outage = { message: 'internal error', extensions: { code: 'DEPENDENCY_UNAVAILABLE', class: 'UNAVAILABLE', retryable: true, request_id: 'req-1' } }
const timeout = { message: 'internal error', extensions: { code: 'TIMEOUT', class: 'UNAVAILABLE', request_id: 'req-2' } }

// A server that gives the next answer in line to each request, and remembers when each one arrived
function server(...queue: Answer[]) {
  const sentAt: number[] = []
  const start = Date.now()
  const terminal = new ApolloLink(() => {
    sentAt.push(Date.now() - start)
    const next = queue.shift()
    if (!next) throw new Error('the test asked the server more often than it has answers')
    return next()
  })
  // No jitter, so the pauses can be read off the clock
  const link = createRetryLink({ random: () => 0 }).concat(terminal)
  const client = new ApolloClient({ link, cache: new InMemoryCache() })
  return { client, link, sentAt }
}

// The outcome of a request, settled while the fake clock is run forward
async function settle<T>(request: Promise<T>): Promise<{ data?: T; error?: unknown }> {
  const outcome = request.then(
    (data) => ({ data }),
    (error: unknown) => ({ error }),
  )
  await vi.runAllTimersAsync()
  return outcome
}

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

describe('retryLink', () => {
  it('asks a query again twice, waiting longer the second time, when the server could not be reached', async () => {
    const s = server(throws(unreachable()), throws(unreachable()), answers(product))

    const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(out.data).toMatchObject({ data: product })
    expect(s.sentAt).toEqual([0, RETRY_PAUSES_MS[0], RETRY_PAUSES_MS[0] + RETRY_PAUSES_MS[1]])
    expect(RETRY_PAUSES_MS[1]).toBeGreaterThan(RETRY_PAUSES_MS[0])
  })

  it('gives the page the failure once the third try has failed too', async () => {
    const last = unreachable()
    const s = server(throws(unreachable()), throws(unreachable()), throws(last))

    const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(out.error).toBe(last)
    expect(s.sentAt).toHaveLength(3)
  })

  it.each([502, 503, 504])('asks again after a %i', async (code) => {
    const s = server(throws(status(code, '<html>gateway</html>')), answers(product))

    const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(out.data).toMatchObject({ data: product })
    expect(s.sentAt).toEqual([0, RETRY_PAUSES_MS[0]])
  })

  it('asks again when the server answered an error it marked retryable', async () => {
    const s = server(says(outage), says(outage), answers(product))

    const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(out.data).toMatchObject({ data: product })
    expect(s.sentAt).toHaveLength(3)
  })

  it('hands over the marked error itself when it is still there after the last try', async () => {
    const s = server(says(outage), says(outage), says(outage))

    const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(out.error).toMatchObject({ errors: [{ extensions: { code: 'DEPENDENCY_UNAVAILABLE', request_id: 'req-1' } }] })
    expect(s.sentAt).toHaveLength(3)
  })

  it('never sends a mutation twice, whatever it failed with', async () => {
    for (const failure of [throws(unreachable()), throws(status(503)), says(outage)]) {
      const s = server(failure)

      const out = await settle(s.client.mutate({ mutation: MUTATION }))

      expect(out.error).toBeDefined()
      expect(s.sentAt).toEqual([0])
    }
  })

  it('does not ask again for a TIMEOUT: the server already spent the whole time on it', async () => {
    for (const failure of [
      says(timeout),
      // One part of the answer timing out is enough, even beside a part marked retryable
      says(outage, timeout),
      throws(status(504, JSON.stringify({ errors: [timeout] }))),
    ]) {
      const s = server(failure)

      const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

      expect(out.error).toBeDefined()
      expect(s.sentAt).toEqual([0])
    }
  })

  it('does not ask again for a refusal, a fault nobody marked, or a bug in the dashboard', async () => {
    for (const failure of [
      says({ message: 'no such product', extensions: { code: 'NOT_FOUND', class: 'NOT_FOUND' } }),
      says({ message: 'internal error', extensions: { code: 'INTERNAL', class: 'INTERNAL' } }),
      throws(status(500, 'boom')),
      throws(new TypeError("Cannot read properties of undefined (reading 'id')")),
    ]) {
      const s = server(failure)

      const out = await settle(s.client.query({ query: QUERY, fetchPolicy: 'network-only' }))

      expect(out.error).toBeDefined()
      expect(s.sentAt).toEqual([0])
    }
  })

  it('stretches each pause by up to a fifth, so tabs do not all come back at once', async () => {
    const sentAt: number[] = []
    const start = Date.now()
    const queue = [throws(unreachable()), answers(product)]
    const terminal = new ApolloLink(() => {
      sentAt.push(Date.now() - start)
      return queue.shift()!()
    })
    const client = new ApolloClient({ link: createRetryLink({ random: () => 1 }).concat(terminal), cache: new InMemoryCache() })

    await settle(client.query({ query: QUERY, fetchPolicy: 'network-only' }))

    expect(sentAt).toEqual([0, RETRY_PAUSES_MS[0] * 1.2])
  })

  it('sends nothing more once the page has stopped waiting', async () => {
    const s = server(throws(unreachable()), answers(product))
    const seen: unknown[] = []

    const sub = ApolloLink.execute(s.link, { query: QUERY }, { client: s.client }).subscribe({
      next: (r) => seen.push(r),
      error: (e) => seen.push(e),
    })
    sub.unsubscribe() // during the first pause
    await vi.runAllTimersAsync()

    expect(s.sentAt).toEqual([0])
    expect(seen).toEqual([])
  })
})

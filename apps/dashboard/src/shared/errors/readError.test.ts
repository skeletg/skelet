import { afterEach, describe, expect, it, vi } from 'vitest'
import { CombinedGraphQLErrors, ServerError, ServerParseError } from '@apollo/client/errors'
import { errorText } from './errorText'
import { HttpError, httpErrorFrom } from './httpError'
import { faultSentence, isFault, readError, unreachableSentence } from './readError'

const gql = (...errors: { message: string; extensions?: Record<string, unknown> }[]) => new CombinedGraphQLErrors({ errors })
const response = (status: number, body: string, headers: Record<string, string> = {}) => new Response(body, { status, headers })

afterEach(() => vi.restoreAllMocks())

describe('readError', () => {
  it("reads a refusal's code, class, field, count and request id, and shows the server's sentence", () => {
    const e = readError(
      gql({
        message: 'currency is in use',
        extensions: { code: 'CURRENCY_IN_USE', class: 'CONFLICT', request_id: 'req-1', field: 'code', references: 3 },
      }),
    )
    expect(e).toEqual({
      kind: 'refusal',
      message: 'currency is in use',
      code: 'CURRENCY_IN_USE',
      class: 'CONFLICT',
      requestId: 'req-1',
      field: 'code',
      references: 3,
      status: null,
      raw: null,
      retryable: false,
    })
  })

  it("never shows what the server said for a fault, and keeps it for whoever asks", () => {
    for (const cls of ['INTERNAL', 'UNAVAILABLE']) {
      const e = readError(gql({ message: 'pq: connection refused', extensions: { code: cls, class: cls, request_id: 'req-2' } }))
      expect(e).toMatchObject({ kind: 'fault', message: faultSentence(), raw: 'pq: connection refused', code: cls, class: cls, requestId: 'req-2' })
    }
  })

  it('reads the whole answer as a fault when any part of it is one', () => {
    const e = readError(
      gql(
        { message: 'name is required', extensions: { code: 'INVALID_INPUT', class: 'VALIDATION', request_id: 'req-3' } },
        { message: 'boom', extensions: { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-3' } },
      ),
    )
    expect(e).toMatchObject({ kind: 'fault', code: 'INTERNAL', requestId: 'req-3', raw: 'boom' })
  })

  it('says each of several refusals once', () => {
    const e = readError(
      gql(
        { message: 'name is required', extensions: { code: 'INVALID_INPUT', class: 'VALIDATION' } },
        { message: 'name is required', extensions: { code: 'INVALID_INPUT', class: 'VALIDATION' } },
        { message: 'slug is taken', extensions: { code: 'SLUG_TAKEN', class: 'CONFLICT' } },
      ),
    )
    expect(e).toMatchObject({ kind: 'refusal', message: 'name is required\nslug is taken', code: 'INVALID_INPUT' })
  })

  it('reads an error with no extensions as a refusal in its own words', () => {
    expect(readError(gql({ message: 'Cannot query field "nope" on type "Query".' }))).toMatchObject({
      kind: 'refusal',
      message: 'Cannot query field "nope" on type "Query".',
      code: null,
      class: null,
      requestId: null,
    })
  })

  it('reads the plain error body a refused upload or download answers', () => {
    const refused = readError(
      httpErrorFrom(413, 'application/json', JSON.stringify({ error: { code: 'FILE_TOO_LARGE', class: 'VALIDATION', message: 'file exceeds 10 MB', request_id: 'req-4', field: 'file' } })),
    )
    expect(refused).toMatchObject({ kind: 'refusal', message: 'file exceeds 10 MB', code: 'FILE_TOO_LARGE', class: 'VALIDATION', requestId: 'req-4', field: 'file', status: 413 })

    const fault = readError(
      httpErrorFrom(500, 'application/json', JSON.stringify({ error: { code: 'INTERNAL', class: 'INTERNAL', message: 'internal error', request_id: 'req-5' } }), 'Upload failed.'),
    )
    expect(fault).toMatchObject({ kind: 'fault', message: faultSentence(), raw: 'internal error', requestId: 'req-5', status: 500 })
  })

  it('reads a body the backend did not write by its status', () => {
    // Object storage refusing a signed URL: not ours, not a gateway - the caller's sentence stands
    expect(readError(httpErrorFrom(403, 'application/xml', '<Error/>', 'The file could not be moved.'))).toMatchObject({
      kind: 'refusal',
      message: 'The file could not be moved.',
      status: 403,
    })
    for (const status of [502, 503, 504, 0]) {
      expect(readError(httpErrorFrom(status, 'text/html', '<html>Bad Gateway</html>'))).toMatchObject({ kind: 'unreachable', message: unreachableSentence(), status })
    }
  })

  it('reads a GraphQL endpoint that answered outside 2xx', () => {
    const limited = new ServerError('Response not successful: Received status code 429', {
      response: response(429, '', { 'content-type': 'application/json' }),
      bodyText: JSON.stringify({ error: { code: 'RATE_LIMITED', class: 'TOO_MANY_REQUESTS', message: 'too many requests', request_id: 'req-6' } }),
    })
    expect(readError(limited)).toMatchObject({ kind: 'refusal', message: 'too many requests', code: 'RATE_LIMITED', class: 'TOO_MANY_REQUESTS', requestId: 'req-6', status: 429 })

    const errors = new ServerError('Response not successful: Received status code 422', {
      response: response(422, '', { 'content-type': 'application/json' }),
      bodyText: JSON.stringify({ errors: [{ message: 'query is too complex', extensions: { code: 'QUERY_TOO_COMPLEX', class: 'VALIDATION', request_id: 'req-7' } }] }),
    })
    expect(readError(errors)).toMatchObject({ kind: 'refusal', message: 'query is too complex', code: 'QUERY_TOO_COMPLEX', requestId: 'req-7', status: 422 })

    const gateway = new ServerError('Response not successful: Received status code 502', {
      response: response(502, '', { 'content-type': 'text/html' }),
      bodyText: '<html>Bad Gateway</html>',
    })
    expect(readError(gateway)).toMatchObject({ kind: 'unreachable', message: unreachableSentence(), status: 502 })

    // A 500 with no body of ours is still the server's failure, and its header still names the request
    const bare = new ServerError('Response not successful: Received status code 500', {
      response: response(500, '', { 'content-type': 'text/plain', 'x-request-id': 'req-8' }),
      bodyText: 'boom',
    })
    expect(readError(bare)).toMatchObject({ kind: 'fault', message: faultSentence(), requestId: 'req-8', raw: 'boom', status: 500 })
  })

  it("reads a 2xx that is not JSON as something else answering in the server's place", () => {
    const parse = new ServerParseError(new SyntaxError('Unexpected token <'), { response: response(200, '', { 'content-type': 'text/html' }), bodyText: '<!doctype html>' })
    expect(readError(parse)).toMatchObject({ kind: 'unreachable', message: unreachableSentence(), status: 200 })
  })

  it('reads a request that never got an answer as unreachable, in every browser', () => {
    for (const said of ['Failed to fetch', 'NetworkError when attempting to fetch resource.', 'Load failed']) {
      expect(readError(new TypeError(said))).toMatchObject({ kind: 'unreachable', message: unreachableSentence() })
    }
  })

  it("reads the dashboard's own throw as its own, and a TypeError that is a bug as a bug", () => {
    expect(readError(new Error('Pick a file first.'))).toMatchObject({ kind: 'client', message: 'Pick a file first.' })
    expect(readError(new TypeError("Cannot read properties of undefined (reading 'id')"))).toMatchObject({ kind: 'client' })
    expect(readError('nope')).toMatchObject({ kind: 'client', message: 'nope' })
    expect(readError({ message: 'from an ErrorLike' })).toMatchObject({ kind: 'client', message: 'from an ErrorLike' })
    expect(readError(undefined)).toMatchObject({ kind: 'client', message: '' })
    expect(readError(null)).toMatchObject({ kind: 'client', message: '' })
  })

  it('reads any failed fetch as unreachable while the browser is offline', () => {
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    expect(readError(new TypeError('whatever this browser calls it'))).toMatchObject({ kind: 'unreachable' })
  })

  it('returns what it already read unchanged', () => {
    const once = readError(gql({ message: 'no', extensions: { code: 'X', class: 'CONFLICT' } }))
    expect(readError(once)).toBe(once)
  })

  it('says when asking again soon can help', () => {
    const marked = { message: 'internal error', extensions: { code: 'DEPENDENCY_UNAVAILABLE', class: 'UNAVAILABLE', retryable: true } }
    const timedOut = { message: 'internal error', extensions: { code: 'TIMEOUT', class: 'UNAVAILABLE' } }
    const served = (status: number, body: string, type = 'application/json') =>
      new ServerError(`Response not successful: Received status code ${status}`, { response: response(status, '', { 'content-type': type }), bodyText: body })

    // Nothing answered, a gateway answered in the server's place, or the server said so itself
    expect(readError(new TypeError('Failed to fetch')).retryable).toBe(true)
    expect(readError(served(502, '<html>Bad Gateway</html>', 'text/html')).retryable).toBe(true)
    expect(readError(served(503, JSON.stringify({ errors: [{ message: 'internal error', extensions: { class: 'UNAVAILABLE' } }] }))).retryable).toBe(true)
    expect(readError(new HttpError(504, 'Download failed.')).retryable).toBe(true)
    expect(readError(gql(marked)).retryable).toBe(true)

    // A TIMEOUT never is, alone, beside a marked part, or under a gateway's status
    expect(readError(gql(timedOut)).retryable).toBe(false)
    expect(readError(gql(marked, timedOut)).retryable).toBe(false)
    expect(readError(served(504, JSON.stringify({ errors: [timedOut] }))).retryable).toBe(false)
    expect(readError(new HttpError(504, 'Download failed.', { code: 'TIMEOUT', class: 'UNAVAILABLE' })).retryable).toBe(false)

    // Nor is a refusal, a fault nobody marked, or the dashboard's own throw
    expect(readError(gql({ message: 'slug is taken', extensions: { code: 'SLUG_TAKEN', class: 'CONFLICT' } })).retryable).toBe(false)
    expect(readError(gql({ message: 'boom', extensions: { code: 'INTERNAL', class: 'INTERNAL' } })).retryable).toBe(false)
    expect(readError(served(500, 'boom', 'text/plain')).retryable).toBe(false)
    expect(readError(new Error('Pick a file first.')).retryable).toBe(false)
  })

  it('tells a failure the admin can fix from one they cannot', () => {
    expect(isFault(gql({ message: 'no', extensions: { class: 'VALIDATION' } }))).toBe(false)
    expect(isFault(gql({ message: 'boom', extensions: { class: 'INTERNAL' } }))).toBe(true)
    expect(isFault(new TypeError('Failed to fetch'))).toBe(true)
    expect(isFault(new HttpError(400, 'bad', { class: 'VALIDATION', message: 'bad' }))).toBe(false)
  })
})

describe('errorText', () => {
  it("shows a refusal in the server's words", () => {
    expect(errorText(gql({ message: 'slug is taken', extensions: { code: 'SLUG_TAKEN', class: 'CONFLICT', request_id: 'req-1' } }), 'Save failed.')).toBe('slug is taken')
  })

  it("shows a fault as the caller's sentence and the reference, never the server's words", () => {
    const said = errorText(gql({ message: 'pq: connection refused', extensions: { code: 'INTERNAL', class: 'INTERNAL', request_id: 'req-2' } }), 'Save failed.')
    expect(said).toBe('Save failed. Reference: req-2')
    expect(errorText(gql({ message: 'boom', extensions: { class: 'INTERNAL' } }), 'Save failed.')).toBe('Save failed.')
  })

  it('words an unreachable server differently from a refusal', () => {
    expect(errorText(new TypeError('Failed to fetch'), 'Save failed.')).toBe(unreachableSentence())
  })

  it("falls back to the caller's sentence when nothing was said", () => {
    expect(errorText(undefined, 'Save failed.')).toBe('Save failed.')
    expect(errorText(new Error(''), 'Delete failed.')).toBe('Delete failed.')
    expect(errorText(new Error('Pick a file first.'), 'Upload failed.')).toBe('Pick a file first.')
  })
})

import { t } from '@lingui/core/macro'
import { CombinedGraphQLErrors, ServerError, ServerParseError } from '@apollo/client/errors'
import { HttpError, httpErrorFrom } from './httpError'

// The one place the dashboard reads a failure. Whatever was thrown - Apollo's errors, a refused upload, a request that
// never left the browser, the dashboard's own code - comes out as one shape, so a screen decides what to do from the
// code, the class, the field and the count, and shows `message` without knowing where it came from.
//
// Nothing outside this folder reads an error's `.message` or matches on its text: error-reading-coverage.test.ts holds that

// refusal:     the server understood the request and said no - `message` is its own sentence, fit to show
// fault:       the server failed (class INTERNAL or UNAVAILABLE) - `message` is a plain sentence, `raw` what it said
// unreachable: nothing answered for the server - the request never left, or a proxy answered in its place
// client:      nothing was refused - the dashboard's own code threw, or the browser cancelled the request
export type ErrorKind = 'refusal' | 'fault' | 'unreachable' | 'client'

export type AppError = {
  kind: ErrorKind
  /** The sentence to show. Never the server's raw words for a fault */
  message: string
  /** extensions.code - what code switches on */
  code: string | null
  /** extensions.class - VALIDATION, NOT_FOUND, CONFLICT, FORBIDDEN, UNAUTHENTICATED, TOO_MANY_REQUESTS, INTERNAL, UNAVAILABLE */
  class: string | null
  /** The id the server's own log line carries - the reference an admin quotes */
  requestId: string | null
  /** extensions.field - the input the refusal is about */
  field: string | null
  /** extensions.references - how many records still use what a delete was refused for */
  references: number | null
  /** The HTTP status, when the failure was an HTTP answer and not a GraphQL error */
  status: number | null
  /** What the server said for a fault, word for word - shown on demand, never as the message */
  raw: string | null
  /**
   * Asking again soon can help: nothing answered for the server, a gateway answered in its place, or the server marked the
   * error `retryable` (a dependency it needs is out). Never true for a TIMEOUT - the server already spent the request's whole
   * time on it, and the same question would cost it that again
   */
  retryable: boolean
}

// Read when the error is, not when this module loads: the admin's language arrives after the first import
export const faultSentence = () => t`The server ran into a problem.`
export const unreachableSentence = () => t`The server could not be reached. It may be restarting, or the connection dropped - try again in a moment.`

const FAULT_CLASSES = new Set(['INTERNAL', 'UNAVAILABLE'])
// What a proxy answers when the server behind it does not - and what the server itself answers while it is shutting down
const GATEWAY_STATUSES = new Set([502, 503, 504])
// The code of a request that ran into the server's deadline
const TIMEOUT = 'TIMEOUT'
// What fetch rejects with when the request never got an answer: Chrome, Firefox and Safari in that order. A browser
// gives a failed fetch no code and no type of its own, so its wording is all there is to tell it from a bug in a caller
const FETCH_FAILED = /failed to fetch|networkerror when attempting to fetch|load failed/i

const read = new WeakSet<object>()

const text = (v: unknown): string | null => (typeof v === 'string' && v !== '' ? v : null)
const count = (v: unknown): number | null => (typeof v === 'number' && Number.isFinite(v) ? v : null)

function make(kind: ErrorKind, message: string, rest: Partial<AppError> = {}): AppError {
  const out: AppError = {
    kind,
    message,
    code: null,
    class: null,
    requestId: null,
    field: null,
    references: null,
    status: null,
    raw: null,
    retryable: kind === 'unreachable',
    ...rest,
  }
  read.add(out)
  return out
}

type GraphQLErrorLike = { message?: unknown; extensions?: Record<string, unknown> | null }

function fromGraphQL(errors: readonly GraphQLErrorLike[], status: number | null): AppError {
  const classOf = (e: GraphQLErrorLike) => text(e.extensions?.class)
  // One request is one answer: if any part of it is a fault the whole is, and the admin gets the reference
  const fault = errors.find((e) => FAULT_CLASSES.has(classOf(e) ?? ''))
  const first = fault ?? errors[0]
  const ext = first?.extensions ?? {}
  const fields = {
    code: text(ext.code),
    class: text(ext.class),
    requestId: text(ext.request_id),
    field: text(ext.field),
    references: count(ext.references),
    status,
    // Any part of the answer timing out rules it out; otherwise one part the server marked, or a gateway's status, is enough
    retryable:
      !errors.some((e) => e.extensions?.code === TIMEOUT) &&
      (errors.some((e) => e.extensions?.retryable === true) || (status !== null && GATEWAY_STATUSES.has(status))),
  }
  if (fault) return make('fault', faultSentence(), { ...fields, raw: text(fault.message) })
  // Several refusals are several sentences, each said once
  const sentences = [...new Set(errors.map((e) => text(e.message)).filter((m): m is string => m !== null))]
  return make('refusal', sentences.join('\n'), fields)
}

function fromHttp(err: HttpError): AppError {
  const fields = {
    code: err.code,
    class: err.errorClass,
    requestId: err.requestId,
    field: err.field,
    status: err.status,
    retryable: err.code !== TIMEOUT && (GATEWAY_STATUSES.has(err.status) || err.status === 0),
  }
  if (err.errorClass && FAULT_CLASSES.has(err.errorClass)) return make('fault', faultSentence(), { ...fields, raw: err.serverMessage })
  // No class means the backend did not write the body: a proxy's page, object storage's XML, nothing at all
  if (!err.errorClass && (GATEWAY_STATUSES.has(err.status) || err.status === 0)) return make('unreachable', unreachableSentence(), fields)
  return make('refusal', err.message, fields)
}

// A GraphQL endpoint that answers outside 2xx: the rate limiter and the panic net answer the plain error body, a
// gateway answers its own page
function fromServerError(err: ServerError): AppError {
  const status = err.statusCode
  const type = err.response?.headers.get('content-type') ?? null
  let parsed: unknown = null
  try {
    parsed = JSON.parse(err.bodyText)
  } catch {
    // not JSON: the status is all there is to read
  }
  const errors = (parsed as { errors?: unknown } | null)?.errors
  if (Array.isArray(errors) && errors.length > 0) return fromGraphQL(errors as GraphQLErrorLike[], status)
  const http = httpErrorFrom(status, type, err.bodyText, `The server refused the request (HTTP ${status}).`)
  const out = fromHttp(http)
  if (out.kind !== 'unreachable' && !http.errorClass && status >= 500) {
    return make('fault', faultSentence(), { status, requestId: text(err.response?.headers.get('x-request-id')), raw: http.serverMessage })
  }
  if (!out.requestId) out.requestId = text(err.response?.headers.get('x-request-id'))
  return out
}

/** Reads anything that was thrown or handed back as an error. Reading what was already read returns it unchanged */
export function readError(err: unknown): AppError {
  if (err && typeof err === 'object' && read.has(err)) return err as AppError
  if (CombinedGraphQLErrors.is(err)) return fromGraphQL(err.errors, null)
  if (err instanceof HttpError) return fromHttp(err)
  if (ServerError.is(err)) return fromServerError(err)
  // A 2xx that is not JSON did not come from the backend: a proxy's sign-in page, the app shell served for the API path
  if (ServerParseError.is(err)) return make('unreachable', unreachableSentence(), { status: err.statusCode })
  if (err instanceof Error) {
    if (err instanceof TypeError && (FETCH_FAILED.test(err.message) || (typeof navigator !== 'undefined' && navigator.onLine === false))) {
      return make('unreachable', unreachableSentence())
    }
    return make('client', err.message)
  }
  // An Apollo ErrorLike, or something a library threw that is not an Error
  const message = text((err as { message?: unknown } | null | undefined)?.message)
  if (message) return make('client', message)
  return make('client', text(err) ?? '')
}

/** True when the failure is the server's or the network's, not something the admin can fix by changing what they sent */
export function isFault(err: unknown): boolean {
  const kind = readError(err).kind
  return kind === 'fault' || kind === 'unreachable'
}

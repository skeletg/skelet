// What a plain endpoint of the backend - an upload, an import, a download - answered when it refused. Every one of them
// answers {"error":{"code","class","message","request_id"}}, the code, class and request id a GraphQL error carries in its
// extensions. `message` is always a sentence fit to show; the fields are for code that has to tell refusals apart
export class HttpError extends Error {
  readonly status: number
  readonly code: string | null
  readonly errorClass: string | null
  readonly requestId: string | null
  readonly field: string | null
  // What the server said, as it said it - "internal error" for a fault, where `message` is the fallback and the reference
  readonly serverMessage: string | null

  constructor(status: number, message: string, body: Partial<ErrorBody> = {}) {
    super(message)
    this.name = 'HttpError'
    this.status = status
    this.code = body.code ?? null
    this.errorClass = body.class ?? null
    this.requestId = body.request_id ?? null
    this.field = body.field ?? null
    this.serverMessage = body.message ?? null
  }
}

type ErrorBody = { code: string; class: string; message: string; request_id: string; field: string }

// A fault's message is scrubbed to "internal error" on the server, so what is shown is the caller's own sentence and the id to quote
const FAULTS = new Set(['INTERNAL', 'UNAVAILABLE'])

const text = (v: unknown): string | undefined => (typeof v === 'string' && v !== '' ? v : undefined)

// httpErrorFrom reads a refusal that has already been taken off the wire - the XHR path, which has no Response.
// `fallback` is said when the body is not the backend's: object storage answering in XML, a proxy's HTML, nothing at all
export function httpErrorFrom(status: number, contentType: string | null, bodyText: string, fallback = `Request failed (HTTP ${status}).`): HttpError {
  const type = (contentType ?? '').toLowerCase()
  if (type.includes('json')) {
    let parsed: unknown = null
    try {
      parsed = JSON.parse(bodyText)
    } catch {
      // not JSON after all: the fallback says what can be said
    }
    const error = (parsed as { error?: unknown } | null)?.error
    // A backend from before the one body answered {"error": "the sentence"}
    if (typeof error === 'string' && error !== '') return new HttpError(status, error, { message: error })
    if (error && typeof error === 'object') {
      const e = error as Record<string, unknown>
      const body = { code: text(e.code), class: text(e.class), message: text(e.message), request_id: text(e.request_id), field: text(e.field) }
      if (body.class && FAULTS.has(body.class)) return new HttpError(status, body.request_id ? `${fallback} Reference: ${body.request_id}` : fallback, body)
      return new HttpError(status, body.message ?? fallback, body)
    }
    return new HttpError(status, fallback)
  }
  // ...and its other endpoints answered one line of plain text
  const line = bodyText.trim()
  if (type.startsWith('text/plain') && line !== '' && line.length <= 300) return new HttpError(status, line, { message: line })
  return new HttpError(status, fallback)
}

// httpError reads the response of a request that was refused. It consumes the body, so it is called once, on a response
// nothing else will read: `if (!res.ok) throw await httpError(res, 'Upload failed.')`
export async function httpError(res: Response, fallback?: string): Promise<HttpError> {
  const bodyText = await res.text().catch(() => '')
  return httpErrorFrom(res.status, res.headers.get('content-type'), bodyText, fallback)
}

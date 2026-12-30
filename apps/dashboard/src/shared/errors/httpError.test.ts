import { describe, expect, it } from 'vitest'
import { HttpError, httpError, httpErrorFrom } from './httpError'

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } })

describe('httpError', () => {
  it('shows a refusal in the words the server gave it, and keeps its code, class, field and request id', async () => {
    const err = await httpError(
      json(400, { error: { code: 'INVALID_INPUT', class: 'VALIDATION', message: 'invalid channelId', request_id: 'req-1', field: 'channelId' } }),
      'upload failed (400)',
    )
    expect(err).toBeInstanceOf(HttpError)
    expect(err).toBeInstanceOf(Error)
    expect(err.message).toBe('invalid channelId')
    expect(err).toMatchObject({ status: 400, code: 'INVALID_INPUT', errorClass: 'VALIDATION', requestId: 'req-1', field: 'channelId', serverMessage: 'invalid channelId' })
  })

  it("says the caller's own sentence for a fault, with the reference to quote", async () => {
    for (const cls of ['INTERNAL', 'UNAVAILABLE']) {
      const err = await httpError(json(502, { error: { code: cls, class: cls, message: 'internal error', request_id: 'req-2' } }), 'The file could not be read.')
      expect(err.message).toBe('The file could not be read. Reference: req-2')
      expect(err).toMatchObject({ status: 502, code: cls, errorClass: cls, requestId: 'req-2', serverMessage: 'internal error', field: null })
    }
  })

  it('leaves the reference out when the server sent none', async () => {
    const err = await httpError(json(500, { error: { code: 'INTERNAL', class: 'INTERNAL', message: 'internal error', request_id: '' } }), 'Upload failed.')
    expect(err.message).toBe('Upload failed.')
    expect(err.requestId).toBeNull()
  })

  it('still reads a backend from before the one body', async () => {
    const old = await httpError(json(400, { error: 'that SVG has a script in it' }), 'Upload failed.')
    expect(old.message).toBe('that SVG has a script in it')
    expect(old.code).toBeNull()

    const plain = await httpError(new Response('invalid job id\n', { status: 400, headers: { 'content-type': 'text/plain; charset=utf-8' } }), 'download failed (400)')
    expect(plain.message).toBe('invalid job id')
  })

  it('falls back when the body is not the backend to read', async () => {
    const cases: [Response, string][] = [
      [new Response('<Error><Code>AccessDenied</Code></Error>', { status: 403, headers: { 'content-type': 'application/xml' } }), 'object storage'],
      [new Response('<html><body>502 Bad Gateway</body></html>', { status: 502, headers: { 'content-type': 'text/html' } }), 'a proxy'],
      [new Response('', { status: 500 }), 'nothing'],
      [new Response('{nope', { status: 500, headers: { 'content-type': 'application/json' } }), 'broken JSON'],
      [json(500, { message: 'no error key' }), 'another JSON'],
      [new Response('x'.repeat(301), { status: 500, headers: { 'content-type': 'text/plain' } }), 'a wall of text'],
    ]
    for (const [res, what] of cases) {
      const err = await httpError(res, 'Image upload failed with HTTP 500.')
      expect(err.message, what).toBe('Image upload failed with HTTP 500.')
      expect(err.code, what).toBeNull()
    }
  })

  it('has a sentence of its own when the caller gives none', async () => {
    expect((await httpError(new Response('', { status: 503 }))).message).toBe('Request failed (HTTP 503).')
  })

  it('reads the same body off an XHR', () => {
    const err = httpErrorFrom(413, 'application/json', JSON.stringify({ error: { code: 'FILE_TOO_LARGE', class: 'VALIDATION', message: 'body size does not match the signed upload', request_id: 'req-3' } }), 'Upload failed with HTTP 413.')
    expect(err.message).toBe('body size does not match the signed upload')
    expect(err).toMatchObject({ status: 413, code: 'FILE_TOO_LARGE', requestId: 'req-3' })
  })
})

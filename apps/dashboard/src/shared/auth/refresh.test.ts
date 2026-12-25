import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { STORAGE_KEY, readStored } from './auth'
import { refreshSession } from './refresh'

const admin = { id: 'a1', email: 'ada@example.com', firstName: 'Ada', lastName: 'Admin', isSuperuser: false, roles: [] }
const answer = (res: () => Response | Promise<Response>) => vi.stubGlobal('fetch', vi.fn(async () => res()))

beforeEach(() => localStorage.setItem(STORAGE_KEY, JSON.stringify({ accessToken: 'old', refreshToken: 'r1', admin })))
afterEach(() => {
  localStorage.clear()
  vi.unstubAllGlobals()
})

// A refresh ends the session only on the server's word. A laptop that wakes up offline with a run-out token used to be
// signed out, and lost whatever was staged on the page
describe('refreshSession', () => {
  it('renews and stores the new session', async () => {
    const renewed = { accessToken: 'new', refreshToken: 'r2', admin }
    answer(() => Response.json({ data: { refreshToken: renewed } }))
    expect(await refreshSession()).toEqual({ status: 'renewed', auth: renewed })
    expect(readStored()?.accessToken).toBe('new')
  })

  it('is rejected when the server refuses the refresh token', async () => {
    answer(() => Response.json({ errors: [{ message: 'invalid refresh token', extensions: { code: 'INVALID_REFRESH_TOKEN', class: 'UNAUTHENTICATED' } }] }))
    expect(await refreshSession()).toEqual({ status: 'rejected' })
  })

  it('is rejected with no refresh token to send, and asks nothing', async () => {
    localStorage.clear()
    answer(() => Response.json({}))
    expect(await refreshSession()).toEqual({ status: 'rejected' })
    expect(fetch).not.toHaveBeenCalled()
  })

  it.each([
    ['the network is down', () => Promise.reject(new TypeError('Failed to fetch'))],
    ['the server answers 502', () => new Response('bad gateway', { status: 502 })],
    ['the answer is not JSON', () => new Response('<html>', { status: 200 })],
    ['the server reports its own failure', () => Response.json({ errors: [{ message: 'internal error', extensions: { class: 'INTERNAL' } }] })],
    ['the server is rate limiting', () => Response.json({ errors: [{ message: 'slow down', extensions: { class: 'TOO_MANY_REQUESTS' } }] })],
  ])('is unreachable, not rejected, when %s', async (_label, res) => {
    answer(res)
    expect(await refreshSession()).toEqual({ status: 'unreachable' })
    expect(readStored()?.refreshToken).toBe('r1')
  })
})

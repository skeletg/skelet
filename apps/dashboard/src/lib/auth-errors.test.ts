import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { describe, expect, it } from 'vitest'
import { graphQLErrorCodes, isUnauthError } from './auth-errors'

const gql = (...errors: { message: string; extensions?: Record<string, unknown> }[]) => new CombinedGraphQLErrors({ errors })

describe('isUnauthError', () => {
  it('reads the code the backend stamps on a request with no session', () => {
    expect(isUnauthError(gql({ message: 'unauthenticated', extensions: { code: 'UNAUTHENTICATED', class: 'UNAUTHENTICATED' } }))).toBe(true)
  })

  // Each of these used to match a pattern over the message, renew the session and send the mutation again
  it.each([
    ['gift card has expired', 'GIFT_CARD_EXPIRED', 'VALIDATION'],
    ['this offer has expired', 'OFFER_EXPIRED', 'CONFLICT'],
    ['invalid token', 'TOKEN_NOT_FOUND', 'NOT_FOUND'],
    ['jwt key is not configured', 'INTERNAL', 'INTERNAL'],
  ])('leaves "%s" alone - the words are for people', (message, code, cls) => {
    expect(isUnauthError(gql({ message, extensions: { code, class: cls } }))).toBe(false)
  })

  it('does not take a wrong password or a missing second factor for an expired session', () => {
    expect(isUnauthError(gql({ message: 'two-factor code required', extensions: { code: 'TOTP_REQUIRED', class: 'UNAUTHENTICATED' } }))).toBe(false)
  })

  it('still reads a bare 401 from a transport error', () => {
    expect(isUnauthError({ statusCode: 401 })).toBe(true)
    expect(isUnauthError({ statusCode: 502 })).toBe(false)
    expect(isUnauthError(null)).toBe(false)
  })
})

describe('graphQLErrorCodes', () => {
  it('lists the codes of a GraphQL error, and nothing for anything else', () => {
    expect(graphQLErrorCodes(gql({ message: 'a', extensions: { code: 'A' } }, { message: 'b' }))).toEqual(['A'])
    expect(graphQLErrorCodes(new Error('network'))).toEqual([])
  })
})

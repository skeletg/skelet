import { describe, expect, it } from 'vitest'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { isForbiddenError } from './isForbiddenError'

const gql = (message: string, extensions: Record<string, unknown>) => new CombinedGraphQLErrors({ errors: [{ message, extensions }] })

describe('isForbiddenError', () => {
  it('reads the class, whatever the sentence says', () => {
    expect(isForbiddenError(gql('you may not see this customer', { code: 'FORBIDDEN', class: 'FORBIDDEN' }))).toBe(true)
    expect(isForbiddenError(gql('channel scope required', { code: 'CHANNEL_SCOPE_DENIED', class: 'FORBIDDEN' }))).toBe(true)
  })

  it('is not fooled by a sentence that mentions the word', () => {
    expect(isForbiddenError(gql('forbidden characters in the slug', { code: 'INVALID_INPUT', class: 'VALIDATION' }))).toBe(false)
    expect(isForbiddenError(new Error('forbidden'))).toBe(false)
  })

  it('is false for no error at all', () => {
    expect(isForbiddenError(undefined)).toBe(false)
    expect(isForbiddenError(null)).toBe(false)
  })
})

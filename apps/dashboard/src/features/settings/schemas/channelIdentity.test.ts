import { describe, expect, it } from 'vitest'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { readError } from '@/shared/errors/readError'
import { currencyChangeBlocked } from './channelIdentity'

const refused = (message: string, code: string) => readError(new CombinedGraphQLErrors({ errors: [{ message, extensions: { code, class: 'CONFLICT' } }] }))

describe('currencyChangeBlocked', () => {
  it("says the way out for the guard's code, whatever its sentence", () => {
    expect(currencyChangeBlocked(refused('store currency change blocked: 4 listings inherit price', 'STORE_CURRENCY_CHANGE_BLOCKED'))).toMatch(/Set explicit prices first/)
  })

  it('says nothing for any other failure, even one that mentions the old wording', () => {
    expect(currencyChangeBlocked(refused('STORE_CURRENCY_BLOCKED', 'INVALID_INPUT'))).toBeNull()
    expect(currencyChangeBlocked(readError(new Error('GLOBAL_CURRENCY_BLOCKED')))).toBeNull()
  })
})

import { describe, expect, it } from 'vitest'
import { CombinedGraphQLErrors } from '@apollo/client/errors'
import { readError } from '@/shared/errors/readError'
import { localeDiff, localeFieldErrors, localeSchema, toLocaleInput, toLocaleValues } from './locale'

describe('locale schema', () => {
  it('accepts a fresh create once code and name are set', () => {
    expect(localeSchema.safeParse({ ...toLocaleValues(), code: 'es-mx', name: 'Spanish (Mexico)' }).success).toBe(true)
  })

  it('rejects a malformed code and a non-ISO country', () => {
    const issues = localeSchema
      .safeParse({ ...toLocaleValues(), code: 'ES_MX', name: 'x', defaultCountryCode: 'MEX' })
      .error?.issues.map((i) => i.path.join('.'))
    expect(issues).toEqual(['code', 'defaultCountryCode'])
  })

  it('shows the first day of week by name in the diff', () => {
    const before = toLocaleValues()
    expect(localeDiff(before, { ...before, firstDayOfWeek: 0 })).toEqual([
      { kind: 'change', label: 'First day of week', before: 'Monday', after: 'Sunday' },
    ])
  })

  it('leaves an empty native name out so the service fills it from Name', () => {
    expect(toLocaleInput({ ...toLocaleValues(), name: 'German' }).nativeName).toBeUndefined()
  })

  // The service names the input a refusal is about in extensions.field, and the kind of refusal in its code -
  // the sentence is never read, so rewording it on the server moves nothing here
  const refused = (code: string, field: string | null, message = 'worded however the server likes') =>
    readError(new CombinedGraphQLErrors({ errors: [{ message, extensions: { code, class: 'VALIDATION', ...(field ? { field } : {}) } }] }))

  it('routes a refusal to the field the service names, in the form\'s own words', () => {
    expect(localeFieldErrors(refused('LOCALE_INVALID_CODE', 'hreflangValue'))).toEqual({ hreflangValue: "Doesn't look like a BCP 47 code." })
    expect(localeFieldErrors(refused('LOCALE_INVALID_CODE', 'code'))).toEqual({ code: "Doesn't look like a BCP 47 code." })
    expect(localeFieldErrors(refused('LOCALE_INVALID_FIRST_DAY', 'firstDayOfWeek'))).toEqual({ firstDayOfWeek: 'First day of week must be 0..6.' })
    expect(localeFieldErrors(refused('LOCALE_INVALID_COUNTRY', 'defaultCountryCode'))).toEqual({
      defaultCountryCode: 'Must be empty or a 2-letter ISO 3166-1 country code.',
    })
  })

  it('puts a taken code under Code, which the service names no field for', () => {
    expect(localeFieldErrors(refused('LOCALE_CODE_TAKEN', null))).toEqual({ code: 'A language with this code already exists.' })
  })

  it("shows a refusal it has no words for in the service's, under the field it names", () => {
    expect(localeFieldErrors(refused('LOCALE_NAME_REQUIRED', 'name', 'locale name is required'))).toEqual({ name: 'locale name is required' })
  })

  it('leaves a refusal general when it names no field, or one the form does not have', () => {
    expect(localeFieldErrors(refused('LOCALE_INVALID_SEPARATORS', null))).toEqual({})
    expect(localeFieldErrors(refused('INVALID_INPUT', 'somethingElse'))).toEqual({})
    expect(localeFieldErrors(readError(new Error('first day of week must be 0..6')))).toEqual({})
  })
})
